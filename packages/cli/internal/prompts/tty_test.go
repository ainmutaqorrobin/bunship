package prompts

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/clack"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
)

var (
	keyEsc       = tea.KeyPressMsg{Code: tea.KeyEscape}
	keyCtrlC     = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	keyEnter     = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyUp        = tea.KeyPressMsg{Code: tea.KeyUp}
	keyDown      = tea.KeyPressMsg{Code: tea.KeyDown}
	keyLeft      = tea.KeyPressMsg{Code: tea.KeyLeft}
	keySpace     = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	keyBackspace = tea.KeyPressMsg{Code: tea.KeyBackspace}
)

func typed(s string) []tea.Msg {
	var out []tea.Msg
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

func keys(msgs ...any) []tea.Msg {
	var out []tea.Msg
	for _, m := range msgs {
		switch m := m.(type) {
		case []tea.Msg:
			out = append(out, m...)
		case tea.Msg:
			out = append(out, m)
		}
	}
	return out
}

// plain draws without color so views compare as text.
var plain = clack.New(false, true)

// drive feeds msgs to a fresh model for p and reports whether the last one asked the
// program to quit.
func drive(p prompt, msgs []tea.Msg) (*model, bool) {
	m := newModel(p, plain, 80)
	var cmd tea.Cmd
	for _, msg := range msgs {
		_, cmd = m.Update(msg)
	}
	if cmd == nil {
		return m, false
	}
	_, quit := cmd().(tea.QuitMsg)
	return m, quit
}

// question returns the real prompt for q with nothing answered yet.
func question(q questionID) prompt {
	f := newFlow(config.Pre{})
	f.a.docker, f.a.agents = new(true), &[]config.AgentID{"claude"}
	return f.prompt(q)
}

func TestModelEscGoesBackAndCtrlCQuits(t *testing.T) {
	t.Parallel()
	for _, q := range []questionID{qDir, qWeb, qAgents, qDocker} {
		p := question(q)
		for _, tt := range []struct {
			name string
			key  tea.KeyPressMsg
			want error
		}{
			{"Esc", keyEsc, errBack},
			{"Ctrl+C", keyCtrlC, ErrCancelled},
		} {
			m, quit := drive(p, keys(tt.key))
			if !quit {
				t.Errorf("%s on %q did not end the prompt", tt.name, p.Message)
			}
			if _, err := m.result(); !errors.Is(err, tt.want) {
				t.Errorf("%s on %q: result() error = %v, want %v", tt.name, p.Message, err, tt.want)
			}
			// Both leave the question on screen in clack's cancelled state.
			if view := m.render(); !strings.Contains(view, "■  "+p.Message) {
				t.Errorf("%s on %q left view:\n%s\nwant the ■ cancelled header", tt.name, p.Message, view)
			}
		}
	}
}

func TestModelAnswers(t *testing.T) {
	t.Parallel()
	seeded := func(q questionID, f func(*prompt)) prompt {
		p := question(q)
		f(&p)
		return p
	}
	tests := []struct {
		name string
		p    prompt
		msgs []tea.Msg
		want answer
	}{
		{"text: type and submit", question(qDir), keys(typed("my-app"), keyEnter), answer{Text: "my-app"}},
		{
			"text: edit in the middle",
			question(qDir),
			keys(typed("myapp"), keyLeft, keyLeft, keyLeft, typed("-"), keyBackspace, typed("_"), keyEnter),
			answer{Text: "my_app"},
		},
		{
			"text: seeded with the previous answer",
			seeded(qDir, func(p *prompt) { p.Initial = "old" }),
			keys(keyBackspace, typed("k"), keyEnter),
			answer{Text: "olk"},
		},
		{"text: paste", question(qDir), keys(tea.PasteMsg{Content: "pasted\n"}, keyEnter), answer{Text: "pasted"}},
		{"select: Enter takes the recommendation", question(qAPI), keys(keyEnter), answer{Text: "nest"}},
		{"select: arrows move", question(qAPI), keys(keyDown, keyDown, keyEnter), answer{Text: "express"}},
		{"select: up from the top wraps", question(qAPI), keys(keyUp, keyEnter), answer{Text: "none"}},
		{
			"select: seeded with the previous answer",
			seeded(qAPI, func(p *prompt) { p.Initial = "hono" }),
			keys(keyDown, keyEnter),
			answer{Text: "express"},
		},
		{"multi: Enter keeps the recommendation", question(qAgents), keys(keyEnter), answer{Values: []string{"claude"}}},
		{
			"multi: values keep the order they were checked",
			question(qAgents),
			keys(keyDown, keySpace, keyUp, keySpace, keySpace, keyEnter),
			answer{Values: []string{"cursor", "claude"}},
		},
		{"multi: a selects all", question(qAgents), keys(typed("a"), keyEnter), answer{Values: strs(config.AgentIDs)}},
		{"multi: a twice selects none", question(qAgents), keys(typed("aa"), keyEnter), answer{Values: []string{}}},
		{"confirm: Enter takes the default", question(qDocker), keys(keyEnter), answer{Yes: true}},
		{"confirm: n answers at once", question(qDocker), keys(typed("n")), answer{Yes: false}},
		{"confirm: arrows toggle", question(qDocker), keys(keyLeft, keyEnter), answer{Yes: false}},
	}
	for _, tt := range tests {
		m, quit := drive(tt.p, tt.msgs)
		if !quit {
			t.Errorf("%s: prompt did not finish", tt.name)
			continue
		}
		got, err := m.result()
		if err != nil {
			t.Errorf("%s: result() error = %v", tt.name, err)
			continue
		}
		if got.Text != tt.want.Text || got.Yes != tt.want.Yes || !slices.Equal(got.Values, tt.want.Values) ||
			(tt.want.Values != nil && got.Values == nil) {
			t.Errorf("%s: result() = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestModelRejectsABlankDirectory(t *testing.T) {
	t.Parallel()
	p := question(qDir)
	m, quit := drive(p, keys(typed("  "), keyEnter))
	if quit {
		t.Fatalf("Enter on a blank directory ended the prompt, want a validation error")
	}
	if view := m.render(); !strings.Contains(view, "▲  "+msgDir) || !strings.Contains(view, "└  "+dirRequired) {
		t.Errorf("view after a blank submit:\n%s\nwant the ▲ error state with %q", view, dirRequired)
	}
	// Any key leaves the error state, as in clack.
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if view := m.render(); strings.Contains(view, dirRequired) {
		t.Errorf("view after typing again still shows the error:\n%s", view)
	}
}

func TestModelViews(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		p    prompt
		msgs []tea.Msg
		want string
	}{
		{
			name: "select, active",
			p:    question(qAPI),
			want: "│\n◆  API backend?\n" +
				"│  ● NestJS (recommended) (structured, batteries included)\n" +
				"│  ○ Hono\n│  ○ Express\n│  ○ Fastify\n│  ○ None\n" +
				"│  ↑/↓ to navigate • Enter: confirm\n└\n",
		},
		{
			name: "select, submitted",
			p:    question(qAPI),
			msgs: keys(keyDown, keyEnter),
			want: "│\n◇  API backend?\n│  Hono\n",
		},
		{
			name: "select, left with Esc",
			p:    question(qAPI),
			msgs: keys(keyEsc),
			want: "│\n■  API backend?\n│  NestJS (recommended)\n│\n",
		},
		{
			name: "text, empty shows the placeholder",
			p:    question(qDir),
			want: "│\n◆  Where should the project be created?\n│  my-startup\n└\n",
		},
		{
			name: "text, cursor at the end",
			p:    question(qDir),
			msgs: typed("ab"),
			want: "│\n◆  Where should the project be created?\n│  ab█\n└\n",
		},
		{
			name: "multi-select, active",
			p:    question(qAgents),
			msgs: keys(keyDown),
			want: "│\n◆  " + msgAgents + "\n" +
				"│  ◼ Claude Code (recommended) (.claude/settings.json PostToolUse)\n" +
				"│  ◻ Cursor (.cursor/hooks.json afterFileEdit)\n" +
				"│  ◻ GitHub Copilot\n│  ◻ OpenAI Codex\n│  ◻ Gemini CLI\n│  ◻ Windsurf\n" +
				"│  ↑/↓ to navigate • Space: select • Enter: confirm\n└\n",
		},
		{
			name: "multi-select, submitted empty",
			p:    question(qAgents),
			msgs: keys(keySpace, keyEnter),
			want: "│\n◇  " + msgAgents + "\n│  none\n",
		},
		{
			name: "multi-select, submitted",
			p:    question(qAgents),
			msgs: keys(keyDown, keySpace, keyEnter),
			want: "│\n◇  " + msgAgents + "\n│  Claude Code (recommended), Cursor\n",
		},
		{
			name: "confirm, active",
			p:    question(qDocker),
			want: "│\n◆  " + msgDocker + "\n│  ● Yes (recommended) / ○ No\n└\n",
		},
		{
			name: "confirm, submitted",
			p:    question(qDocker),
			msgs: typed("n"),
			want: "│\n◇  " + msgDocker + "\n│  No\n",
		},
	}
	for _, tt := range tests {
		m, _ := drive(tt.p, tt.msgs)
		if got := m.render(); got != tt.want {
			t.Errorf("%s: view =\n%s\nwant:\n%s", tt.name, got, tt.want)
		}
	}
}

// bubbletea cuts lines at the terminal edge, so long hints must be wrapped onto the rail.
func TestModelWrapsToTheTerminalWidth(t *testing.T) {
	t.Parallel()
	const columns = 40
	m := newModel(question(qSkills), plain, columns)
	for _, line := range strings.Split(m.render(), "\n") {
		if clack.Width(line) > columns {
			t.Errorf("line %q is %d columns wide, want at most %d", line, clack.Width(line), columns)
		}
		if line != "" && !strings.HasPrefix(line, "│") && !strings.HasPrefix(line, "◆") && !strings.HasPrefix(line, "└") {
			t.Errorf("line %q is off the rail", line)
		}
	}
}

func TestModelTracksWindowResizes(t *testing.T) {
	t.Parallel()
	m := newModel(question(qSkills), plain, 200)
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
	for _, line := range strings.Split(m.render(), "\n") {
		if clack.Width(line) > 50 {
			t.Errorf("after resizing to 50 columns, line %q is %d wide", line, clack.Width(line))
		}
	}
}
