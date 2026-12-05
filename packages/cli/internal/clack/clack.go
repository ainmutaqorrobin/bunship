// Package clack renders the visual language of @clack/prompts (v1.7), which the
// TypeScript CLI used for every human-facing line: the ┌ │ └ guide rail, ◆ ◇ ■ ▲ step
// symbols, log lines and note boxes. The interactive prompts and the pretty reporter
// both draw with it, so a run looks like one continuous clack session.
//
// Everything here returns strings; nothing writes. That keeps the formats unit-testable
// and leaves locking and cursor control to the callers.
package clack

import (
	"os"
	"runtime"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// DefaultColumns is the width assumed when the output is not a terminal (clack's
// getColumns falls back to 80 the same way).
const DefaultColumns = 80

// Painter styles text and picks symbols for one output stream. The zero value paints
// plain ASCII-fallback text with no color.
type Painter struct {
	color   bool
	unicode bool
}

// New returns a Painter with explicit capabilities.
func New(color, unicode bool) Painter { return Painter{color: color, unicode: unicode} }

// ForFile returns a Painter for f: color when f is a terminal (overridden by NO_COLOR
// and FORCE_COLOR, as Node's util.styleText does), unicode symbols when the terminal
// is known to render them.
func ForFile(f *os.File) Painter {
	return New(colorFor(IsTerminal(f)), UnicodeSupported())
}

// IsTerminal reports whether f is a terminal.
func IsTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// Columns returns f's terminal width, or DefaultColumns when it has none.
func Columns(f *os.File) int {
	if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
		return w
	}
	return DefaultColumns
}

func colorFor(tty bool) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if fc, ok := os.LookupEnv("FORCE_COLOR"); ok {
		return fc != "0" && fc != "false"
	}
	return tty
}

// UnicodeSupported ports clack's isUnicodeSupported: everything but the Linux kernel
// console renders the box-drawing symbols, while on Windows only terminals known to
// cope get them (legacy conhost shows tofu, so it gets the ASCII fallbacks).
func UnicodeSupported() bool {
	env := os.Getenv
	if runtime.GOOS != "windows" {
		return env("TERM") != "linux"
	}
	return env("CI") != "" ||
		env("WT_SESSION") != "" ||
		env("TERMINUS_SUBLIME") != "" ||
		env("ConEmuTask") == "{cmd::Cmder}" ||
		env("TERM_PROGRAM") == "Terminus-Sublime" ||
		env("TERM_PROGRAM") == "vscode" ||
		env("TERM") == "xterm-256color" ||
		env("TERM") == "alacritty" ||
		env("TERMINAL_EMULATOR") == "JetBrains-JediTerm"
}

// Symbol names clack's glyphs; each has a unicode form and an ASCII fallback.
type Symbol int

// Symbols, as clack names them (S_*).
const (
	StepActive Symbol = iota
	StepCancel
	StepError
	StepSubmit
	BarStart
	Bar
	BarEnd
	RadioActive
	RadioInactive
	CheckboxActive
	CheckboxSelected
	CheckboxInactive
	BarH
	CornerTopRight
	ConnectLeft
	CornerBottomRight
	Info
	Warn
	Error
)

var symbols = [...][2]string{
	StepActive:        {"◆", "*"},
	StepCancel:        {"■", "x"},
	StepError:         {"▲", "x"},
	StepSubmit:        {"◇", "o"},
	BarStart:          {"┌", "T"},
	Bar:               {"│", "|"},
	BarEnd:            {"└", "—"},
	RadioActive:       {"●", ">"},
	RadioInactive:     {"○", " "},
	CheckboxActive:    {"◻", "[•]"},
	CheckboxSelected:  {"◼", "[+]"},
	CheckboxInactive:  {"◻", "[ ]"},
	BarH:              {"─", "-"},
	CornerTopRight:    {"╮", "+"},
	ConnectLeft:       {"├", "+"},
	CornerBottomRight: {"╯", "+"},
	Info:              {"●", "•"},
	Warn:              {"▲", "!"},
	Error:             {"■", "x"},
}

// S returns the glyph for s.
func (p Painter) S(s Symbol) string {
	if p.unicode {
		return symbols[s][0]
	}
	return symbols[s][1]
}

// SpinnerFrames returns clack's spinner frames and their delay in milliseconds.
func (p Painter) SpinnerFrames() ([]string, int) {
	if p.unicode {
		return []string{"◒", "◐", "◓", "◑"}, 80
	}
	return []string{"•", "o", "O", "0"}, 120
}

// SGR pairs exactly as Node's util.styleText emits them. Each style closes with its own
// reset code rather than a full reset, so nested styles survive.
func (p Painter) sgr(open, close, s string) string {
	if !p.color {
		return s
	}
	return "\x1b[" + open + "m" + s + "\x1b[" + close + "m"
}

// Gray styles s like styleText("gray").
func (p Painter) Gray(s string) string { return p.sgr("90", "39", s) }

// Red styles s like styleText("red").
func (p Painter) Red(s string) string { return p.sgr("31", "39", s) }

// Green styles s like styleText("green").
func (p Painter) Green(s string) string { return p.sgr("32", "39", s) }

// Yellow styles s like styleText("yellow").
func (p Painter) Yellow(s string) string { return p.sgr("33", "39", s) }

// Blue styles s like styleText("blue").
func (p Painter) Blue(s string) string { return p.sgr("34", "39", s) }

// Magenta styles s like styleText("magenta").
func (p Painter) Magenta(s string) string { return p.sgr("35", "39", s) }

// Cyan styles s like styleText("cyan").
func (p Painter) Cyan(s string) string { return p.sgr("36", "39", s) }

// Dim styles s like styleText("dim").
func (p Painter) Dim(s string) string { return p.sgr("2", "22", s) }

// Inverse styles s like styleText("inverse"); clack draws its text cursor with it.
func (p Painter) Inverse(s string) string { return p.sgr("7", "27", s) }

// Hidden styles s like styleText("hidden").
func (p Painter) Hidden(s string) string { return p.sgr("8", "28", s) }

// Strike is clack's strikethrough + dim, used for cancelled answers.
func (p Painter) Strike(s string) string { return p.sgr("9", "29", p.Dim(s)) }

// Intro is clack's intro(): the top of the guide rail.
func (p Painter) Intro(title string) string {
	return p.Gray(p.S(BarStart)) + "  " + title + "\n"
}

// Outro is clack's outro(): the bottom of the guide rail.
func (p Painter) Outro(message string) string {
	return p.Gray(p.S(Bar)) + "\n" + p.Gray(p.S(BarEnd)) + "  " + message + "\n\n"
}

// Cancel is clack's cancel(): the rail closes on a red message.
func (p Painter) Cancel(message string) string {
	return p.Gray(p.S(BarEnd)) + "  " + p.Red(message) + "\n\n"
}

// Log is clack's log.message() with the default spacing of one rail line above.
// Continuation lines hang off the rail.
func (p Painter) Log(symbol, message string) string {
	bar := p.Gray(p.S(Bar))
	lines := []string{bar}
	for i, line := range strings.Split(message, "\n") {
		switch {
		case line == "" && i == 0:
			lines = append(lines, symbol)
		case line == "":
			lines = append(lines, bar)
		case i == 0:
			lines = append(lines, symbol+"  "+line)
		default:
			lines = append(lines, bar+"  "+line)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// Message is log.message(): a plain rail line.
func (p Painter) Message(message string) string { return p.Log(p.Gray(p.S(Bar)), message) }

// LogInfo is log.info().
func (p Painter) LogInfo(message string) string { return p.Log(p.Blue(p.S(Info)), message) }

// LogWarn is log.warn().
func (p Painter) LogWarn(message string) string { return p.Log(p.Yellow(p.S(Warn)), message) }

// LogError is log.error().
func (p Painter) LogError(message string) string { return p.Log(p.Red(p.S(Error)), message) }

// Note is clack's note(): a titled box hanging off the rail, its body wrapped to the
// terminal width minus the box chrome.
func (p Painter) Note(body, title string, columns int) string {
	lines := []string{""}
	lines = append(lines, strings.Split(Wrap(body, columns-6), "\n")...)
	lines = append(lines, "")
	titleWidth := Width(title)
	inner := titleWidth
	for _, l := range lines {
		inner = max(inner, Width(l))
	}
	inner += 2

	bar := p.Gray(p.S(Bar))
	var b strings.Builder
	b.WriteString(bar + "\n")
	b.WriteString(p.Green(p.S(StepSubmit)) + "  " + title + " " +
		p.Gray(strings.Repeat(p.S(BarH), max(inner-titleWidth-1, 1))+p.S(CornerTopRight)) + "\n")
	for _, l := range lines {
		b.WriteString(bar + "  " + l + strings.Repeat(" ", inner-Width(l)) + bar + "\n")
	}
	b.WriteString(p.Gray(p.S(ConnectLeft)+strings.Repeat(p.S(BarH), inner+2)+p.S(CornerBottomRight)) + "\n")
	return b.String()
}

// WrapPrefixed is clack's wrapTextWithPrefix: text hard-wrapped to fit columns after
// the prefix, the first line led by first and every other line by prefix.
func WrapPrefixed(text string, columns int, prefix, first string) string {
	lines := strings.Split(Wrap(text, columns-Width(prefix)), "\n")
	for i, l := range lines {
		if i == 0 {
			lines[i] = first + l
		} else {
			lines[i] = prefix + l
		}
	}
	return strings.Join(lines, "\n")
}

// Wrap word-wraps s to width columns (breaking overlong words), ANSI-aware.
func Wrap(s string, width int) string {
	return ansi.Wrap(s, max(width, 1), "")
}

// Width is the display width of s, ignoring ANSI escapes.
func Width(s string) int { return ansi.StringWidth(s) }

// Truncate shortens s to width display columns, ending in an ellipsis when it cuts.
func Truncate(s string, width int) string { return ansi.Truncate(s, max(width, 1), "…") }
