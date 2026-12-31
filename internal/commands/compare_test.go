package commands

import (
	"strings"
	"testing"
)

const (
	compareBefore = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths:\n  /pets:\n    get:\n      responses:\n        \"200\":\n          description: ok\n"
	compareAfter  = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

	compareDeprecation = "[warn] compare --verbose is deprecated; use --changes\n"
)

// --changes lists the changes; the old --verbose still does, with a notice on stderr.
func TestCompareChangesFlag(t *testing.T) {
	isolateNoAuth(t)
	freshCheckout(t, "use: []\n", map[string]string{"a.yaml": compareBefore, "b.yaml": compareAfter})

	want, stderr, err := runIfc(t, "compare", "a.yaml", "b.yaml", "--changes")
	if err != nil || stderr != "" {
		t.Fatalf("compare --changes: %v\n%s", err, stderr)
	}
	if !strings.Contains(want, "BREAKING") {
		t.Fatalf("no change list on stdout:\n%s", want)
	}
	short, _, err := runIfc(t, "compare", "a.yaml", "b.yaml")
	if err != nil || strings.Contains(short, "BREAKING") {
		t.Fatalf("compare without flags: %v\n%s", err, short)
	}

	for _, flag := range []string{"--verbose", "-v"} {
		stdout, stderr, err := runIfc(t, "compare", "a.yaml", "b.yaml", flag)
		if err != nil {
			t.Fatalf("compare %s: %v\n%s", flag, err, stderr)
		}
		if stdout != want {
			t.Errorf("compare %s stdout = %q, want %q", flag, stdout, want)
		}
		if stderr != compareDeprecation {
			t.Errorf("compare %s stderr = %q, want %q", flag, stderr, compareDeprecation)
		}
	}
}

func TestCompareChangesHelp(t *testing.T) {
	stdout, _, err := runIfc(t, "compare", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "--changes") {
		t.Errorf("help does not show --changes:\n%s", stdout)
	}
	for _, old := range []string{"-v, --verbose", "      --verbose "} {
		if strings.Contains(stdout, old) {
			t.Errorf("help shows the old flag %q:\n%s", old, stdout)
		}
	}
}
