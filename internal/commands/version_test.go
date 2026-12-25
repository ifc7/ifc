package commands

import (
	"testing"

	"github.com/ifc7/ifc/internal"
)

// setBuildValues sets the ldflags-style build values for one test.
func setBuildValues(t *testing.T, version, commit, built string) {
	t.Helper()
	oldV, oldC, oldB, oldRoot := internal.BuildVersion, internal.GitCommit, internal.BuildTime, rootCmd.Version
	internal.BuildVersion, internal.GitCommit, internal.BuildTime, rootCmd.Version = version, commit, built, version
	t.Cleanup(func() {
		internal.BuildVersion, internal.GitCommit, internal.BuildTime, rootCmd.Version = oldV, oldC, oldB, oldRoot
	})
}

// `ifc version` and `ifc --version` print the same line, outside a project and with no login.
func TestVersionMatchesVersionFlag(t *testing.T) {
	setBuildValues(t, "v1.2.3", "abc123def456", "2026-12-15T10:00:00Z")
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	for _, arg := range []string{"version", "--version"} {
		stdout, stderr, err := runIfc(t, arg)
		if err != nil {
			t.Fatalf("ifc %s: %v", arg, err)
		}
		if stderr != "" {
			t.Errorf("ifc %s: stderr = %q, want empty", arg, stderr)
		}
		if want := "ifc version v1.2.3\n"; stdout != want {
			t.Errorf("ifc %s: stdout = %q, want %q", arg, stdout, want)
		}
	}
}

// `ifc version --json` prints one JSON object with the version, commit and build time.
func TestVersionJSON(t *testing.T) {
	setBuildValues(t, "v1.2.3", "abc123def456", "2026-12-15T10:00:00Z")
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	stdout, stderr, err := runIfc(t, "version", "--json")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	want := `{
  "version": "v1.2.3",
  "commit": "abc123def456",
  "buildTime": "2026-12-15T10:00:00Z"
}
`
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
}

// `ifc version` takes no arguments.
func TestVersionRejectsArgs(t *testing.T) {
	stdout, _, err := runIfc(t, "version", "extra")
	if err == nil {
		t.Fatal("err = nil, want an error for an extra argument")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}
