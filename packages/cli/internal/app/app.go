// Package app wires one CLI invocation together: config resolution, the reporter, the
// pipeline, the manifest, and the exit code.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/prompts"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/steps"
)

// Exit codes are part of the API.
const (
	ExitOK          = 0
	ExitFailure     = 1
	ExitUsage       = 2
	ExitInterrupted = 130
)

// Env is what Run needs from the outside world; tests substitute it.
type Env struct {
	Stderr io.Writer
	// Interactive is true when stdin and stdout are both terminals.
	Interactive bool
	Collect     config.Collector
	// NewReporter picks the reporter for an output mode ("json" or "pretty").
	NewReporter func(output string) report.Reporter
}

// Run executes one invocation and returns the process exit code. ctx is cancelled on
// Ctrl+C; that kills every running child and cleans up the target directory.
func Run(ctx context.Context, dirArg *string, flags config.RawFlags, version string, env Env) int {
	interactive := env.Interactive && !flags.JSON && !flags.Yes
	cfg, err := config.Resolve(dirArg, flags, interactive, env.Collect)
	if err != nil {
		// Quitting the prompts is not a failure: they already said nothing was written.
		if errors.Is(err, prompts.ErrCancelled) {
			return ExitOK
		}
		var usage *errs.UsageError
		if errors.As(err, &usage) {
			fmt.Fprintf(env.Stderr, "error: %s\n", usage.Message)
			return ExitUsage
		}
		fmt.Fprintf(env.Stderr, "error: %s\n", err)
		return ExitFailure
	}

	r := env.NewReporter(cfg.Output)
	if cfg.DryRun {
		r.Outro(dryRunManifest(cfg, version))
		return ExitOK
	}

	rc := steps.NewRunContext(cfg, r, version)
	// Interactive mode already rendered an intro during the prompt flow.
	if !interactive && cfg.Output == "pretty" {
		r.Intro(branding.BinName)
	}

	started := time.Now()
	runErr := steps.Run(ctx, rc)
	parts := rc.Parts()
	parts.Timings = rc.Timings(time.Since(started).Milliseconds())

	if ctx.Err() != nil {
		// Interrupted: the children are already dead (their context was cancelled).
		if !cfg.KeepOnError && rc.CreatedTargetDir {
			_ = fsx.RemoveAll(cfg.TargetDir)
		}
		return ExitInterrupted
	}
	if runErr == nil {
		r.Outro(manifest.Build(cfg, version, parts, true, nil))
		return ExitOK
	}

	cleanupAfterFailure(rc, r)
	var usage *errs.UsageError
	isUsage := errors.As(runErr, &usage)
	se := &errs.ScaffoldError{Message: runErr.Error()}
	if !errors.As(runErr, &se) && isUsage {
		se.Step = "usage"
	}
	step := se.Step
	if step == "" {
		step = "unknown"
	}
	r.Outro(manifest.Build(cfg, version, parts, false, &manifest.Error{
		Step: step, Message: se.Message, Hint: se.Hint, Tail: se.Tail,
	}))
	if isUsage {
		return ExitUsage
	}
	return ExitFailure
}

func cleanupAfterFailure(rc *steps.RunContext, r report.Reporter) {
	cfg := rc.Cfg
	switch {
	case cfg.KeepOnError:
		r.Warn("--keep-on-error: leaving " + cfg.TargetDir + " in place for inspection.")
	case !rc.CreatedTargetDir:
		r.Warn(cfg.TargetDir + " existed before this run — leaving its files in place.")
	default:
		if err := fsx.RemoveAll(cfg.TargetDir); err != nil {
			r.Warn("Could not fully clean up " + cfg.TargetDir + ".")
			return
		}
		r.Info("Cleaned up " + cfg.TargetDir + ".")
	}
}

// dryRunManifest is a pure preview of what WOULD be generated, touching no disk.
func dryRunManifest(cfg config.Config, version string) *manifest.Manifest {
	adapters := stacks.Selected(cfg.Stacks)
	apps := make([]manifest.App, 0, len(adapters))
	linker := "isolated"
	for _, a := range adapters {
		app := manifest.App{
			Stack: a.ID, Kind: a.Kind, Dir: a.DirName,
			PkgName: "@" + cfg.ProjectName + "/" + a.DirName,
		}
		if a.DevPort != 0 {
			port := a.DevPort
			app.DevPort = &port
		}
		if cfg.Docker && a.Docker != nil {
			df := "apps/" + a.DirName + "/Dockerfile"
			app.Dockerfile = &df
		}
		apps = append(apps, app)
		if a.Tooling.HoistedLinker {
			linker = "hoisted"
		}
	}
	return manifest.Build(cfg, version, manifest.Parts{Apps: apps, BunLinker: linker}, true, nil)
}
