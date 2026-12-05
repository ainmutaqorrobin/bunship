package prompts

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/clack"
)

// ttyUI draws each question as its own short-lived bubbletea program in clack's style.
// One program per question keeps the flow logic out of the event loop: the program
// only reports how the question was settled (answer, Esc or Ctrl+C).
//
// huh was the first choice, but it maps every abort to one Quit binding
// (ErrUserAborted), so Esc and Ctrl+C are indistinguishable there; telling them apart
// needs a model that sees raw key presses, which is what this is.
type ttyUI struct {
	in, out *os.File
	paint   clack.Painter
}

func newTTY(in, out *os.File) *ttyUI {
	return &ttyUI{in: in, out: out, paint: clack.ForFile(out)}
}

func (u *ttyUI) write(s string) {
	// A failed write to the controlling terminal leaves nowhere to report it.
	_, _ = io.WriteString(u.out, s)
}

func (u *ttyUI) intro(title string)      { u.write(u.paint.Intro(title)) }
func (u *ttyUI) message(text string)     { u.write(u.paint.Message(text)) }
func (u *ttyUI) cancel(message string)   { u.write(u.paint.Cancel(message)) }
func (u *ttyUI) note(body, title string) { u.write(u.paint.Note(body, title, clack.Columns(u.out))) }

func (u *ttyUI) ask(p prompt) (answer, error) {
	m := newModel(p, u.paint, clack.Columns(u.out))
	final, err := tea.NewProgram(m, tea.WithInput(u.in), tea.WithOutput(u.out)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return answer{}, ErrCancelled // SIGINT from outside the terminal
	}
	if err != nil {
		return answer{}, fmt.Errorf("interactive prompt: %w", err)
	}
	return final.(*model).result()
}

type outcome int

const (
	pending outcome = iota
	submitted
	wentBack
	quit
)

// model is one question. It owns only editing state; the answer it settles on is read
// back with result once the program has exited.
type model struct {
	p       prompt
	paint   clack.Painter
	columns int
	outcome outcome
	// errMsg is a validation failure shown until the next key press (clack's "error").
	errMsg string

	input  []rune // text
	cursor int    // text: rune offset of the cursor
	pos    int    // select, multi-select: highlighted option
	picked []string
	yes    bool
}

func newModel(p prompt, paint clack.Painter, columns int) *model {
	m := &model{p: p, paint: paint, columns: columns}
	switch p.Kind {
	case textKind:
		m.input = []rune(p.Initial)
		m.cursor = len(m.input)
	case selectKind:
		m.pos = max(slices.IndexFunc(p.Options, func(o option) bool { return o.Value == p.Initial }), 0)
	case multiSelectKind:
		m.picked = slices.Clone(p.InitialValues)
	case confirmKind:
		m.yes = p.InitialYes
	}
	return m
}

func (m *model) result() (answer, error) {
	switch m.outcome {
	case wentBack:
		return answer{}, errBack
	case submitted:
	default:
		return answer{}, ErrCancelled
	}
	switch m.p.Kind {
	case textKind:
		return answer{Text: string(m.input)}, nil
	case selectKind:
		return answer{Text: m.p.Options[m.pos].Value}, nil
	case multiSelectKind:
		return answer{Values: append([]string{}, m.picked...)}, nil
	default:
		return answer{Yes: m.yes}, nil
	}
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.columns = msg.Width
	case tea.PasteMsg:
		if m.p.Kind == textKind {
			m.insert(strings.NewReplacer("\r", "", "\n", "").Replace(msg.Content))
		}
	case tea.KeyPressMsg:
		return m, m.press(msg)
	}
	return m, nil
}

func (m *model) settle(o outcome) tea.Cmd {
	m.outcome = o
	return tea.Quit
}

func (m *model) press(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "ctrl+c":
		return m.settle(quit)
	case "esc":
		return m.settle(wentBack)
	}
	m.errMsg = ""
	switch m.p.Kind {
	case textKind:
		return m.pressText(k)
	case selectKind:
		return m.pressSelect(k)
	case multiSelectKind:
		return m.pressMultiSelect(k)
	default:
		return m.pressConfirm(k)
	}
}

func (m *model) pressText(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "enter":
		if m.p.RequiredMsg != "" && strings.TrimSpace(string(m.input)) == "" {
			m.errMsg = m.p.RequiredMsg
			return nil
		}
		return m.settle(submitted)
	case "backspace", "ctrl+h":
		if m.cursor > 0 {
			m.input = slices.Delete(m.input, m.cursor-1, m.cursor)
			m.cursor--
		}
	case "delete", "ctrl+d":
		if m.cursor < len(m.input) {
			m.input = slices.Delete(m.input, m.cursor, m.cursor+1)
		}
	case "left", "ctrl+b":
		m.cursor = max(m.cursor-1, 0)
	case "right", "ctrl+f":
		m.cursor = min(m.cursor+1, len(m.input))
	case "home", "ctrl+a":
		m.cursor = 0
	case "end", "ctrl+e":
		m.cursor = len(m.input)
	case "ctrl+u":
		m.input = slices.Delete(m.input, 0, m.cursor)
		m.cursor = 0
	case "ctrl+k":
		m.input = m.input[:m.cursor]
	case "ctrl+w", "alt+backspace":
		start := m.cursor
		for start > 0 && m.input[start-1] == ' ' {
			start--
		}
		for start > 0 && m.input[start-1] != ' ' {
			start--
		}
		m.input = slices.Delete(m.input, start, m.cursor)
		m.cursor = start
	default:
		if k.Text != "" && !k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModAlt) {
			m.insert(k.Text)
		}
	}
	return nil
}

func (m *model) insert(s string) {
	r := []rune(s)
	m.input = slices.Insert(m.input, m.cursor, r...)
	m.cursor += len(r)
}

// move steps the highlighted option, wrapping around like clack's findCursor.
func (m *model) move(k tea.KeyPressMsg) bool {
	n := len(m.p.Options)
	switch k.String() {
	case "up", "left", "k", "h":
		m.pos = (m.pos - 1 + n) % n
	case "down", "right", "j", "l":
		m.pos = (m.pos + 1) % n
	default:
		return false
	}
	return true
}

func (m *model) pressSelect(k tea.KeyPressMsg) tea.Cmd {
	if k.String() == "enter" {
		return m.settle(submitted)
	}
	m.move(k)
	return nil
}

func (m *model) pressMultiSelect(k tea.KeyPressMsg) tea.Cmd {
	if m.move(k) {
		return nil
	}
	switch k.String() {
	case "enter":
		return m.settle(submitted)
	case "space":
		// clack keeps values in the order they were checked.
		v := m.p.Options[m.pos].Value
		if i := slices.Index(m.picked, v); i >= 0 {
			m.picked = slices.Delete(m.picked, i, i+1)
		} else {
			m.picked = append(m.picked, v)
		}
	case "a":
		if len(m.picked) == len(m.p.Options) {
			m.picked = nil
		} else {
			m.picked = m.picked[:0]
			for _, o := range m.p.Options {
				m.picked = append(m.picked, o.Value)
			}
		}
	case "i":
		var inverted []string
		for _, o := range m.p.Options {
			if !slices.Contains(m.picked, o.Value) {
				inverted = append(inverted, o.Value)
			}
		}
		m.picked = inverted
	}
	return nil
}

func (m *model) pressConfirm(k tea.KeyPressMsg) tea.Cmd {
	switch strings.ToLower(k.String()) {
	case "enter":
		return m.settle(submitted)
	case "y":
		m.yes = true
		return m.settle(submitted)
	case "n":
		m.yes = false
		return m.settle(submitted)
	case "up", "down", "left", "right", "k", "j", "h", "l", "space", "tab":
		m.yes = !m.yes
	}
	return nil
}

// View renders the question in clack's states: active (cyan), error (yellow), and the
// settled forms left on screen, submit (green ◇) or cancel (red ■, struck through).
// Settled frames end in a newline so the next output starts below them.
func (m *model) View() tea.View { return tea.NewView(m.render()) }

type renderState int

const (
	stateActive renderState = iota
	stateError
	stateSubmit
	stateCancel
)

func (m *model) state() renderState {
	switch {
	case m.outcome == submitted:
		return stateSubmit
	case m.outcome != pending:
		return stateCancel
	case m.errMsg != "":
		return stateError
	}
	return stateActive
}

func (m *model) render() string {
	st := m.state()
	pt := m.paint
	symbol, bar := m.symbols(st)
	head := pt.Gray(pt.S(clack.Bar)) + "\n" +
		clack.WrapPrefixed(m.p.Message, m.columns, bar+"  ", symbol+"  ") + "\n"
	gray := pt.Gray(pt.S(clack.Bar))
	var body string
	switch st {
	case stateSubmit:
		body = gray + m.settled(false)
	case stateCancel:
		body = gray + m.settled(true)
		if m.trailingBar() {
			body += "\n" + gray
		}
	default:
		body = m.active(st)
	}
	if st == stateSubmit || st == stateCancel {
		body += "\n"
	}
	return head + body
}

// trailingBar says whether clack closes a cancelled question with an extra rail line:
// always, except after an empty text field or an empty multi-select.
func (m *model) trailingBar() bool {
	switch m.p.Kind {
	case textKind:
		return strings.TrimSpace(string(m.input)) != ""
	case multiSelectKind:
		return len(m.picked) > 0
	}
	return true
}

func (m *model) symbols(st renderState) (symbol, bar string) {
	pt := m.paint
	switch st {
	case stateSubmit:
		return pt.Green(pt.S(clack.StepSubmit)), pt.Green(pt.S(clack.Bar))
	case stateCancel:
		return pt.Red(pt.S(clack.StepCancel)), pt.Red(pt.S(clack.Bar))
	case stateError:
		return pt.Yellow(pt.S(clack.StepError)), pt.Yellow(pt.S(clack.Bar))
	}
	return pt.Cyan(pt.S(clack.StepActive)), pt.Cyan(pt.S(clack.Bar))
}

// settled is the answer as clack leaves it on screen: dimmed, or struck through when
// the question was left with Esc or Ctrl+C. It starts with the gap after the rail.
func (m *model) settled(cancelled bool) string {
	pt := m.paint
	style := pt.Dim
	if cancelled {
		style = pt.Strike
	}
	var text string
	switch m.p.Kind {
	case textKind:
		if len(m.input) == 0 {
			return ""
		}
		text = style(string(m.input))
	case selectKind:
		text = style(m.p.Options[m.pos].Label)
	case confirmKind:
		text = style(m.confirmLabel(m.yes))
	case multiSelectKind:
		var labels []string
		for _, o := range m.p.Options {
			if slices.Contains(m.picked, o.Value) {
				labels = append(labels, style(o.Label))
			}
		}
		switch {
		case len(labels) > 0:
			text = strings.Join(labels, pt.Dim(", "))
		case cancelled:
			return ""
		default:
			text = pt.Dim("none")
		}
	}
	return clack.WrapPrefixed(text, m.columns, pt.Gray(pt.S(clack.Bar))+"  ", "  ")
}

func (m *model) confirmLabel(yes bool) string {
	if yes {
		return m.p.Active
	}
	return m.p.Inactive
}

func (m *model) active(st renderState) string {
	pt := m.paint
	bar := pt.Cyan(pt.S(clack.Bar)) + "  "
	end := pt.Cyan(pt.S(clack.BarEnd))
	switch m.p.Kind {
	case textKind:
		if st == stateError {
			return pt.Yellow(pt.S(clack.Bar)) + "  " + m.inputWithCursor() + "\n" +
				pt.Yellow(pt.S(clack.BarEnd)) + "  " + pt.Yellow(m.errMsg) + "\n"
		}
		return bar + m.inputWithCursor() + "\n" + end + "\n"
	case confirmKind:
		on := func(label string) string { return pt.Green(pt.S(clack.RadioActive)) + " " + label }
		off := func(label string) string { return pt.Dim(pt.S(clack.RadioInactive)) + " " + pt.Dim(label) }
		yes, no := off(m.p.Active), on(m.p.Inactive)
		if m.yes {
			yes, no = on(m.p.Active), off(m.p.Inactive)
		}
		return bar + yes + " " + pt.Dim("/") + " " + no + "\n" + end + "\n"
	}
	var lines []string
	for i, o := range m.p.Options {
		lines = append(lines, strings.Split(clack.Wrap(m.optionLine(o, i == m.pos), m.columns-3), "\n")...)
	}
	keys := []string{pt.Dim("↑/↓") + " to navigate", pt.Dim("Enter:") + " confirm"}
	if m.p.Kind == multiSelectKind {
		keys = slices.Insert(keys, 1, pt.Dim("Space:")+" select")
	}
	lines = append(lines, strings.Split(clack.Wrap(strings.Join(keys, " • "), m.columns-3), "\n")...)
	return bar + strings.Join(lines, "\n"+bar) + "\n" + end + "\n"
}

// optionLine styles one option the way clack's select and multiselect do: the
// highlighted one in full with its hint, the rest dimmed.
func (m *model) optionLine(o option, highlighted bool) string {
	pt := m.paint
	hint := ""
	if o.Hint != "" {
		hint = " " + pt.Dim("("+o.Hint+")")
	}
	if m.p.Kind == selectKind {
		if highlighted {
			return pt.Green(pt.S(clack.RadioActive)) + " " + o.Label + hint
		}
		return pt.Dim(pt.S(clack.RadioInactive)) + " " + pt.Dim(o.Label)
	}
	picked := slices.Contains(m.picked, o.Value)
	switch {
	case highlighted && picked:
		return pt.Green(pt.S(clack.CheckboxSelected)) + " " + o.Label + hint
	case highlighted:
		return pt.Cyan(pt.S(clack.CheckboxActive)) + " " + o.Label + hint
	case picked:
		return pt.Green(pt.S(clack.CheckboxSelected)) + " " + pt.Dim(o.Label) + hint
	}
	return pt.Dim(pt.S(clack.CheckboxInactive)) + " " + pt.Dim(o.Label)
}

func (m *model) inputWithCursor() string {
	pt := m.paint
	if len(m.input) == 0 {
		ph := []rune(m.p.Placeholder)
		if len(ph) == 0 {
			return pt.Inverse(pt.Hidden("_"))
		}
		return pt.Inverse(string(ph[0])) + pt.Dim(string(ph[1:]))
	}
	if m.cursor >= len(m.input) {
		return string(m.input) + "█"
	}
	return string(m.input[:m.cursor]) + pt.Inverse(string(m.input[m.cursor])) + string(m.input[m.cursor+1:])
}
