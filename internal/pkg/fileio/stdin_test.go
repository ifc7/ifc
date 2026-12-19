package fileio

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsStdin(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"-", true},
		{"./-", false},
		{"api.yaml", false},
		{"", false},
		{"--", false},
	} {
		if got := IsStdin(tc.in); got != tc.want {
			t.Errorf("IsStdin(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestReadInput_File(t *testing.T) {
	p := filepath.Join(t.TempDir(), "api.yaml")
	if err := os.WriteFile(p, []byte("openapi: 3.1.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadInput(p)
	if err != nil {
		t.Fatalf("ReadInput: %v", err)
	}
	if string(got) != "openapi: 3.1.0\n" {
		t.Fatalf("got %q", got)
	}
}

func TestReadInput_FileMissing(t *testing.T) {
	_, err := ReadInput(filepath.Join(t.TempDir(), "nope.yaml"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want a not-exist error", err)
	}
}

// A file actually named "-" is reachable as "./-".
func TestReadInput_LiteralDashFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("-", []byte("from the file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withStdin(t, "from the pipe\n")
	got, err := ReadInput("./-")
	if err != nil {
		t.Fatalf("ReadInput: %v", err)
	}
	if string(got) != "from the file\n" {
		t.Fatalf("got %q, want the file's contents", got)
	}
}

func TestReadInput_Stdin(t *testing.T) {
	withStdin(t, "openapi: 3.1.0\n")
	got, err := ReadInput("-")
	if err != nil {
		t.Fatalf("ReadInput: %v", err)
	}
	if string(got) != "openapi: 3.1.0\n" {
		t.Fatalf("got %q", got)
	}
}

func TestReadInput_StdinEmpty(t *testing.T) {
	for _, in := range []string{"", "   \n\t\n"} {
		withStdin(t, in)
		_, err := ReadInput("-")
		if err == nil || !strings.Contains(err.Error(), "nothing on standard input") {
			t.Fatalf("ReadInput(%q) err = %v, want nothing on standard input", in, err)
		}
	}
}

func TestReadInput_StdinFails(t *testing.T) {
	orig := Stdin
	Stdin = failingReader{}
	t.Cleanup(func() { Stdin = orig })
	_, err := ReadInput("-")
	if err == nil || !strings.Contains(err.Error(), "standard input") {
		t.Fatalf("err = %v, want it to mention standard input", err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func withStdin(t *testing.T, s string) {
	t.Helper()
	orig := Stdin
	Stdin = strings.NewReader(s)
	t.Cleanup(func() { Stdin = orig })
}

var _ io.Reader = Stdin
