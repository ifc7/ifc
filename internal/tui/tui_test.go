package tui

import (
	"io"
	"os"
	"slices"
	"testing"

	"github.com/ifc7/ifc/internal/ui"
)

// A prompt must reach the user and stay out of redirected output.
func TestPromptOutput(t *testing.T) {
	orig := ui.IsTerminal
	t.Cleanup(func() { ui.IsTerminal = orig })
	for _, tc := range []struct {
		name      string
		terminals []io.Writer
		want      *os.File
	}{
		{"both are terminals", []io.Writer{os.Stdout, os.Stderr}, os.Stderr},
		{"stdout redirected", []io.Writer{os.Stderr}, os.Stderr},
		{"stderr redirected", []io.Writer{os.Stdout}, os.Stdout},
		{"both redirected", nil, os.Stderr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ui.IsTerminal = func(w io.Writer) bool { return slices.Contains(tc.terminals, w) }
			if got := promptOutput(); got != tc.want {
				t.Errorf("promptOutput() = %s, want %s", got.Name(), tc.want.Name())
			}
		})
	}
}
