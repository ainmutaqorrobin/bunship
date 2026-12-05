package report

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/clack"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
)

// NewPretty returns the human reporter: @clack/prompts-style output on stdout, as the
// TypeScript CLI printed it. Spinners animate only when stdout is a terminal; otherwise
// every state change is one plain line, so CI logs stay readable.
func NewPretty() Reporter {
	return newPretty(os.Stdout, clack.ForFile(os.Stdout), clack.IsTerminal(os.Stdout),
		func() int { return clack.Columns(os.Stdout) })
}

// pretty is safe for concurrent use. mu serializes every write, so a log line from one
// goroutine never lands in the middle of the spinner line another is redrawing.
type pretty struct {
	mu      sync.Mutex
	out     io.Writer
	paint   clack.Painter
	animate bool
	columns func() int
	frames  []string
	delay   time.Duration

	// active are the unsettled tasks, oldest first; the spinner shows the newest.
	active []*prettyTask
	// drawn says the spinner line is on screen with the cursor at its end.
	drawn bool
	frame int
	dots  float64
	// stop and done belong to the running animation goroutine (nil when none runs):
	// closing stop ends it, and it closes done on its way out.
	stop chan struct{}
	done chan struct{}
}

func newPretty(out io.Writer, paint clack.Painter, animate bool, columns func() int) *pretty {
	frames, ms := paint.SpinnerFrames()
	return &pretty{
		out: out, paint: paint, animate: animate, columns: columns,
		frames: frames, delay: time.Duration(ms) * time.Millisecond,
	}
}

// write must be called with mu held. A failed write to the terminal has nowhere better
// to be reported, and must not fail the scaffold.
func (r *pretty) write(s string) { _, _ = io.WriteString(r.out, s) }

func (r *pretty) Intro(title string)  { r.log(r.paint.Intro(title)) }
func (r *pretty) Info(message string) { r.log(r.paint.LogInfo(message)) }
func (r *pretty) Warn(message string) { r.log(r.paint.LogWarn(message)) }

// log prints a block above the spinner, which is redrawn below it.
func (r *pretty) log(block string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearSpinner()
	r.write(block)
	r.drawSpinner()
}

func (r *pretty) Task(title string) Task {
	t := &prettyTask{r: r, title: title, message: trimDots(title)}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearSpinner()
	r.write(r.paint.Gray(r.paint.S(clack.Bar)) + "\n")
	r.active = append(r.active, t)
	if !r.animate {
		r.printPlain(t)
		return t
	}
	r.drawSpinner()
	if r.stop == nil {
		r.stop, r.done = make(chan struct{}), make(chan struct{})
		go r.spin(r.stop, r.done)
	}
	return t
}

// spin advances the spinner until stop is closed.
func (r *pretty) spin(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	tick := time.NewTicker(r.delay)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			r.mu.Lock()
			r.frame = (r.frame + 1) % len(r.frames)
			// clack's loading dots: one more every eighth frame, up to three, then reset.
			r.dots += 0.125
			if r.dots > 4 {
				r.dots = 0
			}
			r.clearSpinner()
			r.drawSpinner()
			r.mu.Unlock()
		}
	}
}

// drawSpinner must be called with mu held. The line is cut to the terminal width so it
// never wraps: a wrapped line could not be erased with one carriage return.
func (r *pretty) drawSpinner() {
	if !r.animate || len(r.active) == 0 {
		return
	}
	t := r.active[len(r.active)-1]
	dots := strings.Repeat(".", min(int(r.dots), 3))
	line := r.paint.Magenta(r.frames[r.frame]) + "  " + t.message + dots
	r.write(clack.Truncate(line, r.columns()-1))
	r.drawn = true
}

// clearSpinner must be called with mu held.
func (r *pretty) clearSpinner() {
	if r.drawn {
		r.write("\r\x1b[2K")
		r.drawn = false
	}
}

// printPlain is the non-animated spinner: one line per distinct message, like clack's
// CI mode. Must be called with mu held.
func (r *pretty) printPlain(t *prettyTask) {
	if t.message == t.printed {
		return
	}
	t.printed = t.message
	r.write(r.paint.Magenta(r.frames[0]) + "  " + t.message + "...\n")
}

// stopAnimation detaches the animation goroutine when nothing is left to animate. The
// caller must hold mu, release it, then call the returned func to wait for the exit
// (the goroutine may itself be waiting for mu).
func (r *pretty) stopAnimation() (wait func()) {
	if len(r.active) > 0 || r.stop == nil {
		return func() {}
	}
	stop, done := r.stop, r.done
	r.stop, r.done = nil, nil
	return func() {
		close(stop)
		<-done
	}
}

func (r *pretty) Outro(m *manifest.Manifest) {
	r.mu.Lock()
	r.clearSpinner()
	// Outro is the end of the run: a task still open by now would only redraw a
	// spinner under the summary.
	r.active = nil
	wait := r.stopAnimation()
	r.write(r.outro(m))
	r.mu.Unlock()
	wait()
}

// outro mirrors reporter/clack.ts: the project and next-steps notes on success; the
// error, the failing command's last lines and the hint on failure.
func (r *pretty) outro(m *manifest.Manifest) string {
	p := r.paint
	var b strings.Builder
	if !m.OK {
		msg := "Scaffold failed."
		if m.Error != nil {
			msg = m.Error.Message
		}
		b.WriteString(p.LogError(msg))
		if m.Error != nil && len(m.Error.Tail) > 0 {
			b.WriteString(p.Message(strings.Join(m.Error.Tail, "\n")))
		}
		if m.Error != nil && m.Error.Hint != "" {
			b.WriteString(p.LogInfo(m.Error.Hint))
		}
		b.WriteString(p.Outro("Scaffold failed."))
		return b.String()
	}
	apps := []string{"→ " + m.Root}
	for _, a := range m.Apps {
		line := "apps/" + a.Dir + "  " + string(a.Stack)
		if a.DevPort != nil {
			line += fmt.Sprintf("  (dev :%d)", *a.DevPort)
		}
		apps = append(apps, line)
	}
	cols := r.columns()
	b.WriteString(p.Note(strings.Join(apps, "\n"), m.ProjectName, cols))
	b.WriteString(p.Note(strings.Join(m.NextSteps, "\n"), "Next steps", cols))
	if m.DryRun {
		b.WriteString(p.Outro("Dry run — nothing was written."))
	} else {
		b.WriteString(p.Outro("Happy shipping!"))
	}
	return b.String()
}

type prettyTask struct {
	r     *pretty
	title string
	// message is what the spinner shows; printed is the last one written in plain mode.
	message, printed string
	settled          bool
}

func (t *prettyTask) Update(message string) {
	r := t.r
	r.mu.Lock()
	defer r.mu.Unlock()
	if t.settled {
		return
	}
	t.message = trimDots(t.title + " — " + message)
	if !r.animate {
		r.printPlain(t)
		return
	}
	r.clearSpinner()
	r.drawSpinner()
}

func (t *prettyTask) Succeed(message string) {
	if message == "" {
		message = t.title
	}
	t.settle(t.r.paint.Green(t.r.paint.S(clack.StepSubmit)), message)
}

func (t *prettyTask) Fail(message string) {
	if message == "" {
		message = t.title + " failed"
	}
	t.settle(t.r.paint.Red(t.r.paint.S(clack.StepCancel)), message)
}

// settle replaces the spinner with the task's final line. Settling twice is a no-op.
func (t *prettyTask) settle(symbol, message string) {
	r := t.r
	r.mu.Lock()
	if t.settled {
		r.mu.Unlock()
		return
	}
	t.settled = true
	r.clearSpinner()
	r.write(symbol + "  " + message + "\n")
	r.active = slices.DeleteFunc(r.active, func(x *prettyTask) bool { return x == t })
	r.drawSpinner()
	wait := r.stopAnimation()
	r.mu.Unlock()
	wait()
}

// trimDots drops trailing dots, as clack's spinner does before adding its own.
func trimDots(s string) string { return strings.TrimRight(s, ".") }
