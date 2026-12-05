package steps_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/steps"
)

// waitLimit bounds every wait on another step, so a regression fails instead of hanging.
const waitLimit = 5 * time.Second

func testConfig(verbose bool) config.Config {
	return config.Config{
		ProjectName: "demo",
		TargetDir:   "/tmp/demo",
		Stacks:      config.Stacks{API: config.Express},
		Output:      "json",
		Verbose:     verbose,
	}
}

// recorder is a Reporter that remembers how tasks were opened and settled.
type recorder struct {
	mu     sync.Mutex
	events []string
}

func (r *recorder) add(e string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *recorder) Events() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

func (r *recorder) Intro(string)             {}
func (r *recorder) Info(string)              {}
func (r *recorder) Warn(string)              {}
func (r *recorder) Outro(*manifest.Manifest) {}
func (r *recorder) Task(title string) report.Task {
	r.add("task:" + title)
	return recordedTask{r, title}
}

type recordedTask struct {
	r     *recorder
	title string
}

func (recordedTask) Update(string)    {}
func (t recordedTask) Succeed(string) { t.r.add("ok:" + t.title) }
func (t recordedTask) Fail(string)    { t.r.add("fail:" + t.title) }

// eventLog is an ordered record of what steps did, written from several goroutines.
type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

func (l *eventLog) index(t *testing.T, e string) int {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	i := slices.Index(l.events, e)
	if i < 0 {
		t.Fatalf("event %q never happened; log = %v", e, l.events)
	}
	return i
}

func step(id string, log *eventLog, body func(ctx context.Context) error) steps.Step {
	return steps.Step{
		ID:      id,
		Title:   "title:" + id,
		Enabled: func(config.Config) bool { return true },
		Run: func(ctx context.Context, _ *steps.RunContext, _ report.Task) error {
			log.add("start:" + id)
			if err := body(ctx); err != nil {
				return err
			}
			log.add("end:" + id)
			return nil
		},
	}
}

func noop(context.Context) error { return nil }

func timingIDs(rc *steps.RunContext) []string {
	var ids []string
	for _, s := range rc.Timings(0).Steps {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestRunStagesOverlapsStepsAndOrdersStages(t *testing.T) {
	t.Parallel()
	log := &eventLog{}
	rep := &recorder{}
	rc := steps.NewRunContext(testConfig(false), rep, "0.0.0")
	bStarted := make(chan struct{})
	// a can only finish once b has started, so this passes only if they overlap.
	a := step("a", log, func(context.Context) error {
		select {
		case <-bStarted:
			return nil
		case <-time.After(waitLimit):
			return errors.New("b never started while a was running")
		}
	})
	b := step("b", log, func(context.Context) error { close(bStarted); return nil })
	c := step("c", log, noop)

	if err := steps.RunStages(context.Background(), rc, [][]steps.Step{{a, b}, {c}}); err != nil {
		t.Fatalf("RunStages() error = %v", err)
	}
	startC := log.index(t, "start:c")
	if endA, endB := log.index(t, "end:a"), log.index(t, "end:b"); startC < endA || startC < endB {
		t.Errorf("RunStages() started c before stage 1 finished; log = %v", log.events)
	}
	// One spinner for the concurrent stage, settled once.
	want := []string{"task:title:a + title:b", "ok:title:a + title:b", "task:title:c", "ok:title:c"}
	if got := rep.Events(); !slices.Equal(got, want) {
		t.Errorf("RunStages() reporter events = %v, want %v", got, want)
	}
	if got, want := timingIDs(rc), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("RunStages() timed steps %v, want %v", got, want)
	}
}

func TestRunStagesVerboseRunsSequentially(t *testing.T) {
	t.Parallel()
	// --verbose streams child output; interleaving two steps' logs would make it useless.
	log := &eventLog{}
	rep := &recorder{}
	rc := steps.NewRunContext(testConfig(true), rep, "0.0.0")
	slow := step("a", log, func(context.Context) error { time.Sleep(20 * time.Millisecond); return nil })
	fast := step("b", log, func(context.Context) error { time.Sleep(time.Millisecond); return nil })

	if err := steps.RunStages(context.Background(), rc, [][]steps.Step{{slow, fast}}); err != nil {
		t.Fatalf("RunStages(verbose) error = %v", err)
	}
	if want := []string{"start:a", "end:a", "start:b", "end:b"}; !slices.Equal(log.events, want) {
		t.Errorf("RunStages(verbose) log = %v, want %v", log.events, want)
	}
	want := []string{"task:title:a", "ok:title:a", "task:title:b", "ok:title:b"}
	if got := rep.Events(); !slices.Equal(got, want) {
		t.Errorf("RunStages(verbose) reporter events = %v, want %v (one task per step)", got, want)
	}
}

func TestRunStagesReportsTheFirstFailure(t *testing.T) {
	t.Parallel()
	log := &eventLog{}
	rep := &recorder{}
	rc := steps.NewRunContext(testConfig(false), rep, "0.0.0")
	fastFail := step("fast-fail", log, func(context.Context) error { return errors.New("boom") })
	// The sibling only fails because the first failure cancelled it: its error is
	// secondary and must not be the one reported.
	slowFail := step("slow-fail", log, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return errors.New("secondary")
		case <-time.After(waitLimit):
			return errors.New("context never cancelled after the first failure")
		}
	})
	neverRan := false
	never := step("never", log, func(context.Context) error { neverRan = true; return nil })

	err := steps.RunStages(context.Background(), rc, [][]steps.Step{{fastFail, slowFail}, {never}})
	var se *errs.ScaffoldError
	if !errors.As(err, &se) {
		t.Fatalf("RunStages() error = %v, want a *errs.ScaffoldError", err)
	}
	if se.Message != "boom" || se.Step != "fast-fail" {
		t.Errorf("RunStages() error = {Message: %q, Step: %q}, want {boom, fast-fail}", se.Message, se.Step)
	}
	if neverRan || slices.Contains(timingIDs(rc), "never") {
		t.Errorf("RunStages() ran a stage after a failed one")
	}
	if got := rep.Events(); !slices.Contains(got, "fail:title:fast-fail + title:slow-fail") {
		t.Errorf("RunStages() reporter events = %v, want the stage task failed", got)
	}
}

func TestRunStagesSkipsDisabledSteps(t *testing.T) {
	t.Parallel()
	log := &eventLog{}
	rep := &recorder{}
	rc := steps.NewRunContext(testConfig(false), rep, "0.0.0")
	off := step("off", log, noop)
	off.Enabled = func(config.Config) bool { return false }
	on := step("on", log, noop)

	if err := steps.RunStages(context.Background(), rc, [][]steps.Step{{off}, {off, on}}); err != nil {
		t.Fatalf("RunStages() error = %v", err)
	}
	// An all-disabled stage opens no task; a stage left with one step runs it alone.
	if want := []string{"task:title:on", "ok:title:on"}; !slices.Equal(rep.Events(), want) {
		t.Errorf("RunStages() reporter events = %v, want %v", rep.Events(), want)
	}
	if got, want := timingIDs(rc), []string{"on"}; !slices.Equal(got, want) {
		t.Errorf("RunStages() timed steps %v, want %v", got, want)
	}
}

func TestRunStagesKeepsUsageErrorsAsIs(t *testing.T) {
	t.Parallel()
	rc := steps.NewRunContext(testConfig(false), &recorder{}, "0.0.0")
	bad := step("preflight", &eventLog{}, func(context.Context) error { return errs.Usage("target exists") })
	err := steps.RunStages(context.Background(), rc, [][]steps.Step{{bad}})
	var usage *errs.UsageError
	if !errors.As(err, &usage) {
		t.Errorf("RunStages() error = %#v, want the step's *errs.UsageError (exit code 2)", err)
	}
}
