// Package report is how the pipeline talks to the person or agent running it. In --json
// mode stdout carries exactly one JSON document (the manifest, via Outro); every progress
// line goes to stderr.
package report

import "github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"

// Task is one in-progress unit of work (a spinner in pretty mode).
type Task interface {
	Update(message string)
	Succeed(message string)
	Fail(message string)
}

// Reporter renders progress and the final summary. Implementations must be safe for
// concurrent use: steps in one stage report from separate goroutines.
type Reporter interface {
	Intro(title string)
	Task(title string) Task
	Info(message string)
	Warn(message string)
	// Outro is the terminal summary. In --json mode it is the ONLY write to stdout.
	Outro(m *manifest.Manifest)
}
