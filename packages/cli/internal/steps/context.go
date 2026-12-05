// Package steps is the scaffold pipeline: ordered stages of steps over one RunContext.
// Steps own every root-level file; adapters only write inside their app directory.
package steps

import (
	"path/filepath"
	"sync"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

// RunContext accumulates what the steps produce. A step that produces a user-visible
// artifact must record it here, or it will not reach the manifest.
type RunContext struct {
	Cfg     config.Config
	Report  report.Reporter
	Version string
	// CreatedTargetDir says whether this run created TargetDir (drives on-error cleanup).
	CreatedTargetDir bool

	Apps        []manifest.App
	RootScripts *manifest.OrderedStrings
	// BunLinker is "isolated" or "hoisted".
	BunLinker string
	// FormatExtensions oxfmt formats in this repo (set by tooling; agent-hooks mirrors it).
	FormatExtensions []string
	Docker           *manifest.Docker
	CICD             *manifest.CICD
	AgentHooks       *manifest.AgentHooks
	AgentSkills      *manifest.AgentSkills
	Git              manifest.Git

	// mu guards Timings: steps in one stage (and scaffolders within a step) record from
	// separate goroutines. Other fields are each written by a single step.
	mu      sync.Mutex
	timings manifest.Timings
}

// NewRunContext returns an empty context for cfg.
func NewRunContext(cfg config.Config, r report.Reporter, version string) *RunContext {
	return &RunContext{
		Cfg:         cfg,
		Report:      r,
		Version:     version,
		RootScripts: &manifest.OrderedStrings{},
		BunLinker:   "isolated",
		timings:     manifest.Timings{Steps: []manifest.StepTiming{}, Apps: []manifest.AppTiming{}},
	}
}

func (rc *RunContext) recordStep(id string, ms int64) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.timings.Steps = append(rc.timings.Steps, manifest.StepTiming{ID: id, MS: ms})
}

func (rc *RunContext) recordApp(id config.StackID, ms int64) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.timings.Apps = append(rc.timings.Apps, manifest.AppTiming{Stack: id, MS: ms})
}

// Timings returns a copy of the recorded timings with TotalMS set.
func (rc *RunContext) Timings(totalMS int64) *manifest.Timings {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	t := manifest.Timings{
		TotalMS: totalMS,
		Steps:   append([]manifest.StepTiming{}, rc.timings.Steps...),
		Apps:    append([]manifest.AppTiming{}, rc.timings.Apps...),
	}
	return &t
}

// Parts returns the manifest pieces this context has gathered so far.
func (rc *RunContext) Parts() manifest.Parts {
	return manifest.Parts{
		Apps:        rc.Apps,
		Scripts:     rc.RootScripts,
		BunLinker:   rc.BunLinker,
		Docker:      rc.Docker,
		CICD:        rc.CICD,
		AgentHooks:  rc.AgentHooks,
		AgentSkills: rc.AgentSkills,
		Git:         rc.Git,
	}
}

// AppCtx is the adapter-facing view of the run for one adapter.
func (rc *RunContext) AppCtx(a *stacks.Adapter) *stacks.AppCtx {
	return &stacks.AppCtx{
		Cfg:     rc.Cfg,
		Root:    rc.Cfg.TargetDir,
		AppDir:  filepath.Join(rc.Cfg.TargetDir, "apps", a.DirName),
		RelDir:  "apps/" + a.DirName,
		PkgName: "@" + rc.Cfg.ProjectName + "/" + a.DirName,
		Verbose: rc.Cfg.Verbose,
		Report:  rc.Report,
	}
}
