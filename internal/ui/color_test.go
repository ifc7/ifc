package ui

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// fakeTTY is a writer the tests mark as a terminal.
type fakeTTY struct{ bytes.Buffer }

func setup(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range []string{"NO_COLOR", "FORCE_COLOR", "CLICOLOR_FORCE"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-256color")
	for k, v := range env {
		t.Setenv(k, v)
	}
	orig := IsTerminal
	IsTerminal = func(w io.Writer) bool { _, ok := w.(*fakeTTY); return ok }
	t.Cleanup(func() { IsTerminal = orig; NoColor = false })
}

func hasANSI(s string) bool { return strings.Contains(s, "\x1b[") }

func TestColorFor_PerWriter(t *testing.T) {
	setup(t, nil)
	if !ColorFor(&fakeTTY{}) {
		t.Error("terminal writer: want color")
	}
	if ColorFor(&bytes.Buffer{}) {
		t.Error("buffer: want no color")
	}
}

func TestColorFor_Precedence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		noColor bool
		tty     bool
		want    bool
	}{
		{"tty", nil, false, true, true},
		{"pipe", nil, false, false, false},
		{"--no-color beats FORCE_COLOR", map[string]string{"FORCE_COLOR": "1"}, true, true, false},
		{"NO_COLOR", map[string]string{"NO_COLOR": "1"}, false, true, false},
		{"NO_COLOR beats FORCE_COLOR", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, false, false, false},
		{"FORCE_COLOR", map[string]string{"FORCE_COLOR": "1"}, false, false, true},
		{"FORCE_COLOR=true", map[string]string{"FORCE_COLOR": "true"}, false, false, true},
		{"FORCE_COLOR=0", map[string]string{"FORCE_COLOR": "0"}, false, false, false},
		{"FORCE_COLOR=false", map[string]string{"FORCE_COLOR": "false"}, false, false, false},
		{"CLICOLOR_FORCE", map[string]string{"CLICOLOR_FORCE": "1"}, false, false, true},
		{"CLICOLOR_FORCE=0", map[string]string{"CLICOLOR_FORCE": "0"}, false, false, false},
		{"TERM=dumb on tty", map[string]string{"TERM": "dumb"}, false, true, false},
		{"FORCE_COLOR beats TERM=dumb", map[string]string{"TERM": "dumb", "FORCE_COLOR": "1"}, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t, tc.env)
			NoColor = tc.noColor
			var w io.Writer = &bytes.Buffer{}
			if tc.tty {
				w = &fakeTTY{}
			}
			if got := ColorFor(w); got != tc.want {
				t.Fatalf("ColorFor = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestApplyTo_RendersWhenForced(t *testing.T) {
	// lipgloss alone would print plain text here: the test's stdout is not a terminal.
	setup(t, map[string]string{"FORCE_COLOR": "1", "TERM": ""})
	if got := ApplyTo(&bytes.Buffer{}, Error, "x"); !hasANSI(got) {
		t.Fatalf("forced color not rendered: %q", got)
	}
	NoColor = true
	if got := ApplyTo(&bytes.Buffer{}, Error, "x"); got != "x" {
		t.Fatalf("NoColor still styled: %q", got)
	}
}

func TestFprintln_FollowsWriter(t *testing.T) {
	setup(t, nil)
	tty, buf := &fakeTTY{}, &bytes.Buffer{}
	Fsuccessln(tty, "pushed %s", "a")
	Fsuccessln(buf, "pushed %s", "a")
	if !hasANSI(tty.String()) {
		t.Errorf("terminal: want color, got %q", tty.String())
	}
	if hasANSI(buf.String()) {
		t.Errorf("buffer: want plain, got %q", buf.String())
	}
}

func TestMarks_ASCII(t *testing.T) {
	setup(t, nil)
	for _, tc := range []struct {
		name  string
		print func(io.Writer, string, ...any)
		tty   string
		ascii string
	}{
		{"success", Fsuccessln, "✓", "[ok]"},
		{"warn", Fwarnln, "!", "[warn]"},
		{"info", Finfoln, "·", "[info]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tty, buf := &fakeTTY{}, &bytes.Buffer{}
			tc.print(tty, "m")
			tc.print(buf, "m")
			if !strings.HasPrefix(stripANSI(tty.String()), tc.tty+" m") {
				t.Errorf("terminal: got %q", tty.String())
			}
			if buf.String() != tc.ascii+" m\n" {
				t.Errorf("pipe: got %q, want %q", buf.String(), tc.ascii+" m\n")
			}
		})
	}
	if OKMark(&bytes.Buffer{}) != "[ok]" || FailMark(&bytes.Buffer{}) != "[fail]" {
		t.Error("gate marks not ASCII on a pipe")
	}
	if OKMark(&fakeTTY{}) != "✓" || FailMark(&fakeTTY{}) != "✗" {
		t.Error("gate marks not unicode on a terminal")
	}
	t.Setenv("TERM", "dumb")
	if OKMark(&fakeTTY{}) != "[ok]" {
		t.Error("TERM=dumb terminal: want ASCII")
	}
}

func TestDivider_ASCII(t *testing.T) {
	setup(t, nil)
	orig := os.Stdout
	t.Cleanup(func() { os.Stdout = orig })
	f, err := os.Create(t.TempDir() + "/out")
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = f
	if got := Divider(); strings.Contains(got, "─") || !strings.Contains(got, "----") {
		t.Fatalf("piped divider: %q", got)
	}
	IsTerminal = func(io.Writer) bool { return true }
	if got := stripANSI(Divider()); !strings.Contains(got, "─") {
		t.Fatalf("terminal divider: %q", got)
	}
}

func TestSpinner_StaticWhenNotTerminal(t *testing.T) {
	setup(t, map[string]string{"FORCE_COLOR": "1"})
	orig := os.Stderr
	t.Cleanup(func() { os.Stderr = orig })
	f, err := os.Create(t.TempDir() + "/err")
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = f
	StartSpinner("waiting")()
	b, _ := os.ReadFile(f.Name())
	if string(b) != "waiting\n" {
		t.Fatalf("piped spinner wrote %q", b)
	}
}
