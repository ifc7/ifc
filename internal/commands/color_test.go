package commands

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal/ui"
)

// colorEnv clears every variable that decides color, so a test starts from
// "color only on a terminal".
func colorEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"NO_COLOR", "FORCE_COLOR", "CLICOLOR_FORCE"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-256color")
}

// terminalFor makes ui treat only the named capture files ("stdout", "stderr")
// as terminals.
func terminalFor(t *testing.T, names ...string) {
	t.Helper()
	orig := ui.IsTerminal
	ui.IsTerminal = func(w io.Writer) bool {
		f, ok := w.(*os.File)
		return ok && slices.Contains(names, filepath.Base(f.Name()))
	}
	t.Cleanup(func() { ui.IsTerminal = orig })
}

// runIfcMain is runIfc plus the error report Execute prints.
func runIfcMain(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	resetCommands(t, rootCmd)
	outFile, errFile := captureFile(t, "stdout"), captureFile(t, "stderr")
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outFile, errFile
	rootCmd.SetArgs(args)
	err = rootCmd.ExecuteContext(t.Context())
	if err != nil {
		reportError(os.Stderr, nil, err, exitCode(err))
	}
	os.Stdout, os.Stderr = origOut, origErr
	return readCapture(t, outFile), readCapture(t, errFile), err
}

func hasANSI(s string) bool { return strings.Contains(s, "\x1b[") }

// statusProject is a checkout whose `ifc status` prints a title, a divider and
// styled rows.
func statusProject(t *testing.T) {
	t.Helper()
	freshCheckout(t, ciIfcYAML, map[string]string{
		"api/v0.yaml":         restV2,
		"api/billing/v0.yaml": billingV1,
		"api/new.yaml":        restV1,
	})
}

// R1: the error line on stderr is colored only when stderr is a terminal.
func TestColor_ErrorLinePerStream(t *testing.T) {
	for _, tc := range []struct {
		name      string
		terminals []string
		wantColor bool
	}{
		{"stdout terminal, stderr to a file", []string{"stdout"}, false},
		{"stderr terminal", []string{"stderr"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			colorEnv(t)
			terminalFor(t, tc.terminals...)
			t.Chdir(t.TempDir()) // no ifc.yaml: status fails

			_, stderr, err := runIfcMain(t, "status")
			if err == nil {
				t.Fatal("status outside a project succeeded")
			}
			if !strings.Contains(stderr, "Error:") {
				t.Fatalf("no error line on stderr: %q", stderr)
			}
			if got := hasANSI(stderr); got != tc.wantColor {
				t.Fatalf("color on stderr = %v, want %v: %q", got, tc.wantColor, stderr)
			}
		})
	}
}

// R2: NO_COLOR > FORCE_COLOR/CLICOLOR_FORCE > TERM=dumb > terminal.
func TestColor_EnvPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name      string
		env       map[string]string
		terminal  bool
		wantColor bool
	}{
		{"terminal", nil, true, true},
		{"pipe", nil, false, false},
		{"FORCE_COLOR through a pipe", map[string]string{"FORCE_COLOR": "1"}, false, true},
		{"CLICOLOR_FORCE through a pipe", map[string]string{"CLICOLOR_FORCE": "1"}, false, true},
		{"FORCE_COLOR=0 is not a force", map[string]string{"FORCE_COLOR": "0"}, false, false},
		{"NO_COLOR on a terminal", map[string]string{"NO_COLOR": "1"}, true, false},
		{"NO_COLOR beats FORCE_COLOR", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, true, false},
		{"TERM=dumb on a terminal", map[string]string{"TERM": "dumb"}, true, false},
		{"FORCE_COLOR beats TERM=dumb", map[string]string{"TERM": "dumb", "FORCE_COLOR": "1"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			colorEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if tc.terminal {
				terminalFor(t, "stdout")
			} else {
				terminalFor(t)
			}
			statusProject(t)

			stdout, stderr, err := runIfc(t, "status")
			if err != nil {
				t.Fatalf("status: %v\n%s", err, stderr)
			}
			if got := hasANSI(stdout); got != tc.wantColor {
				t.Fatalf("color on stdout = %v, want %v:\n%s", got, tc.wantColor, stdout)
			}
		})
	}
}

// R3: --no-color turns color off even on a terminal.
func TestColor_NoColorFlag(t *testing.T) {
	colorEnv(t)
	terminalFor(t, "stdout")
	statusProject(t)

	stdout, stderr, err := runIfc(t, "status", "--no-color")
	if err != nil {
		t.Fatalf("status --no-color: %v\n%s", err, stderr)
	}
	if hasANSI(stdout) {
		t.Fatalf("--no-color still colored:\n%q", stdout)
	}
	// The flag must not stick to the next run.
	if stdout, _, _ = runIfc(t, "status"); !hasANSI(stdout) {
		t.Fatalf("color stayed off after --no-color:\n%q", stdout)
	}
}

// R4: Unicode glyphs only on a terminal that is not TERM=dumb.
func TestColor_ASCIIWhenPiped(t *testing.T) {
	for _, tc := range []struct {
		name        string
		terminal    bool
		term        string
		wantUnicode bool
	}{
		{"terminal", true, "xterm-256color", true},
		{"pipe", false, "xterm-256color", false},
		{"TERM=dumb terminal", true, "dumb", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			colorEnv(t)
			t.Setenv("TERM", tc.term)
			t.Setenv("FORCE_COLOR", "1") // glyphs do not follow color
			if tc.terminal {
				terminalFor(t, "stdout")
			} else {
				terminalFor(t)
			}
			statusProject(t)

			stdout, stderr, err := runIfc(t, "status")
			if err != nil {
				t.Fatalf("status: %v\n%s", err, stderr)
			}
			gotUnicode := strings.Contains(stdout, "─")
			if gotUnicode != tc.wantUnicode {
				t.Fatalf("unicode divider = %v, want %v:\n%s", gotUnicode, tc.wantUnicode, stdout)
			}
			// Only a terminal gets the title and its divider.
			if tc.terminal && !tc.wantUnicode && !strings.Contains(stdout, "----") {
				t.Fatalf("no ASCII divider:\n%s", stdout)
			}
			if !tc.wantUnicode {
				for _, r := range stdout {
					if r > 0x7f {
						t.Fatalf("non-ASCII %q in output:\n%s", r, stdout)
					}
				}
			}
		})
	}
}
