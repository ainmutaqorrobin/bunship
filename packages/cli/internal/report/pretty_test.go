package report

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/clack"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
)

// lockedBuffer lets the test read output while the spinner goroutine may still write.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func plainReporter(out *lockedBuffer) *pretty {
	return newPretty(out, clack.New(false, true), false, func() int { return 80 })
}

func animatedReporter(out *lockedBuffer, columns int) *pretty {
	r := newPretty(out, clack.New(false, true), true, func() int { return columns })
	r.delay = time.Millisecond
	return r
}

// noSpinner fails the test if the reporter still has an animation goroutine.
func noSpinner(t *testing.T, r *pretty) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil || len(r.active) != 0 {
		t.Errorf("reporter still animating: %d active tasks, goroutine running = %t", len(r.active), r.stop != nil)
	}
}

func TestPrettyPlainOutput(t *testing.T) {
	t.Parallel()
	var out lockedBuffer
	r := plainReporter(&out)
	r.Intro("create-bunship")
	task := r.Task("Preflight")
	task.Update("bun")
	task.Update("bun") // unchanged: not repeated
	r.Warn("careful")
	task.Succeed("")
	task.Fail("") // settling twice is a no-op
	r.Task("Scaffold apps...").Fail("")
	r.Info("Cleaned up /tmp/demo.")

	want := "┌  create-bunship\n" +
		"│\n◒  Preflight...\n" +
		"◒  Preflight — bun...\n" +
		"│\n▲  careful\n" +
		"◇  Preflight\n" +
		"│\n◒  Scaffold apps...\n" +
		"■  Scaffold apps... failed\n" +
		"│\n●  Cleaned up /tmp/demo.\n"
	if got := out.String(); got != want {
		t.Errorf("plain output =\n%s\nwant:\n%s", got, want)
	}
	noSpinner(t, r)
}

func TestPrettySettleMessages(t *testing.T) {
	t.Parallel()
	var out lockedBuffer
	r := plainReporter(&out)
	r.Task("A").Succeed("A done (3 apps)")
	r.Task("B").Fail("B broke")
	got := out.String()
	for _, want := range []string{"◇  A done (3 apps)\n", "■  B broke\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output =\n%s\nwant it to contain %q", got, want)
		}
	}
}

func TestPrettyOutro(t *testing.T) {
	t.Parallel()
	port := 3000
	ok := &manifest.Manifest{
		OK: true, ProjectName: "demo", Root: "/tmp/demo",
		Apps: []manifest.App{
			{Stack: config.Next, Dir: "web", DevPort: &port},
			{Stack: config.Express, Dir: "api"},
		},
		NextSteps: []string{"cd /tmp/demo", "bun run dev"},
	}
	dry := *ok
	dry.DryRun = true
	tests := []struct {
		name string
		m    *manifest.Manifest
		want string
	}{
		{
			name: "success",
			m:    ok,
			want: "│\n" +
				"◇  demo ────────────────────────╮\n" +
				"│                               │\n" +
				"│  → /tmp/demo                  │\n" +
				"│  apps/web  next  (dev :3000)  │\n" +
				"│  apps/api  express            │\n" +
				"│                               │\n" +
				"├───────────────────────────────╯\n" +
				"│\n" +
				"◇  Next steps ───╮\n" +
				"│                │\n" +
				"│  cd /tmp/demo  │\n" +
				"│  bun run dev   │\n" +
				"│                │\n" +
				"├────────────────╯\n" +
				"│\n└  Happy shipping!\n\n",
		},
		{
			name: "dry run",
			m:    &dry,
			want: "│\n└  Dry run — nothing was written.\n\n",
		},
		{
			name: "failure with tail and hint",
			m: &manifest.Manifest{Error: &manifest.Error{
				Step: "scaffold-apps", Message: "create-next-app exited with 1",
				Hint: "Re-run with --verbose.", Tail: []string{"npm ERR! one", "npm ERR! two"},
			}},
			want: "│\n■  create-next-app exited with 1\n" +
				"│\n│  npm ERR! one\n│  npm ERR! two\n" +
				"│\n●  Re-run with --verbose.\n" +
				"│\n└  Scaffold failed.\n\n",
		},
		{
			name: "failure without details",
			m:    &manifest.Manifest{},
			want: "│\n■  Scaffold failed.\n│\n└  Scaffold failed.\n\n",
		},
	}
	for _, tt := range tests {
		var out lockedBuffer
		plainReporter(&out).Outro(tt.m)
		got := out.String()
		if tt.name == "dry run" {
			got = got[strings.LastIndex(got, "│\n└"):]
		}
		if got != tt.want {
			t.Errorf("%s: Outro() =\n%s\nwant:\n%s", tt.name, got, tt.want)
		}
	}
}

func TestPrettyAnimatesAndSettles(t *testing.T) {
	t.Parallel()
	var out lockedBuffer
	r := animatedReporter(&out, 30)
	task := r.Task("Scaffold apps + Agent skills")
	task.Update("create-next-app is downloading its template")
	// Let the spinner draw a few frames.
	deadline := time.Now().Add(5 * time.Second)
	for strings.Count(out.String(), "\r\x1b[2K") < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	task.Succeed("")
	noSpinner(t, r)

	got := out.String()
	if !strings.HasSuffix(got, "\r\x1b[2K◇  Scaffold apps + Agent skills\n") {
		t.Errorf("animated output ends %q, want the spinner line erased and the ◇ line", got[max(len(got)-80, 0):])
	}
	// Spinner frames are cut to the terminal width so one carriage return erases them.
	for _, chunk := range strings.Split(got, "\r\x1b[2K") {
		lines := strings.Split(chunk, "\n")
		line := lines[len(lines)-1] // what was left on the spinner row
		if clack.Width(line) >= 30 {
			t.Errorf("spinner frame %q is %d columns wide, want under 30", line, clack.Width(line))
		}
	}
	// Nothing is drawn after the task settles.
	settled := len(got)
	time.Sleep(10 * time.Millisecond)
	if len(out.String()) != settled {
		t.Errorf("reporter kept writing after the last task settled")
	}
}

// Steps in one stage report from separate goroutines; output must stay whole lines.
func TestPrettyConcurrentUse(t *testing.T) {
	t.Parallel()
	var out lockedBuffer
	r := animatedReporter(&out, 200)
	task := r.Task("stage")
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 50 {
				switch i % 3 {
				case 0:
					r.Info(fmt.Sprintf("info %d-%d", g, i))
				case 1:
					r.Warn(fmt.Sprintf("warn %d-%d", g, i))
				default:
					task.Update(fmt.Sprintf("step %d-%d", g, i))
				}
			}
		})
	}
	wg.Wait()
	task.Succeed("stage done")
	noSpinner(t, r)

	got := out.String()
	for g := range 8 {
		for i := range 50 {
			var want string
			switch i % 3 {
			case 0:
				want = fmt.Sprintf("\n●  info %d-%d\n", g, i)
			case 1:
				want = fmt.Sprintf("\n▲  warn %d-%d\n", g, i)
			default:
				continue
			}
			if !strings.Contains(got, want) {
				t.Errorf("output lacks the whole line %q", strings.TrimSpace(want))
			}
		}
	}
	if !strings.HasSuffix(got, "◇  stage done\n") {
		t.Errorf("output ends %q, want the settled task line", got[max(len(got)-40, 0):])
	}
}

func TestPrettyOutroStopsAStrayTask(t *testing.T) {
	t.Parallel()
	var out lockedBuffer
	r := animatedReporter(&out, 80)
	r.Task("never settled")
	r.Outro(&manifest.Manifest{OK: true, DryRun: true, ProjectName: "x", Root: "/x"})
	noSpinner(t, r)
	if got := out.String(); !strings.HasSuffix(got, "Dry run — nothing was written.\n\n") {
		t.Errorf("output ends %q, want the outro last", got[max(len(got)-60, 0):])
	}
}
