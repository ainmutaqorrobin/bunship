// Package proc runs the child processes that do nearly all of a scaffold's work:
// bunx-driven official scaffolders, the skills CLI, git and bun install.
//
// Every child is started in its own process group (a job-killed tree on Windows) and is
// tied to a context: cancelling the context — Ctrl+C, a failed sibling in a concurrent
// stage, or the timeout — takes the child's whole tree down, including the node process
// `bun x` starts underneath.
package proc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	tailLines      = 40
	defaultTimeout = 10 * time.Minute
)

// Options configures one child process.
type Options struct {
	Dir string
	// Env entries (KEY=VALUE) appended to the parent's environment.
	Env []string
	// Verbose streams the child's output to the terminal instead of buffering it.
	Verbose bool
	// Timeout defaults to 10 minutes.
	Timeout time.Duration
}

// Error is a child that failed to start or exited non-zero. Tail holds its last output
// lines (stdout and stderr interleaved) for the failure manifest.
type Error struct {
	Command string
	Code    int // -1 when the process never ran or was killed
	Tail    []string
	cause   string
}

func (e *Error) Error() string {
	if e.cause != "" {
		return fmt.Sprintf("`%s — %s` exited with code null", e.Command, e.cause)
	}
	if e.Code < 0 {
		return fmt.Sprintf("`%s` exited with code null", e.Command) // killed by a signal
	}
	return fmt.Sprintf("`%s` exited with code %d", e.Command, e.Code)
}

// TailLines implements errs.Tailer.
func (e *Error) TailLines() []string { return e.Tail }

type tail struct {
	mu    sync.Mutex
	lines []string
}

func (t *tail) push(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, line)
	if len(t.lines) > tailLines {
		t.lines = t.lines[len(t.lines)-tailLines:]
	}
}

func (t *tail) snapshot() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.lines...)
}

// Run executes a real executable (bun / bunx / git) without a shell and returns its
// stdout. `bunx` is rewritten to `bun x` so only one binary ever needs resolving; .cmd
// shims (npm/npx) are never spawned because they need a shell on Windows.
func Run(ctx context.Context, name string, args []string, opts Options) (string, error) {
	if name == "bunx" {
		args = append([]string{"x"}, args...)
		name = "bun"
	}
	if name == "bun" {
		name = bunExe()
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = opts.Dir
	cmd.Env = append(os.Environ(), opts.Env...)
	configureTree(cmd)
	// Kill the whole tree, then stop waiting on pipes a stray grandchild may hold open.
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 5 * time.Second

	commandLine := name + " " + strings.Join(args, " ")
	var t tail
	var stdout strings.Builder
	var wg sync.WaitGroup
	if opts.Verbose {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	} else {
		outPipe, err := cmd.StdoutPipe()
		if err != nil {
			return "", err
		}
		errPipe, err := cmd.StderrPipe()
		if err != nil {
			return "", err
		}
		wg.Add(2)
		go func() { defer wg.Done(); collect(outPipe, &t, &stdout) }()
		go func() { defer wg.Done(); collect(errPipe, &t, nil) }()
	}

	if err := cmd.Start(); err != nil {
		return "", &Error{Command: commandLine, Code: -1, Tail: t.snapshot(), cause: err.Error()}
	}
	wg.Wait() // pipes must be drained before Wait closes them
	err := cmd.Wait()
	if err == nil {
		return stdout.String(), nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.push(fmt.Sprintf("[timeout] no completion after %dms", timeout.Milliseconds()))
	}
	code := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	}
	return "", &Error{Command: commandLine, Code: code, Tail: t.snapshot()}
}

func collect(r io.Reader, t *tail, out *strings.Builder) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if out != nil {
			out.WriteString(line)
			out.WriteByte('\n')
		}
		t.push(strings.TrimSuffix(line, "\r"))
	}
}
