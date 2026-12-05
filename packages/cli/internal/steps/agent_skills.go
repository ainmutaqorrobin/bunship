package steps

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/proc"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/skills"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

// Each source is a git clone of a public repo; the largest (anthropics/skills) is tens of MB.
const skillsInstallTimeout = 5 * time.Minute

// jsSpace is JavaScript's \s (and what String.prototype.trim strips). Go's \s and
// strings.TrimSpace disagree with it on \v, NBSP, U+FEFF and friends.
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// decorationRe matches ANSI colour codes plus clack's guide/step glyphs, so a warning
// reads as plain text.
var decorationRe = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]|^[" + jsSpace + "│┌└├■●◇◆▲✓✗○◒◐◓◑]+")

var failureLineRe = regexp.MustCompile(`(?i)fail|error|no matching|not found|denied|timeout`)

var jsSpaceRe = regexp.MustCompile("^[" + jsSpace + "]+|[" + jsSpace + "]+$")

// failureReason picks the root cause: the FIRST failure line the skills CLI prints
// ("Failed to clone repository", "No matching skills found for: x"); everything after it
// is advice and a generic "Installation failed" footer.
func failureReason(err error) string {
	var tail []string
	var t errs.Tailer
	if errors.As(err, &t) {
		tail = t.TailLines()
	}
	lines := make([]string, len(tail))
	for i, l := range tail {
		lines[i] = jsSpaceRe.ReplaceAllString(decorationRe.ReplaceAllString(l, ""), "")
	}
	for _, l := range lines {
		if failureLineRe.MatchString(l) {
			return l
		}
	}
	if len(lines) > 0 {
		return lines[len(lines)-1]
	}
	return err.Error()
}

// AgentSkills installs the planned SKILL.md packs by driving the skills CLI once per
// source repo — the same "official scaffolder, not vendored boilerplate" rule the apps
// follow, so a generated repo carries whatever the skill's maintainer ships today.
//
// Runs BEFORE tooling, which writes the AGENTS.md skills table and the
// oxfmt/oxlint/knip ignores from rc.AgentSkills — i.e. from what actually landed. A
// third-party repo renaming a directory must not cost the user the whole scaffold, so
// failures here degrade to a warning plus a failed entry in the manifest.
var AgentSkills = Step{
	ID:    "agent-skills",
	Title: "Installing agent skills (skills.sh)",
	Enabled: func(cfg config.Config) bool {
		return len(cfg.Skills) > 0 && len(cfg.Agents) > 0
	},
	Run: runAgentSkills,
}

func runAgentSkills(ctx context.Context, rc *RunContext, task report.Task) error {
	cfg := rc.Cfg
	root := cfg.TargetDir
	planned := skills.Planned(cfg)
	agentKeys := skills.CLIAgentKeys(cfg.Agents)
	dirs := skills.Dirs(cfg.Agents)
	cli := stacks.ResolvePin(skills.CLIPin)

	failed := []manifest.FailedSkill{}
	// Sequential on purpose: every CLI call read-modify-writes skills-lock.json.
	for _, group := range skills.GroupBySource(planned) {
		task.Update(group.Source + " (" + cli + ")")
		// --copy is load-bearing: the default symlink mode needs Developer Mode or admin
		// on Windows, and without it the CLI exits 0 while silently writing nothing for
		// Claude Code and Windsurf. -a/-s are space-separated variadics (commas are rejected).
		args := []string{cli, "add", group.Source, "-s"}
		for _, r := range group.Refs {
			args = append(args, r.Name)
		}
		args = append(args, "-a")
		args = append(args, agentKeys...)
		args = append(args, "-y", "--copy")
		_, err := proc.Run(ctx, "bunx", args, proc.Options{
			Dir:     root,
			Verbose: cfg.Verbose,
			Timeout: skillsInstallTimeout,
		})
		if err == nil {
			continue
		}
		// A cancelled run (Ctrl+C, or a failed sibling in this concurrent stage) is not
		// a skills failure to degrade into a warning; stop instead of cloning the rest.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Whole source unreachable (repo gone/renamed, offline) or none of the names matched.
		reason := failureReason(err)
		for _, r := range group.Refs {
			failed = append(failed, manifest.FailedSkill{Name: r.Name, Source: group.Source, Reason: reason})
		}
		rc.Report.Warn("Skills from " + group.Source + " were not installed: " + reason)
	}

	// The CLI reports success per skill it *matched*: a renamed skill among valid ones is
	// dropped with exit 0, so check the output exists everywhere an agent will look.
	failedNames := map[string]bool{}
	for _, f := range failed {
		failedNames[f.Name] = true
	}
	installed := []manifest.Skill{}
	for _, s := range planned {
		if failedNames[s.Name] {
			continue
		}
		var missingIn []string
		for _, dir := range dirs {
			if !fsx.PathExists(filepath.Join(root, dir, s.Name, "SKILL.md")) {
				missingIn = append(missingIn, dir)
			}
		}
		if len(missingIn) == 0 {
			installed = append(installed, manifest.Skill{Name: s.Name, Source: s.Source})
			continue
		}
		reason := "not found in https://github.com/" + s.Source + " (renamed upstream?) — missing under " +
			strings.Join(missingIn, ", ")
		failed = append(failed, manifest.FailedSkill{Name: s.Name, Source: s.Source, Reason: reason})
		rc.Report.Warn("Skill " + s.Name + " was not installed: " + reason)
	}

	if len(failed) > 0 {
		rc.Report.Warn(fmt.Sprintf(
			"%d of %d skills missing — see `agentSkills.failed`; retry later with `bunx %s add <source> --skill <name>`.",
			len(failed), len(planned), cli))
	}

	rc.AgentSkills = &manifest.AgentSkills{
		Packs:     cfg.Skills,
		Installed: installed,
		Failed:    failed,
		Dirs:      dirs,
		Lock:      skills.LockFile,
	}
	return nil
}
