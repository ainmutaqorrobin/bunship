package steps

import (
	"context"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/proc"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
)

const installTimeout = 15 * time.Minute

// Finalize initializes git, installs dependencies, formats once and makes the initial
// commit.
var Finalize = Step{
	ID:      "finalize",
	Title:   "Finalizing (git, install, first commit)",
	Enabled: always,
	Run:     runFinalize,
}

func runFinalize(ctx context.Context, rc *RunContext, task report.Task) error {
	cfg := rc.Cfg
	dir := cfg.TargetDir

	// Order matters: husky's `prepare` script (run by bun install) requires .git to exist.
	if cfg.Git {
		task.Update("git init")
		if _, err := proc.Run(ctx, "git", []string{"init", "-b", "main"}, proc.Options{Dir: dir}); err != nil {
			return err
		}
		rc.Git.Initialized = true
	}

	if cfg.Install {
		task.Update("bun install (first install can take a minute)")
		_, err := proc.Run(ctx, "bun", []string{"install"}, proc.Options{
			Dir:     dir,
			Verbose: cfg.Verbose,
			Timeout: installTimeout,
		})
		if err != nil {
			return err
		}

		// Scaffolders ship their own formatting style; normalize once so the repo
		// passes `bun run check` from its very first commit.
		task.Update("formatting (oxfmt)")
		if _, err := proc.Run(ctx, "bun", []string{"run", "format"}, proc.Options{Dir: dir}); err != nil {
			rc.Report.Warn("oxfmt failed — run `bun run format` manually.")
		}
	} else {
		rc.Report.Warn("--no-install: run `bun install && bun run format` before the first commit.")
	}

	if cfg.Git {
		task.Update("initial commit")
		if _, err := proc.Run(ctx, "git", []string{"add", "-A"}, proc.Options{Dir: dir}); err != nil {
			return err
		}
		// --no-verify: the initial commit must be verbatim scaffolder output; hooks
		// guard the user's own commits from here on.
		_, err := proc.Run(ctx, "git", []string{
			"commit", "--no-verify", "-m", "chore: scaffold " + cfg.ProjectName + " with " + branding.BinName,
		}, proc.Options{Dir: dir})
		if err != nil {
			rc.Report.Warn("Could not create the initial commit (is your git user.name/user.email configured?). Files are staged — commit manually.")
			return nil
		}
		rc.Git.Committed = true
	}
	return nil
}
