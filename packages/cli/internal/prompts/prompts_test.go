package prompts

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/skills"
)

// reply is one scripted response to a prompt.
type reply struct {
	ans answer
	err error
}

var (
	esc   = reply{err: errBack}
	ctrlC = reply{err: ErrCancelled}
)

func text(s string) reply         { return reply{ans: answer{Text: s}} }
func yes(b bool) reply            { return reply{ans: answer{Yes: b}} }
func multi(v ...string) reply     { return reply{ans: answer{Values: v}} }
func scriptOf(r ...reply) []reply { return r }

// scriptedUI stands in for the terminal: each prompt pops the next reply, exactly what
// the bubbletea layer returns for Enter, Esc or Ctrl+C.
type scriptedUI struct {
	t         *testing.T
	script    []reply
	asked     []prompt
	intros    []string
	messages  []string
	notes     [][2]string
	cancelled []string
}

func (u *scriptedUI) intro(title string)      { u.intros = append(u.intros, title) }
func (u *scriptedUI) message(m string)        { u.messages = append(u.messages, m) }
func (u *scriptedUI) note(body, title string) { u.notes = append(u.notes, [2]string{title, body}) }
func (u *scriptedUI) cancel(m string)         { u.cancelled = append(u.cancelled, m) }

func (u *scriptedUI) ask(p prompt) (answer, error) {
	u.t.Helper()
	u.asked = append(u.asked, p)
	if len(u.script) == 0 {
		u.t.Fatalf("prompt %q asked after the script ran out; asked so far: %q", p.Message, u.askedMessages())
	}
	r := u.script[0]
	u.script = u.script[1:]
	return r.ans, r.err
}

func (u *scriptedUI) askedMessages() []string {
	out := make([]string, len(u.asked))
	for i, p := range u.asked {
		out[i] = p.Message
	}
	return out
}

func run(t *testing.T, pre config.Pre, script []reply) (*scriptedUI, config.Answers, error) {
	t.Helper()
	u := &scriptedUI{t: t, script: script}
	a, err := collect(pre, u)
	if err == nil && len(u.script) > 0 {
		t.Errorf("collect() finished with %d scripted replies unused", len(u.script))
	}
	return u, a, err
}

// happyPath answers every question with its recommended choice.
func happyPath() []reply {
	return scriptOf(text("my-app"), text("next"), text("none"), text("nest"), yes(true), yes(true),
		multi("claude"), multi("stack"), yes(true))
}

func TestCollectHappyPathAsksEveryQuestionOnce(t *testing.T) {
	t.Parallel()
	u, got, err := run(t, config.Pre{}, happyPath())
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	want := config.Answers{
		Dir: "my-app", Web: "next", Mobile: "none", API: "nest", Docker: true, CICD: true,
		Agents: []config.AgentID{"claude"}, Skills: []config.SkillPackID{"stack"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collect() = %+v, want %+v", got, want)
	}
	wantAsked := []string{msgDir, msgWeb, msgMobile, msgAPI, msgDocker, msgCICD, msgAgents, msgSkills, msgProceed}
	if got := u.askedMessages(); !slices.Equal(got, wantAsked) {
		t.Errorf("collect() asked %q, want %q", got, wantAsked)
	}
	if !slices.Equal(u.intros, []string{branding.BinName}) || !slices.Equal(u.messages, []string{escHint}) {
		t.Errorf("collect() intro %q, messages %q; want [%s] and [%s]", u.intros, u.messages, branding.BinName, escHint)
	}
}

func TestCollectEscReasksThePreviousQuestion(t *testing.T) {
	t.Parallel()
	// Answer api, press Esc on docker → api again (changed), then continue.
	u, got, err := run(t, config.Pre{}, scriptOf(text("my-app"), text("next"), text("none"), text("nest"),
		esc, text("hono"), yes(true), yes(false), multi(), yes(true)))
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	if got.API != "hono" || !got.Docker || got.CICD || len(got.Skills) != 0 {
		t.Errorf("collect() = %+v, want api hono, docker on, cicd off, no skills", got)
	}
	var apiPrompts []prompt
	for _, p := range u.asked {
		if p.Message == msgAPI {
			apiPrompts = append(apiPrompts, p)
		}
	}
	if len(apiPrompts) != 2 {
		t.Fatalf("collect() asked %q %d times, want 2", msgAPI, len(apiPrompts))
	}
	// Stepping back lands on what was chosen before.
	if apiPrompts[1].Initial != "nest" {
		t.Errorf("re-asked %q starts at %q, want the earlier answer %q", msgAPI, apiPrompts[1].Initial, "nest")
	}
}

func TestCollectEscSkipsQuestionsFlagsAnswered(t *testing.T) {
	t.Parallel()
	// web/mobile/api come from flags; Esc on docker must land on the directory question.
	pre := config.Pre{Web: new("next"), Mobile: new("none"), API: new("nest")}
	u, got, err := run(t, pre, scriptOf(text("my-app"), esc, text("other-app"), yes(true), yes(true),
		multi("claude"), multi("stack"), yes(true)))
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	if got.Dir != "other-app" || got.Web != "next" || got.Mobile != "none" || got.API != "nest" {
		t.Errorf("collect() = %+v, want dir other-app and the flag stacks", got)
	}
	if got, want := u.askedMessages()[:3], []string{msgDir, msgDocker, msgDir}; !slices.Equal(got, want) {
		t.Errorf("collect() asked %q first, want %q", got, want)
	}
	if u.asked[2].Initial != "my-app" {
		t.Errorf("re-asked %q starts at %q, want %q", msgDir, u.asked[2].Initial, "my-app")
	}
}

func TestCollectEscOnSummaryReopensLastRealQuestion(t *testing.T) {
	t.Parallel()
	script := append(happyPath()[:8], esc, multi(), yes(true))
	u, got, err := run(t, config.Pre{}, script)
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	if len(got.Skills) != 0 {
		t.Errorf("collect().Skills = %v, want none", got.Skills)
	}
	asked := u.askedMessages()
	if got := asked[len(asked)-2]; got != msgSkills {
		t.Errorf("Esc on the summary re-asked %q, want %q", got, msgSkills)
	}
	if got := u.asked[len(u.asked)-2].InitialValues; !slices.Equal(got, []string{"stack"}) {
		t.Errorf("re-asked skills start with %v, want the earlier [stack]", got)
	}
	// The summary is shown each time it is reached, with what will be generated.
	if len(u.notes) != 2 {
		t.Fatalf("collect() printed %d summary notes, want 2", len(u.notes))
	}
	if title, body := u.notes[1][0], u.notes[1][1]; title != "Creating ./my-app" || !strings.Contains(body, "skills   none") {
		t.Errorf("second summary = %q / %q, want title Creating ./my-app and skills none", title, body)
	}
}

func TestCollectConditionalQuestionsResetWhenTheirConditionTurnsOff(t *testing.T) {
	t.Parallel()
	// cicd answered yes, then Esc twice to docker, flip it to no: cicd must become false
	// and never be asked again; no agents ⇒ skills not asked and empty.
	u, got, err := run(t, config.Pre{}, scriptOf(text("my-app"), text("next"), text("none"), text("nest"),
		yes(true), yes(true), esc, esc, yes(false), multi(), yes(true)))
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	if got.Docker || got.CICD || len(got.Agents) != 0 || len(got.Skills) != 0 {
		t.Errorf("collect() = %+v, want docker, cicd, agents and skills all off", got)
	}
	asked := u.askedMessages()
	after := asked[slices.Index(asked[5:], msgDocker)+5:]
	if slices.Contains(after, msgCICD) || slices.Contains(after, msgSkills) {
		t.Errorf("after docker was turned off, collect() asked %q; want neither CI/CD nor skills", after)
	}
}

func TestCollectQuits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		script []reply
	}{
		{"Ctrl+C aborts the whole run", scriptOf(text("my-app"), text("next"), ctrlC)},
		{"Esc on the first question has nowhere to go", scriptOf(esc)},
		{"No at the summary", append(happyPath()[:8], yes(false))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, err := run(t, config.Pre{}, tt.script)
			if !errors.Is(err, ErrCancelled) {
				t.Errorf("collect() error = %v, want ErrCancelled", err)
			}
			if !slices.Equal(u.cancelled, []string{cancelledMsg}) {
				t.Errorf("collect() printed cancellations %q, want [%q]", u.cancelled, cancelledMsg)
			}
		})
	}
}

func TestCollectPassesThroughRendererFailures(t *testing.T) {
	t.Parallel()
	boom := errors.New("no tty")
	u, _, err := run(t, config.Pre{}, scriptOf(reply{err: boom}))
	if !errors.Is(err, boom) || len(u.cancelled) != 0 {
		t.Errorf("collect() error = %v (cancellations %q), want the renderer's error and no cancel line", err, u.cancelled)
	}
}

func TestCollectAsksOnlyTheSummaryWhenFlagsAnswerEverything(t *testing.T) {
	t.Parallel()
	pre := config.Pre{
		DirArg: new("x"), Web: new("nuxt"), Mobile: new("expo"), API: new("none"),
		Docker: new(true), CICD: new(false),
		Agents: &[]config.AgentID{"cursor"}, Skills: &[]config.SkillPackID{"web-design"},
	}
	u, got, err := run(t, pre, scriptOf(yes(true)))
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	if got := u.askedMessages(); !slices.Equal(got, []string{msgProceed}) {
		t.Errorf("collect() asked %q, want only the summary", got)
	}
	want := config.Answers{
		Dir: "x", Web: "nuxt", Mobile: "expo", API: "none", Docker: true, CICD: false,
		Agents: []config.AgentID{"cursor"}, Skills: []config.SkillPackID{"web-design"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collect() = %+v, want %+v", got, want)
	}
	wantBody := "web      nuxt\nmobile   expo\napi      none\ndocker   yes\nci/cd    no\n" +
		"agents   cursor\nskills   web-design"
	if len(u.notes) != 1 || u.notes[0] != [2]string{"Creating ./x", wantBody} {
		t.Errorf("collect() summary = %q, want [Creating ./x %q]", u.notes, wantBody)
	}
}

func TestCollectFlagCICDYieldsToAnsweredNoDocker(t *testing.T) {
	t.Parallel()
	// The when-check runs before the prefilled one, exactly as in the TypeScript flow.
	pre := config.Pre{DirArg: new("x"), Web: new("next"), Mobile: new("none"), API: new("nest"), CICD: new(true)}
	_, got, err := run(t, pre, scriptOf(yes(false), multi(), yes(true)))
	if err != nil {
		t.Fatalf("collect() error = %v", err)
	}
	if got.Docker || got.CICD {
		t.Errorf("collect() docker=%t cicd=%t, want both off once docker is declined", got.Docker, got.CICD)
	}
}

// Every prompt marks the --yes default, so a first-timer can press Enter down the list.
func TestEveryPromptMarksTheYesDefaultAsRecommended(t *testing.T) {
	t.Parallel()
	none := func(id config.StackID) string {
		if id == "" {
			return "none"
		}
		return string(id)
	}
	tests := []struct {
		q    questionID
		want []string // values that carry the marker
	}{
		{qWeb, []string{none(config.YesDefaults.Web)}},
		{qMobile, []string{none(config.YesDefaults.Mobile)}},
		{qAPI, []string{none(config.YesDefaults.API)}},
		{qAgents, strs(config.YesDefaults.Agents)},
		{qSkills, strs(config.YesDefaults.Skills)},
	}
	for _, tt := range tests {
		p := newFlow(config.Pre{}).prompt(tt.q)
		var marked []string
		for _, o := range p.Options {
			if strings.HasSuffix(o.Label, recommended) {
				marked = append(marked, o.Value)
			}
		}
		if !slices.Equal(marked, tt.want) {
			t.Errorf("%q marks %v as recommended, want %v", p.Message, marked, tt.want)
		}
		// Unanswered, the prompt starts on the recommendation.
		start := p.InitialValues
		if p.Kind == selectKind {
			start = []string{p.Initial}
		}
		if !slices.Equal(start, tt.want) {
			t.Errorf("%q starts on %v, want the recommended %v", p.Message, start, tt.want)
		}
	}
	for _, tt := range []struct {
		q    questionID
		want bool
	}{{qDocker, config.YesDefaults.Docker}, {qCICD, config.YesDefaults.CICD}} {
		p := newFlow(config.Pre{}).prompt(tt.q)
		if p.Active != "Yes"+recommended || p.InitialYes != tt.want {
			t.Errorf("%q: Active=%q InitialYes=%t, want %q and %t", p.Message, p.Active, p.InitialYes,
				"Yes"+recommended, tt.want)
		}
	}
}

func TestSkillsHintNamesWhatTheStacksWouldInstall(t *testing.T) {
	t.Parallel()
	f := newFlow(config.Pre{Web: new("react-vite"), Mobile: new("none"), API: new("fastify")})
	p := f.prompt(qSkills)
	planned := skills.Planned(config.Config{
		Stacks: config.Stacks{Web: config.ReactVite, API: config.Fastify},
		Skills: []config.SkillPackID{"stack"},
	})
	if len(planned) == 0 {
		t.Fatal("skills.Planned(react-vite + fastify) is empty; the hint would name nothing")
	}
	var names []string
	for _, s := range planned {
		names = append(names, s.Name)
	}
	if hint := p.Options[0].Hint; !strings.HasPrefix(hint, strings.Join(names, ", ")+" — ") {
		t.Errorf("stack pack hint = %q, want it to start with %q", hint, strings.Join(names, ", "))
	}
	if got := len(p.Options); got != 1+len(skills.ExtraPacks) {
		t.Errorf("skills prompt offers %d options, want stack + %d extra packs", got, len(skills.ExtraPacks))
	}
}

func TestFlowNextIsIdempotentAndBackStopsAtTheStart(t *testing.T) {
	t.Parallel()
	f := newFlow(config.Pre{DirArg: new("x")})
	if f.back() {
		t.Errorf("back() before any answer = true, want false")
	}
	first, _ := f.next()
	again, _ := f.next()
	if first.Message != msgWeb || again.Message != msgWeb {
		t.Errorf("next() twice = %q, %q; want %q both times (dir is prefilled)", first.Message, again.Message, msgWeb)
	}
	if err := f.submit(answer{Text: "nuxt"}); err != nil {
		t.Fatalf("submit() error = %v", err)
	}
	if !f.back() {
		t.Fatalf("back() after one answer = false, want true")
	}
	if p, _ := f.next(); p.Message != msgWeb || p.Initial != "nuxt" {
		t.Errorf("after back(), next() = %q starting at %q; want %q starting at nuxt", p.Message, p.Initial, msgWeb)
	}
	if f.back() {
		t.Errorf("back() past the first asked question = true, want false")
	}
}
