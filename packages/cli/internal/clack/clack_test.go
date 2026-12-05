package clack

import (
	"strings"
	"testing"
)

// The wants below are what @clack/prompts 1.7.0 writes for the same calls with color
// off and an 80-column output (captured with node; see the TS reporter and prompts).
func TestPainterMatchesClack(t *testing.T) {
	t.Parallel()
	p := New(false, true)
	tests := []struct {
		call string
		got  string
		want string
	}{
		{"intro", p.Intro("create-bunship"), "┌  create-bunship\n"},
		{"outro", p.Outro("Happy shipping!"), "│\n└  Happy shipping!\n\n"},
		{"cancel", p.Cancel("Cancelled — nothing was written."), "└  Cancelled — nothing was written.\n\n"},
		{
			"log.message",
			p.Message("Esc goes back a question · Ctrl+C quits"),
			"│\n│  Esc goes back a question · Ctrl+C quits\n",
		},
		{"log.info", p.LogInfo("hint here"), "│\n●  hint here\n"},
		{"log.warn", p.LogWarn("careful"), "│\n▲  careful\n"},
		{"log.error multi-line", p.LogError("boom\nsecond\n\nfourth"), "│\n■  boom\n│  second\n│\n│  fourth\n"},
		{"log.message multi-line", p.Message("line one\nline two"), "│\n│  line one\n│  line two\n"},
		{
			"note",
			p.Note("→ /tmp/demo\napps/web  next  (dev :3000)\napps/api  express", "demo", 80),
			"│\n" +
				"◇  demo ────────────────────────╮\n" +
				"│                               │\n" +
				"│  → /tmp/demo                  │\n" +
				"│  apps/web  next  (dev :3000)  │\n" +
				"│  apps/api  express            │\n" +
				"│                               │\n" +
				"├───────────────────────────────╯\n",
		},
		{
			"note with a title wider than its body",
			p.Note("a", "a much longer title", 80),
			"│\n" +
				"◇  a much longer title ─╮\n" +
				"│                       │\n" +
				"│  a                    │\n" +
				"│                       │\n" +
				"├───────────────────────╯\n",
		},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s =\n%s\nwant (clack):\n%s", tt.call, tt.got, tt.want)
		}
	}
}

func TestNoteWrapsToTheColumns(t *testing.T) {
	t.Parallel()
	p := New(false, true)
	got := p.Note(strings.TrimSpace(strings.Repeat("word ", 30)), "wrap", 80)
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	for _, l := range lines {
		if Width(l) > 80 {
			t.Errorf("Note() line %q is %d columns, want at most 80", l, Width(l))
		}
	}
	// Every body row is boxed to the same width.
	for _, l := range lines[2 : len(lines)-1] {
		if Width(l) != Width(lines[2]) || !strings.HasSuffix(l, "│") {
			t.Errorf("Note() row %q is not boxed like %q", l, lines[2])
		}
	}
	if words := strings.Count(got, "word"); words != 30 {
		t.Errorf("Note() kept %d words, want 30", words)
	}
}

func TestPainterColorAndSymbols(t *testing.T) {
	t.Parallel()
	// Colors close with their own reset code (as util.styleText does), so nesting works.
	if got, want := New(true, true).Strike("x"), "\x1b[9m\x1b[2mx\x1b[22m\x1b[29m"; got != want {
		t.Errorf("Strike(x) = %q, want %q", got, want)
	}
	if got, want := New(true, true).Cyan("◆"), "\x1b[36m◆\x1b[39m"; got != want {
		t.Errorf("Cyan(◆) = %q, want %q", got, want)
	}
	if got := New(false, true).Cyan("◆"); got != "◆" {
		t.Errorf("Cyan(◆) without color = %q, want it unstyled", got)
	}
	// Terminals that cannot draw the box glyphs get clack's ASCII fallbacks.
	ascii := New(false, false)
	if got, want := ascii.Intro("x")+ascii.Outro("y"), "T  x\n|\n—  y\n\n"; got != want {
		t.Errorf("ASCII Intro+Outro = %q, want %q", got, want)
	}
	if frames, ms := ascii.SpinnerFrames(); len(frames) != 4 || ms != 120 {
		t.Errorf("ASCII SpinnerFrames() = %v, %d; want 4 frames at 120ms", frames, ms)
	}
}

func TestWrapPrefixed(t *testing.T) {
	t.Parallel()
	got := WrapPrefixed("aaa bbb ccc", 9, "│  ", "◆  ")
	if want := "◆  aaa\n│  bbb\n│  ccc"; got != want {
		t.Errorf("WrapPrefixed() = %q, want %q", got, want)
	}
}
