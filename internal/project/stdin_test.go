package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/internal/pkg/fileio"
)

const stdinOpenAPI = `openapi: 3.1.0
info: {title: Pets, version: 1.0.0}
paths:
  /cats:
    get: {operationId: listCats, responses: {'200': {description: ok}}}
`

func pipe(t *testing.T, s string) {
	t.Helper()
	orig := fileio.Stdin
	fileio.Stdin = strings.NewReader(s)
	t.Cleanup(func() { fileio.Stdin = orig })
}

// readSpecFile detects the type from the bytes, so "-" needs no file name.
func TestReadSpecFile_Stdin(t *testing.T) {
	pipe(t, stdinOpenAPI)
	raw, typ, format, err := readSpecFile("-")
	if err != nil {
		t.Fatalf("readSpecFile(-): %v", err)
	}
	if string(raw) != stdinOpenAPI {
		t.Fatalf("raw = %q", raw)
	}
	if typ != client.OPENAPI {
		t.Fatalf("type = %q, want OPENAPI", typ)
	}
	if format == "" {
		t.Fatal("no file format detected")
	}
}

// The error keeps readSpecFile's wrapping, so it names the input.
func TestReadSpecFile_StdinEmpty(t *testing.T) {
	pipe(t, "")
	_, _, _, err := readSpecFile("-")
	if err == nil || !strings.Contains(err.Error(), "read -: nothing on standard input") {
		t.Fatalf("err = %v, want read -: nothing on standard input", err)
	}
}

// "-" is passed through; "./-" still names the file.
func TestResolveSpecPath_Stdin(t *testing.T) {
	t.Chdir(t.TempDir())
	p, err := New()
	if err != nil {
		t.Fatal(err)
	}

	got, err := p.resolveSpecPath("-")
	if err != nil {
		t.Fatalf("resolveSpecPath(-): %v", err)
	}
	if got != "-" {
		t.Fatalf("got %q, want -", got)
	}

	if err := os.WriteFile("-", []byte(stdinOpenAPI), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = p.resolveSpecPath("./-")
	if err != nil {
		t.Fatalf("resolveSpecPath(./-): %v", err)
	}
	if got != "./-" {
		t.Fatalf("got %q, want ./-", got)
	}

	if _, err := p.resolveSpecPath(filepath.Join("nope", "x.yaml")); err == nil {
		t.Fatal("want an error for an unknown file")
	}
}
