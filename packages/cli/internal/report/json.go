package report

import (
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
)

type jsonReporter struct {
	mu     sync.Mutex
	stdout io.Writer
	stderr io.Writer
}

// NewJSON returns the agent-mode reporter: one manifest on stdout, progress on stderr.
func NewJSON() Reporter { return &jsonReporter{stdout: os.Stdout, stderr: os.Stderr} }

func (r *jsonReporter) line(message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintf(r.stderr, "[%s] %s\n", branding.Product, message)
}

func (r *jsonReporter) Intro(title string)  { r.line(title) }
func (r *jsonReporter) Info(message string) { r.line(message) }
func (r *jsonReporter) Warn(message string) { r.line("warn: " + message) }

func (r *jsonReporter) Task(title string) Task {
	r.line(title + "…")
	return &jsonTask{r: r, title: title}
}

func (r *jsonReporter) Outro(m *manifest.Manifest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintln(r.stdout, jsonx.MustStringify(m))
}

type jsonTask struct {
	r     *jsonReporter
	title string
}

func (t *jsonTask) Update(message string) { t.r.line(t.title + " — " + message) }

func (t *jsonTask) Succeed(message string) {
	if message != "" {
		message = " (" + message + ")"
	}
	t.r.line(t.title + " ✓" + message)
}

func (t *jsonTask) Fail(message string) {
	if message != "" {
		message = " (" + message + ")"
	}
	t.r.line(t.title + " ✗" + message)
}
