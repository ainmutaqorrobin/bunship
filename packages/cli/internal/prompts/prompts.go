// Package prompts runs the interactive question flow: it asks only what the flags did
// not answer, lets Esc step back exactly one question, and lets Ctrl+C quit with
// nothing written.
//
// The flow (which question comes next, what a step back lands on, what seeds each
// prompt) is the terminal-free state machine in flow.go. The bubbletea layer in tty.go
// only draws one question at a time and reports which key settled it.
package prompts

import (
	"errors"
	"os"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
)

// ErrCancelled is returned by Collect when the user quits: Ctrl+C on any question, Esc
// on the first one, or "No" at the summary. The cancellation line is already printed;
// callers should exit 0 without writing anything.
var ErrCancelled = errors.New("cancelled by user")

// errBack is what a renderer returns when the user pressed Esc: re-ask the previous
// question.
var errBack = errors.New("back to the previous question")

const (
	escHint      = "Esc goes back a question · Ctrl+C quits"
	cancelledMsg = "Cancelled — nothing was written."
)

// ui is what the flow needs from a terminal. ask returns errBack on Esc and
// ErrCancelled on Ctrl+C.
type ui interface {
	intro(title string)
	message(text string)
	note(body, title string)
	ask(p prompt) (answer, error)
	cancel(message string)
}

// Collect asks, on the terminal, for everything pre leaves open. It returns
// ErrCancelled when the user quits.
func Collect(pre config.Pre) (config.Answers, error) {
	return collect(pre, newTTY(os.Stdin, os.Stdout))
}

func collect(pre config.Pre, u ui) (config.Answers, error) {
	u.intro(branding.BinName)
	u.message(escHint)

	f := newFlow(pre)
	for {
		p, ok := f.next()
		if !ok {
			return f.answers(), nil
		}
		if p.NoteBody != "" {
			u.note(p.NoteBody, p.NoteTitle)
		}
		ans, err := u.ask(p)
		switch {
		case errors.Is(err, errBack):
			// Esc on the very first question has nowhere to go: treat it as quitting.
			if !f.back() {
				return cancel(u)
			}
		case errors.Is(err, ErrCancelled):
			return cancel(u)
		case err != nil:
			return config.Answers{}, err
		default:
			if err := f.submit(ans); err != nil {
				return cancel(u)
			}
		}
	}
}

func cancel(u ui) (config.Answers, error) {
	u.cancel(cancelledMsg)
	return config.Answers{}, ErrCancelled
}
