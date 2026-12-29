package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// Successln prints a success message with a green checkmark.
func Successln(format string, args ...any) {
	Fsuccessln(os.Stdout, format, args...)
}

// Fsuccessln is Successln writing to w.
func Fsuccessln(w io.Writer, format string, args ...any) {
	fprintln(w, Success, OKMark(w), format, args...)
}

// Errorln prints an error message with a red cross (to stdout).
func Errorln(format string, args ...any) {
	fprintln(os.Stdout, Error, FailMark(os.Stdout), format, args...)
}

// Warnln prints a warning message.
func Warnln(format string, args ...any) {
	Fwarnln(os.Stdout, format, args...)
}

// Fwarnln is Warnln writing to w.
func Fwarnln(w io.Writer, format string, args ...any) {
	fprintln(w, Warning, glyph(w, "!", "[warn]"), format, args...)
}

// Infoln prints a muted informational message.
func Infoln(format string, args ...any) {
	Finfoln(os.Stdout, format, args...)
}

// Finfoln is Infoln writing to w.
func Finfoln(w io.Writer, format string, args ...any) {
	fprintln(w, Muted, glyph(w, "·", "[info]"), format, args...)
}

func fprintln(w io.Writer, style lipgloss.Style, icon, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintln(w, renderTo(w, style, icon)+" "+msg)
}

// PrintMessages styles a batch of command result lines by content heuristics.
func PrintMessages(messages []string) {
	FprintMessages(os.Stdout, messages)
}

// FprintMessages is PrintMessages writing to w.
func FprintMessages(w io.Writer, messages []string) {
	for _, message := range messages {
		switch {
		case strings.HasPrefix(message, "Skipped"), strings.HasPrefix(message, "Skipping"), strings.Contains(message, "Cancelled"):
			Fwarnln(w, "%s", message)
		case strings.Contains(message, "up to date"):
			Finfoln(w, "%s", message)
		default:
			Fsuccessln(w, "%s", message)
		}
	}
}

// StartSpinner shows an animated waiting indicator on stderr until stop is called.
// Unless stderr is a terminal that shows unicode and color, it prints the message once.
func StartSpinner(message string) (stop func()) {
	if !Unicode(os.Stderr) || !ColorFor(os.Stderr) {
		fmt.Fprintln(os.Stderr, message)
		return func() {}
	}

	done := make(chan struct{})
	var once sync.Once
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	writeFrame := func(i int) {
		frame := renderTo(os.Stderr, Primary, frames[i%len(frames)])
		fmt.Fprintf(os.Stderr, "\r%s %s", frame, renderTo(os.Stderr, Muted, message))
	}
	writeFrame(0)

	go func() {
		i := 1
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\033[K")
				return
			case <-ticker.C:
				writeFrame(i)
				i++
			}
		}
	}()

	return func() {
		once.Do(func() {
			close(done)
			// Let the goroutine clear the line.
			time.Sleep(100 * time.Millisecond)
		})
	}
}
