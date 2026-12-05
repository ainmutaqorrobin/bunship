// Package errs defines the two failure kinds the CLI's exit codes are built on: a
// ScaffoldError (a pipeline step failed, exit 1) and a UsageError (bad flags, exit 2).
package errs

import (
	"errors"
	"fmt"
)

// ScaffoldError is a pipeline failure. Step and StackID name where it happened so the
// failure manifest can point an agent at the right place.
type ScaffoldError struct {
	Message string
	Step    string
	StackID string
	Hint    string
	// Tail is the last lines a failed child process printed, when there was one.
	Tail []string
}

func (e *ScaffoldError) Error() string { return e.Message }

// UsageError is an invalid flag or argument.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Usage builds a UsageError with a formatted message.
func Usage(format string, args ...any) error {
	return &UsageError{Message: fmt.Sprintf(format, args...)}
}

// Tailer is implemented by errors that carry a child process's last output lines.
type Tailer interface{ TailLines() []string }

// ToScaffold converts err into a *ScaffoldError attributed to step (and stackID, when
// non-empty), keeping attribution an inner layer already set.
func ToScaffold(err error, step, stackID string) *ScaffoldError {
	var se *ScaffoldError
	if errors.As(err, &se) {
		if se.Step == "" {
			se.Step = step
		}
		if se.StackID == "" {
			se.StackID = stackID
		}
		return se
	}
	out := &ScaffoldError{Message: err.Error(), Step: step, StackID: stackID}
	var t Tailer
	if errors.As(err, &t) {
		out.Tail = t.TailLines()
	}
	return out
}
