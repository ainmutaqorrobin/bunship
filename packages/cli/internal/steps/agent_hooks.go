package steps

import (
	"context"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/agents"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
)

// AgentHooks writes one shared format/lint script plus a tiny per-agent hook config
// pointing at it, so every edit an AI agent makes is already oxlint --fix'd and oxfmt'd
// before a human runs `bun run check`. Runs after tooling, which owns the extension list
// the script mirrors and the knip/.gitignore entries these files need.
var AgentHooks = Step{
	ID:      "agent-hooks",
	Title:   "Writing AI agent format-on-edit hooks",
	Enabled: func(cfg config.Config) bool { return len(cfg.Agents) > 0 },
	Run:     runAgentHooks,
}

func runAgentHooks(_ context.Context, rc *RunContext, task report.Task) error {
	hooks := agents.Selected(rc.Cfg.Agents)
	w := &rootWriter{root: rc.Cfg.TargetDir}

	task.Update(agents.FormatScript)
	w.template("agent-hooks/agent-format.ts.tpl", agents.FormatScript, tmpl.Vars{
		// Regex alternation of the oxfmt-only extensions tooling settled on (json, md, vue, …).
		"formatExts": strings.Join(rc.FormatExtensions, "|"),
	})

	ids := make([]config.AgentID, 0, len(hooks))
	files := []string{}
	for _, h := range hooks {
		task.Update(h.Label)
		ids = append(ids, h.ID)
		for _, f := range h.Files {
			w.json(f.Path, f.Content)
			files = append(files, f.Path)
		}
	}
	if w.err != nil {
		return w.err
	}

	rc.AgentHooks = &manifest.AgentHooks{Agents: ids, Script: agents.FormatScript, Files: files}
	return nil
}
