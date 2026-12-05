package steps

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

// ScaffoldRoot only materializes directories. Root files (package.json, configs, hooks)
// are written by the tooling step, after adapter fragments are known.
var ScaffoldRoot = Step{
	ID:      "scaffold-root",
	Title:   "Creating monorepo root",
	Enabled: always,
	Run: func(_ context.Context, rc *RunContext, _ report.Task) error {
		return fsx.EnsureDir(filepath.Join(rc.Cfg.TargetDir, "apps"))
	},
}

// describe names an adapter for progress output. Under SCAFFOLDER_CANARY the pin is
// stripped, and the log must say so — a canary failure attributed to "@nestjs/cli@11"
// sends the reader to the wrong version.
func describe(a *stacks.Adapter) string {
	if a.ScaffolderPin == "" {
		return a.Label
	}
	return a.Label + " (" + stacks.ResolvePin(a.ScaffolderPin) + ")"
}

func scaffoldOne(ctx context.Context, rc *RunContext, a *stacks.Adapter) error {
	started := time.Now()
	actx := rc.AppCtx(a)
	err := a.Scaffold(ctx, actx)
	rc.recordApp(a.ID, time.Since(started).Milliseconds())
	if err != nil {
		return errs.ToScaffold(err, "scaffold-apps", string(a.ID))
	}
	// Some scaffolders exit 0 without producing output (e.g. a swallowed prompt). Fail
	// loudly here instead of with a confusing ENOENT later.
	if !fsx.PathExists(filepath.Join(actx.AppDir, "package.json")) {
		pin := a.ScaffolderPin
		if pin == "" {
			pin = string(a.ID)
		}
		return &errs.ScaffoldError{
			Message: a.Label + " scaffolder exited successfully but produced no app in " + actx.RelDir + ".",
			Step:    "scaffold-apps",
			StackID: string(a.ID),
			Hint:    "The " + pin + " flags may have drifted — rerun with --verbose to see its output.",
		}
	}
	return nil
}

// ScaffoldApps runs every selected adapter's official scaffolder.
var ScaffoldApps = Step{
	ID:      "scaffold-apps",
	Title:   "Running official scaffolders",
	Enabled: always,
	Run: func(ctx context.Context, rc *RunContext, task report.Task) error {
		adapters := stacks.Selected(rc.Cfg.Stacks)
		// --verbose streams each scaffolder's output; one at a time keeps it readable.
		if rc.Cfg.Verbose {
			for _, a := range adapters {
				task.Update(describe(a))
				if err := scaffoldOne(ctx, rc, a); err != nil {
					return err
				}
			}
			return nil
		}

		// Each app lands in its own apps/<dir>, and adapters never write outside it, so
		// the official scaffolders (each mostly an npm download plus a node process) can
		// overlap. The first failure cancels the rest and is the one reported.
		var mu sync.Mutex
		running := append([]*stacks.Adapter(nil), adapters...)
		progress := func(done *stacks.Adapter) {
			mu.Lock()
			defer mu.Unlock()
			names := make([]string, 0, len(running))
			kept := running[:0]
			for _, a := range running {
				if a != done {
					kept = append(kept, a)
					names = append(names, describe(a))
				}
			}
			running = kept
			if len(names) > 0 {
				task.Update(strings.Join(names, ", "))
			}
		}
		progress(nil)
		g, gctx := errgroup.WithContext(ctx)
		var once sync.Once
		var first error
		for _, a := range adapters {
			g.Go(func() error {
				err := scaffoldOne(gctx, rc, a)
				if err != nil {
					once.Do(func() { first = err })
				}
				progress(a)
				return err
			})
		}
		if g.Wait() != nil {
			return first
		}
		return nil
	},
}

// PostProcess normalizes each app for the monorepo.
var PostProcess = Step{
	ID:      "post-process",
	Title:   "Normalizing apps for the monorepo",
	Enabled: always,
	Run: func(ctx context.Context, rc *RunContext, task report.Task) error {
		for _, a := range stacks.Selected(rc.Cfg.Stacks) {
			task.Update(a.Label)
			actx := rc.AppCtx(a)
			if err := postProcessOne(ctx, actx, a); err != nil {
				return errs.ToScaffold(err, "post-process", string(a.ID))
			}
			app := manifest.App{
				Stack:   a.ID,
				Kind:    a.Kind,
				Dir:     a.DirName,
				PkgName: actx.PkgName,
			}
			if a.DevPort != 0 {
				port := a.DevPort
				app.DevPort = &port
			}
			if rc.Cfg.Docker && a.Docker != nil {
				df := actx.RelDir + "/Dockerfile"
				app.Dockerfile = &df
			}
			rc.Apps = append(rc.Apps, app)
		}
		return nil
	},
}

func postProcessOne(ctx context.Context, actx *stacks.AppCtx, a *stacks.Adapter) error {
	if err := stacks.UniversalCleanup(actx); err != nil {
		return err
	}
	if a.PostProcess != nil {
		if err := a.PostProcess(ctx, actx); err != nil {
			return err
		}
	}
	return stacks.EnsureAppPackageJSON(actx, a)
}
