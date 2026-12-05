package steps

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
)

// Step is one unit of the pipeline.
type Step struct {
	ID      string
	Title   string
	Enabled func(cfg config.Config) bool
	Run     func(ctx context.Context, rc *RunContext, task report.Task) error
}

func always(config.Config) bool { return true }

// Stages run in order; the steps inside one stage run concurrently. Almost all of a run's
// wall-clock is spent in child processes (npm downloads, upstream scaffolders, git
// clones, bun install), so overlapping independent ones is where the speed is — not in
// this process's own code.
func Stages() [][]Step {
	return [][]Step{
		{Preflight},
		{ScaffoldRoot},
		// agent-skills only needs the target dir and writes outside apps/ (.agents/,
		// .claude/, skills-lock.json), so its git clones overlap the scaffolders' npm
		// downloads. It must still finish before tooling: AGENTS.md and the lint/format/knip
		// ignores describe what actually landed, not what was planned.
		{ScaffoldApps, AgentSkills},
		{PostProcess},
		{Tooling},
		{AgentHooks},
		{Docker},
		{CICD},
		{Finalize},
	}
}

// Run executes the standard pipeline.
func Run(ctx context.Context, rc *RunContext) error {
	return RunStages(ctx, rc, Stages())
}

// RunStages executes stages in order. Exported so tests can drive it with fake steps.
func RunStages(ctx context.Context, rc *RunContext, stages [][]Step) error {
	for _, stage := range stages {
		var steps []Step
		for _, s := range stage {
			if s.Enabled(rc.Cfg) {
				steps = append(steps, s)
			}
		}
		if len(steps) == 0 {
			continue
		}
		// --verbose streams every child's output to the terminal; interleaving two
		// scaffolders' logs would make that output useless, so it stays sequential.
		if len(steps) == 1 || rc.Cfg.Verbose {
			for _, s := range steps {
				task := rc.Report.Task(s.Title)
				if err := runStep(ctx, rc, s, task); err != nil {
					task.Fail("")
					return err
				}
				task.Succeed("")
			}
			continue
		}
		titles := make([]string, len(steps))
		for i, s := range steps {
			titles[i] = s.Title
		}
		task := rc.Report.Task(strings.Join(titles, " + "))
		if err := runConcurrent(ctx, rc, steps, task); err != nil {
			task.Fail("")
			return err
		}
		task.Succeed("")
	}
	return nil
}

func runStep(ctx context.Context, rc *RunContext, s Step, task report.Task) error {
	started := time.Now()
	err := s.Run(ctx, rc, task)
	rc.recordStep(s.ID, time.Since(started).Milliseconds())
	if err == nil {
		return nil
	}
	var usage *errs.UsageError
	if errors.As(err, &usage) {
		return err
	}
	return errs.ToScaffold(err, s.ID, "")
}

// sharedTask lets every step of a concurrent stage feed one spinner (a terminal cannot
// animate two); only the stage settles it.
type sharedTask struct{ task report.Task }

func (t sharedTask) Update(message string) { t.task.Update(message) }
func (sharedTask) Succeed(string)          {}
func (sharedTask) Fail(string)             {}

// runConcurrent runs steps together. The first failure cancels the stage's context, which
// kills the siblings' child processes; that first error is the one reported, never the
// secondary failures of the siblings it took down.
func runConcurrent(ctx context.Context, rc *RunContext, steps []Step, task report.Task) error {
	g, gctx := errgroup.WithContext(ctx)
	shared := sharedTask{task}
	var once sync.Once
	var first error
	for _, s := range steps {
		g.Go(func() error {
			err := runStep(gctx, rc, s, shared)
			if err != nil {
				once.Do(func() { first = err })
			}
			return err
		})
	}
	if g.Wait() != nil {
		return first
	}
	return nil
}
