// Package ui provides shared terminal styling aligned with the ifc-web brand.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-isatty"
	"github.com/muesli/termenv"
)

// Brand colors from ifc-web / docs/logo.svg.
const (
	hexPrimary      = "#6C63FF"
	hexPrimaryLight = "#5B52F4"
	hexSuccess      = "#00D27F"
	hexSuccessLight = "#0F766E"
	hexAccent       = "#C6F221"
	hexError        = "#EF4444"
	hexErrorLight   = "#DC2626"
	hexWarning      = "#F59E0B"
	hexWarningLight = "#D97706"
	hexMuted        = "#9CA3AF"
	hexMutedLight   = "#6B7280"
	hexEmphasis     = "#F5F5F7"
)

var (
	colorPrimary = lipgloss.AdaptiveColor{Light: hexPrimaryLight, Dark: hexPrimary}
	colorSuccess = lipgloss.AdaptiveColor{Light: hexSuccessLight, Dark: hexSuccess}
	colorAccent  = lipgloss.AdaptiveColor{Light: hexSuccessLight, Dark: hexAccent}
	colorError   = lipgloss.AdaptiveColor{Light: hexErrorLight, Dark: hexError}
	colorWarning = lipgloss.AdaptiveColor{Light: hexWarningLight, Dark: hexWarning}
	colorMuted   = lipgloss.AdaptiveColor{Light: hexMutedLight, Dark: hexMuted}
)

// Exported styles for reuse across commands and TUI views.
var (
	Primary  = lipgloss.NewStyle().Foreground(colorPrimary)
	Success  = lipgloss.NewStyle().Foreground(colorSuccess)
	Accent   = lipgloss.NewStyle().Foreground(colorAccent)
	Error    = lipgloss.NewStyle().Foreground(colorError)
	Warning  = lipgloss.NewStyle().Foreground(colorWarning)
	Muted    = lipgloss.NewStyle().Foreground(colorMuted)
	Emphasis = lipgloss.NewStyle().Bold(true)
	Title    = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	Label    = lipgloss.NewStyle().Foreground(colorMuted)
)

// NoColor turns color off for every stream; the global --no-color flag sets it.
var NoColor bool

// IsTerminal reports whether w is a terminal. Tests replace it.
var IsTerminal = func(w io.Writer) bool {
	f, ok := w.(interface{ Fd() uintptr })
	return ok && (isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()))
}

// ColorFor reports whether output written to w gets ANSI styling. The first
// rule that applies wins: --no-color, NO_COLOR, FORCE_COLOR or CLICOLOR_FORCE,
// TERM=dumb, and finally whether w is a terminal.
func ColorFor(w io.Writer) bool {
	switch {
	case NoColor, os.Getenv("NO_COLOR") != "":
		return false
	case colorForced():
		return true
	case dumbTerminal():
		return false
	}
	return IsTerminal(w)
}

// ColorEnabled reports whether output on stdout gets ANSI styling.
func ColorEnabled() bool {
	return ColorFor(os.Stdout)
}

// Unicode reports whether w can show glyphs such as ✓ and ─: it must be a
// terminal, and not TERM=dumb. Color settings do not change this.
func Unicode(w io.Writer) bool {
	return !dumbTerminal() && IsTerminal(w)
}

func colorForced() bool {
	if v := os.Getenv("FORCE_COLOR"); v != "" && v != "0" && !strings.EqualFold(v, "false") {
		return true
	}
	v := os.Getenv("CLICOLOR_FORCE")
	return v != "" && v != "0"
}

func dumbTerminal() bool {
	return os.Getenv("TERM") == "dumb"
}

var (
	colorRendererOnce sync.Once
	colorRenderer     *lipgloss.Renderer
)

// styled renders with an explicit color profile. Once ColorFor has said yes,
// lipgloss must not decide again from stdout, or FORCE_COLOR through a pipe
// and a terminal stderr behind a redirected stdout would print plain text.
func styled(style lipgloss.Style, s string) string {
	colorRendererOnce.Do(func() {
		colorRenderer = lipgloss.NewRenderer(os.Stdout)
		profile := termenv.NewOutput(os.Stdout, termenv.WithTTY(true)).ColorProfile()
		if profile == termenv.Ascii {
			profile = termenv.ANSI
		}
		colorRenderer.SetColorProfile(profile)
	})
	return style.Renderer(colorRenderer).Render(s)
}

// renderTo styles s when output written to w gets color.
func renderTo(w io.Writer, style lipgloss.Style, s string) string {
	if !ColorFor(w) {
		return s
	}
	return styled(style, s)
}

// render styles s for stdout.
func render(style lipgloss.Style, s string) string {
	return renderTo(os.Stdout, style, s)
}

// glyph is unicode on a terminal that can show it, ascii otherwise.
func glyph(w io.Writer, unicode, ascii string) string {
	if Unicode(w) {
		return unicode
	}
	return ascii
}

// OKMark is the passed-check marker for w: ✓ or [ok].
func OKMark(w io.Writer) string { return glyph(w, "✓", "[ok]") }

// FailMark is the failed-check marker for w: ✗ or [fail].
func FailMark(w io.Writer) string { return glyph(w, "✗", "[fail]") }

// ApplyTo renders s with style when output written to w gets color.
func ApplyTo(w io.Writer, style lipgloss.Style, s string) string {
	return renderTo(w, style, s)
}

// Apply renders s with style when color output is enabled.
func Apply(style lipgloss.Style, s string) string {
	return render(style, s)
}

// ScreenTitle renders "ifc · <title>" with a divider, for TUI screens.
func ScreenTitle(title string) string {
	return ScreenTitleTo(os.Stdout, title)
}

// ScreenTitleTo is ScreenTitle styled for w.
func ScreenTitleTo(w io.Writer, title string) string {
	head := renderTo(w, Title, "ifc") + renderTo(w, Muted, glyph(w, "  ·  ", "  -  ")) + renderTo(w, Emphasis, title)
	return head + "\n" + dividerTo(w) + "\n"
}

// Divider is a faint horizontal rule.
func Divider() string {
	return dividerTo(os.Stdout)
}

func dividerTo(w io.Writer) string {
	return renderTo(w, Muted, glyph(w, "────────────────────────", "------------------------"))
}

// Section renders a section heading inside a TUI step.
func Section(text string) string {
	return render(Label, text)
}

// KeyHints renders footer keybind help.
func KeyHints(text string) string {
	return render(Muted, text)
}

// Field renders a "Label: value" confirmation row.
func Field(label, value string) string {
	return render(Label, label+":") + " " + value
}

// ListRow renders a selectable checkbox row.
func ListRow(selected, checked bool, label string) string {
	cursor := "  "
	if selected {
		cursor = render(Primary, "> ")
	}
	check := render(Muted, "[ ]")
	if checked {
		check = render(Success, "[x]")
	}
	if selected {
		label = render(Emphasis, label)
	}
	return cursor + check + " " + label
}

// StatusKind styles a status label (clean/modified/new/missing/error) to width 10.
func StatusKind(kind string) string {
	var style lipgloss.Style
	switch kind {
	case "new":
		style = Success
	case "modified":
		style = Primary
	case "missing":
		style = Warning
	case "error":
		style = Error
	case "clean":
		style = Muted
	default:
		style = lipgloss.NewStyle()
	}
	colored := render(style, kind)
	pad := 10 - lipgloss.Width(colored)
	if pad < 0 {
		pad = 0
	}
	return colored + strings.Repeat(" ", pad)
}

// ColorUnifiedDiff colors +/−/header lines of a unified diff.
func ColorUnifiedDiff(diff string) string {
	if diff == "" || !ColorEnabled() {
		return diff
	}
	lines := strings.Split(diff, "\n")
	for i, line := range lines {
		if line == "" && i == len(lines)-1 {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			lines[i] = render(Muted, line)
		case strings.HasPrefix(line, "@@"):
			lines[i] = render(Primary, line)
		case strings.HasPrefix(line, "+"):
			lines[i] = render(Success, line)
		case strings.HasPrefix(line, "-"):
			lines[i] = render(Error, line)
		}
	}
	return strings.Join(lines, "\n")
}

// FormatScore colors a lint quality score.
func FormatScore(score int) string {
	s := fmt.Sprintf("%d", score)
	switch {
	case score >= 80:
		return render(Success, s)
	case score >= 50:
		return render(Warning, s)
	default:
		return render(Error, s)
	}
}

// FormatBreaking colors a compare breaking flag.
func FormatBreaking(breaking bool) string {
	if breaking {
		return render(Warning, "true")
	}
	return render(Success, "false")
}

// ApplyTextInput applies brand prompt/placeholder styles to a text input.
func ApplyTextInput(ti *textinput.Model) {
	ti.Prompt = "> "
	ti.PromptStyle = Primary
	ti.TextStyle = Emphasis
	ti.PlaceholderStyle = Muted
	ti.Cursor.Style = Primary
}
