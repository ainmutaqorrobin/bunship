package prompts

import (
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/agents"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/skills"
)

// The --yes defaults are the recommendations; every prompt marks its default so a
// first-time user can just press Enter down the list.
const recommended = " (recommended)"

// Question messages. Tests and the summary navigation refer to them by constant.
const (
	msgDir     = "Where should the project be created?"
	msgWeb     = "Web frontend?"
	msgMobile  = "Mobile app?"
	msgAPI     = "API backend?"
	msgDocker  = "Docker? (Dockerfiles + docker compose)"
	msgCICD    = "CI/CD? (GitHub Actions: checks on PR + VPS deploy pipeline)"
	msgAgents  = "Format-on-edit hooks for AI coding agents? (space to toggle)"
	msgSkills  = "Skills for those agents? Best-practice playbooks they load before writing code (space to toggle)"
	msgProceed = "Proceed?"

	dirRequired = "A directory name is required."
)

type kind int

const (
	textKind kind = iota
	selectKind
	multiSelectKind
	confirmKind
)

type option struct {
	Value string
	Label string
	Hint  string
}

// prompt is everything a renderer needs to draw one question. Initial* fields carry the
// previous answer, so stepping back lands on what was chosen.
type prompt struct {
	Kind    kind
	Message string
	// Placeholder is the greyed-out example in an empty text field.
	Placeholder string
	// RequiredMsg, when set, rejects a blank text answer with this message.
	RequiredMsg string
	Options     []option
	// Initial is the starting text, or the starting option of a select.
	Initial string
	// InitialValues are the options a multi-select starts with checked.
	InitialValues []string
	InitialYes    bool
	// Active and Inactive label a confirm's two choices.
	Active, Inactive string
	// NoteTitle and NoteBody describe a note box printed before the question.
	NoteTitle, NoteBody string
}

// answer is one submitted prompt: Text for text and select, Values for a multi-select
// (in the order they were checked, as clack reports them), Yes for a confirm.
type answer struct {
	Text   string
	Values []string
	Yes    bool
}

type questionID int

// Questions in the order they are asked.
const (
	qDir questionID = iota
	qWeb
	qMobile
	qAPI
	qDocker
	qCICD
	qAgents
	qSkills
	// qProceed is the summary. It is a question too: Esc there re-opens the last real one.
	qProceed
	numQuestions
)

// partial holds the answers so far; nil means not answered (yet).
type partial struct {
	dir              *string
	web, mobile, api *string
	docker, cicd     *bool
	agents           *[]config.AgentID
	skills           *[]config.SkillPackID
}

// flow is the question state machine, free of any terminal I/O. next settles on the
// question to ask (skipping what flags answered and what earlier answers made moot),
// submit records an answer and moves on, back returns to the previously asked question.
type flow struct {
	pre config.Pre
	a   partial
	i   questionID
	// history holds the questions actually asked, so back skips prefilled and moot ones
	// exactly the way going forward does.
	history []questionID
}

func newFlow(pre config.Pre) *flow {
	return &flow{pre: pre, a: partial{
		dir: pre.DirArg, web: pre.Web, mobile: pre.Mobile, api: pre.API,
		docker: pre.Docker, cicd: pre.CICD, agents: pre.Agents, skills: pre.Skills,
	}}
}

// prefilled reports whether a flag already answered q.
func (f *flow) prefilled(q questionID) bool {
	switch q {
	case qDir:
		return f.pre.DirArg != nil
	case qWeb:
		return f.pre.Web != nil
	case qMobile:
		return f.pre.Mobile != nil
	case qAPI:
		return f.pre.API != nil
	case qDocker:
		return f.pre.Docker != nil
	case qCICD:
		return f.pre.CICD != nil
	case qAgents:
		return f.pre.Agents != nil
	case qSkills:
		return f.pre.Skills != nil
	}
	return false
}

// relevant reports whether earlier answers leave q meaningful; when they do not, off
// resets q's answer instead of asking.
func (f *flow) relevant(q questionID) bool {
	switch q {
	case qCICD:
		return f.a.docker != nil && *f.a.docker
	case qSkills:
		return f.a.agents != nil && len(*f.a.agents) > 0
	}
	return true
}

func (f *flow) off(q questionID) {
	switch q {
	case qCICD:
		f.a.cicd = new(false)
	case qSkills:
		f.a.skills = &[]config.SkillPackID{}
	}
}

// next returns the question to ask now, or false when the flow is complete. Calling it
// again without submit or back returns the same question.
func (f *flow) next() (prompt, bool) {
	for ; f.i < numQuestions; f.i++ {
		if !f.relevant(f.i) {
			f.off(f.i)
			continue
		}
		if f.prefilled(f.i) {
			continue
		}
		return f.prompt(f.i), true
	}
	return prompt{}, false
}

// submit records the answer to the current question and moves past it. It returns
// ErrCancelled when the answer is "No" to the summary.
func (f *flow) submit(ans answer) error {
	q := f.i
	switch q {
	case qDir:
		f.a.dir = &ans.Text
	case qWeb:
		f.a.web = &ans.Text
	case qMobile:
		f.a.mobile = &ans.Text
	case qAPI:
		f.a.api = &ans.Text
	case qDocker:
		f.a.docker = &ans.Yes
	case qCICD:
		f.a.cicd = &ans.Yes
	case qAgents:
		f.a.agents = new(ids[config.AgentID](ans.Values))
	case qSkills:
		f.a.skills = new(ids[config.SkillPackID](ans.Values))
	case qProceed:
		if !ans.Yes {
			return ErrCancelled
		}
	}
	f.history = append(f.history, q)
	f.i++
	return nil
}

// back returns to the previously asked question, keeping every answer so it seeds the
// re-asked prompt. It reports false when there is nothing to go back to.
func (f *flow) back() bool {
	if len(f.history) == 0 {
		return false
	}
	f.i = f.history[len(f.history)-1]
	f.history = f.history[:len(f.history)-1]
	return true
}

// answers converts the collected answers into the config's shape.
func (f *flow) answers() config.Answers {
	out := config.Answers{
		Dir: deref(f.a.dir), Web: deref(f.a.web), Mobile: deref(f.a.mobile), API: deref(f.a.api),
		Docker: deref(f.a.docker), CICD: deref(f.a.cicd),
		Agents: []config.AgentID{}, Skills: []config.SkillPackID{},
	}
	if f.a.agents != nil {
		out.Agents = append(out.Agents, *f.a.agents...)
	}
	if f.a.skills != nil {
		out.Skills = append(out.Skills, *f.a.skills...)
	}
	return out
}

func (f *flow) prompt(q questionID) prompt {
	switch q {
	case qDir:
		return prompt{
			Kind: textKind, Message: msgDir, Placeholder: "my-startup",
			RequiredMsg: dirRequired, Initial: deref(f.a.dir),
		}
	case qWeb:
		return prompt{Kind: selectKind, Message: msgWeb, Initial: or(f.a.web, "next"), Options: []option{
			{"next", "Next.js" + recommended, "React, SSR, App Router"},
			{"react-vite", "React + Vite", "SPA"},
			{"nuxt", "Nuxt", "Vue, SSR"},
			{"none", "None", ""},
		}}
	case qMobile:
		return prompt{Kind: selectKind, Message: msgMobile, Initial: or(f.a.mobile, "none"), Options: []option{
			{"none", "None" + recommended, "web + API first; mobile can wait"},
			{"expo", "Expo", "React Native + expo-router"},
		}}
	case qAPI:
		return prompt{Kind: selectKind, Message: msgAPI, Initial: or(f.a.api, "nest"), Options: []option{
			{"nest", "NestJS" + recommended, "structured, batteries included"},
			{"hono", "Hono", "ultralight, Bun-native"},
			{"express", "Express", "the classic"},
			{"fastify", "Fastify", "fast, schema-driven"},
			{"none", "None", ""},
		}}
	case qDocker:
		return confirm(msgDocker, or(f.a.docker, true))
	case qCICD:
		return confirm(msgCICD, or(f.a.cicd, true))
	case qAgents:
		opts := make([]option, 0, len(agents.Hooks))
		for _, h := range agents.Hooks {
			label := h.Label
			if h.ID == "claude" {
				label += recommended
			}
			opts = append(opts, option{string(h.ID), label, h.Hint})
		}
		return prompt{
			Kind: multiSelectKind, Message: msgAgents, Options: opts,
			InitialValues: strs(or(f.a.agents, []config.AgentID{"claude"})),
		}
	case qSkills:
		return prompt{
			Kind: multiSelectKind, Message: msgSkills, Options: f.skillOptions(),
			InitialValues: strs(or(f.a.skills, []config.SkillPackID{"stack"})),
		}
	case qProceed:
		p := prompt{Kind: confirmKind, Message: msgProceed, InitialYes: true, Active: "Yes", Inactive: "No"}
		p.NoteTitle, p.NoteBody = "Creating ./"+deref(f.a.dir), f.summary()
		return p
	}
	panic("prompts: unknown question")
}

func confirm(message string, initial bool) prompt {
	return prompt{
		Kind: confirmKind, Message: message, InitialYes: initial,
		Active: "Yes" + recommended, Inactive: "No",
	}
}

// skillOptions names, in the "stack" hint, exactly the skills the chosen stacks would
// install, so the choice is informed rather than abstract.
func (f *flow) skillOptions() []option {
	planned := skills.Planned(config.Config{
		Stacks: config.Stacks{Web: pick(f.a.web), Mobile: pick(f.a.mobile), API: pick(f.a.api)},
		Skills: []config.SkillPackID{"stack"},
	})
	names := make([]string, len(planned))
	for i, s := range planned {
		names[i] = s.Name
	}
	opts := []option{{
		Value: "stack",
		Label: "Your frameworks" + recommended,
		Hint: strings.Join(names, ", ") + " — official or author-maintained; agents follow each " +
			"framework's conventions instead of guessing from training data",
	}}
	for _, p := range skills.ExtraPacks {
		opts = append(opts, option{string(p.ID), p.Label, p.Hint})
	}
	return opts
}

func (f *flow) summary() string {
	yesNo := func(b *bool) string {
		if b != nil && *b {
			return "yes"
		}
		return "no"
	}
	list := func(v []string) string {
		if len(v) == 0 {
			return "none"
		}
		return strings.Join(v, ", ")
	}
	return strings.Join([]string{
		"web      " + deref(f.a.web),
		"mobile   " + deref(f.a.mobile),
		"api      " + deref(f.a.api),
		"docker   " + yesNo(f.a.docker),
		"ci/cd    " + yesNo(f.a.cicd),
		"agents   " + list(strs(deref(f.a.agents))),
		"skills   " + list(strs(deref(f.a.skills))),
	}, "\n")
}

// pick maps a prompt value to a config slot: "none" (or unanswered) is no stack.
func pick(v *string) config.StackID {
	if v == nil || *v == "none" {
		return ""
	}
	return config.StackID(*v)
}

func deref[T any](v *T) T {
	var zero T
	if v == nil {
		return zero
	}
	return *v
}

func or[T any](v *T, def T) T {
	if v == nil {
		return def
	}
	return *v
}

func strs[T ~string](v []T) []string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = string(s)
	}
	return out
}

func ids[T ~string](v []string) []T {
	out := make([]T, len(v))
	for i, s := range v {
		out[i] = T(s)
	}
	return out
}
