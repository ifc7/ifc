package commands

import (
	"os"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal"
)

// readConfigFile returns the content of ifc.yaml in the current directory.
func readConfigFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(internal.IfcConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// wantNoOp checks that a repeated command succeeded, said so on stderr only,
// and left ifc.yaml as it was.
func wantNoOp(t *testing.T, before, stdout, stderr string, err error, message string) {
	t.Helper()
	if err != nil {
		t.Fatalf("repeat failed: %v", err)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
	if !strings.Contains(stderr, message) {
		t.Errorf("stderr = %q, want %q", stderr, message)
	}
	if after := readConfigFile(t); after != before {
		t.Errorf("ifc.yaml changed:\n%s\nwant:\n%s", after, before)
	}
}

func TestInit_RepeatIsNoOp(t *testing.T) {
	isolateNoAuth(t)
	freshCheckout(t, "# our APIs\nuse: []\nown: []\n", map[string]string{})
	before := readConfigFile(t)

	stdout, stderr, err := runIfc(t, "init")
	wantNoOp(t, before, stdout, stderr, err, "project is already initialized")
}

func TestInit_RepeatReportsBrokenConfig(t *testing.T) {
	isolateNoAuth(t)
	freshCheckout(t, "own: {not a list\n", map[string]string{})

	_, stderr, err := runIfc(t, "init")
	if err == nil || !strings.Contains(err.Error(), "invalid config") {
		t.Fatalf("err = %v, want an invalid config error; stderr: %s", err, stderr)
	}
}
