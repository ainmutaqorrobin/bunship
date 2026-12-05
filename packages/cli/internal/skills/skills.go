// Package skills plans the Agent Skills (SKILL.md packs) a run installs. Vercel's
// `skills` CLI (skills.sh) is the "official scaffolder" for them: it resolves a GitHub
// repo, picks the named SKILL.md directories and writes them where each agent looks.
package skills

import (
	"sort"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

// CLIPin is the major-pinned skills CLI; stacks.ResolvePin strips it under
// SCAFFOLDER_CANARY so the nightly catches a breaking CLI change first.
const CLIPin = "skills@1"

// LockFile is written by the skills CLI at the repo root; its hashes let
// `bunx skills update` diff upstream.
const LockFile = "skills-lock.json"

// Pack is a stack-independent skill pack.
type Pack struct {
	ID    config.SkillPackID
	Label string
	// Hint is the prompt hint: the advantage of switching it on.
	Hint   string
	Skills []stacks.SkillRef
}

// ExtraPacks are offered alongside the per-adapter "stack" set. Kept to two deliberately:
// both are Vercel/Anthropic-maintained and stack-agnostic, and each adds ~80 files per
// agent copy — a skill nobody asked for is context an agent pays for.
var ExtraPacks = []Pack{
	{
		ID:    "web-design",
		Label: "Web design guidelines",
		Hint:  `accessibility + UX audit rules; "review my UI" gets a real checklist`,
		Skills: []stacks.SkillRef{{
			Source: "vercel-labs/agent-skills",
			Name:   "web-design-guidelines",
			By:     "Vercel",
			About:  "Web Interface Guidelines: 100+ accessibility, UX and interaction rules. Load when reviewing or auditing UI.",
		}},
	},
	{
		ID:    "frontend-design",
		Label: "Frontend design",
		Hint:  "opinionated visual direction for new UI instead of template defaults",
		Skills: []stacks.SkillRef{{
			Source: "anthropics/skills",
			Name:   "frontend-design",
			By:     "Anthropic",
			About:  "Distinctive, intentional visual design (typography, colour, layout) for new or reshaped UI.",
		}},
	},
}

// PackByID returns the extra pack for id.
func PackByID(id config.SkillPackID) (Pack, bool) {
	for _, p := range ExtraPacks {
		if p.ID == id {
			return p, true
		}
	}
	return Pack{}, false
}

// agentTarget is how the skills CLI names an agent and where it puts the copy. Cursor,
// Codex, Copilot and Gemini all read the shared .agents/skills/; Claude Code and Windsurf
// only read their own directory, so those get a second physical copy.
var agentTarget = map[config.AgentID]struct{ key, dir string }{
	"claude":   {"claude-code", ".claude/skills"},
	"cursor":   {"cursor", ".agents/skills"},
	"copilot":  {"github-copilot", ".agents/skills"},
	"codex":    {"codex", ".agents/skills"},
	"gemini":   {"gemini-cli", ".agents/skills"},
	"windsurf": {"windsurf", ".windsurf/skills"},
}

// CLIAgentKeys maps agent ids to the skills CLI's -a values.
func CLIAgentKeys(agents []config.AgentID) []string {
	out := make([]string, 0, len(agents))
	for _, id := range agents {
		out = append(out, agentTarget[id].key)
	}
	return out
}

// Dirs returns the distinct, sorted root-relative directories the agents read skills from.
func Dirs(agents []config.AgentID) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range agents {
		if d := agentTarget[id].dir; !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// Planned returns every skill a run installs: the selected adapters' own sets when
// "stack" is on, plus any extra packs, de-duplicated by name (react-vite and next share
// Vercel's React skill, and the CLI would refuse the same name twice anyway).
func Planned(cfg config.Config) []stacks.SkillRef {
	var out []stacks.SkillRef
	seen := map[string]bool{}
	push := func(r stacks.SkillRef) {
		if !seen[r.Name] {
			seen[r.Name] = true
			out = append(out, r)
		}
	}
	if cfg.HasSkillPack("stack") {
		for _, a := range stacks.Selected(cfg.Stacks) {
			for _, r := range a.Skills {
				push(r)
			}
		}
	}
	for _, id := range cfg.Skills {
		if p, ok := PackByID(id); ok {
			for _, r := range p.Skills {
				push(r)
			}
		}
	}
	return out
}

// SourceGroup is the skills from one repo — one skills CLI invocation (one clone).
type SourceGroup struct {
	Source string
	Refs   []stacks.SkillRef
}

// GroupBySource groups skills by source repo, in first-seen order.
func GroupBySource(refs []stacks.SkillRef) []SourceGroup {
	var out []SourceGroup
	index := map[string]int{}
	for _, r := range refs {
		i, ok := index[r.Source]
		if !ok {
			i = len(out)
			index[r.Source] = i
			out = append(out, SourceGroup{Source: r.Source})
		}
		out[i].Refs = append(out[i].Refs, r)
	}
	return out
}
