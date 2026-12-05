// Package agents is the registry of coding agents → the hook config file each one reads.
// Every config points at one shared script (scripts/agent-format.ts), which handles each
// agent's stdin payload shape, so the configs stay trivial pointers.
package agents

import (
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

// FormatScript is the root-relative path of the shared hook script.
const FormatScript = "scripts/agent-format.ts"

// One command for every agent and every OS: `bun` is a hard requirement of generated
// repos, and a bare `bun <script>` needs no shell features, so it runs unchanged under
// bash, cmd, and PowerShell — Copilot even asks for both variants.
const command = "bun " + FormatScript

// HookFile is a file an agent hook writes at the repo root, serialized as JSON.
type HookFile struct {
	Path    string
	Content *jsonx.Object
}

// Hook is one agent's hook contract.
type Hook struct {
	ID    config.AgentID
	Label string
	// Hint is the prompt hint: how the agent runs the hook.
	Hint  string
	Files []HookFile
	// Gitignore lines this agent needs at the root.
	Gitignore []string
}

func cmdHook(timeout int) *jsonx.Object {
	return jsonx.O("type", "command", "command", command, "timeout", timeout)
}

// Hooks mirrors each agent's documented hook contract, in config.AgentIDs order. All of
// them pipe a JSON description of the edit to the command on stdin; the shapes differ
// (Claude/Gemini: tool_input.file_path, Cursor: file_path, Windsurf: tool_info.file_path,
// Copilot: toolArgs as a JSON string, Codex: an apply_patch body).
var Hooks = []Hook{
	{
		ID: "claude", Label: "Claude Code", Hint: ".claude/settings.json PostToolUse",
		Files: []HookFile{{".claude/settings.json", jsonx.O("hooks", jsonx.O(
			"PostToolUse", []any{jsonx.O(
				// Unanchored regex: also catches MultiEdit / NotebookEdit; the script
				// skips anything it cannot format.
				"matcher", "Edit|Write",
				"hooks", []any{cmdHook(30)},
			)},
		))}},
		// Per-user permission grants land here; never commit them.
		Gitignore: []string{".claude/settings.local.json"},
	},
	{
		ID: "cursor", Label: "Cursor", Hint: ".cursor/hooks.json afterFileEdit",
		Files: []HookFile{{".cursor/hooks.json", jsonx.O(
			"version", 1,
			"hooks", jsonx.O("afterFileEdit", []any{jsonx.O("command", command)}),
		)}},
	},
	{
		ID: "copilot", Label: "GitHub Copilot", Hint: ".github/hooks/format.json postToolUse (CLI + coding agent)",
		Files: []HookFile{{".github/hooks/format.json", jsonx.O(
			"version", 1,
			"hooks", jsonx.O("postToolUse", []any{jsonx.O(
				"type", "command",
				"matcher", "edit|create",
				"bash", command,
				"powershell", command,
				"timeoutSec", 30,
			)}),
		)}},
	},
	{
		ID: "codex", Label: "OpenAI Codex", Hint: ".codex/hooks.json PostToolUse",
		Files: []HookFile{{".codex/hooks.json", jsonx.O("hooks", jsonx.O(
			"PostToolUse", []any{jsonx.O(
				// Codex edits files through apply_patch; the touched paths are only in
				// the patch body, which the script parses.
				"matcher", "apply_patch",
				"hooks", []any{cmdHook(30)},
			)},
		))}},
	},
	{
		ID: "gemini", Label: "Gemini CLI", Hint: ".gemini/settings.json AfterTool",
		Files: []HookFile{{".gemini/settings.json", jsonx.O("hooks", jsonx.O(
			"AfterTool", []any{jsonx.O(
				"matcher", "write_file|replace",
				"hooks", []any{jsonx.O(
					"name", "format-edited-file",
					"type", "command",
					"command", command,
					// Gemini's timeout is milliseconds, unlike the others.
					"timeout", 30000,
				)},
			)},
		))}},
	},
	{
		ID: "windsurf", Label: "Windsurf", Hint: ".windsurf/hooks.json post_write_code",
		Files: []HookFile{{".windsurf/hooks.json", jsonx.O("hooks", jsonx.O(
			"post_write_code", []any{jsonx.O("command", command, "show_output", false)},
		))}},
	},
}

// ByID returns the hook for id.
func ByID(id config.AgentID) (Hook, bool) {
	for _, h := range Hooks {
		if h.ID == id {
			return h, true
		}
	}
	return Hook{}, false
}

// Selected returns the chosen hooks in registry order, regardless of how they were listed.
func Selected(ids []config.AgentID) []Hook {
	chosen := map[config.AgentID]bool{}
	for _, id := range ids {
		chosen[id] = true
	}
	var out []Hook
	for _, h := range Hooks {
		if chosen[h.ID] {
			out = append(out, h)
		}
	}
	return out
}
