package commands

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal"
)

// setBuildValues sets the ldflags-style build values for one test.
func setBuildValues(t *testing.T, version, commit, built string) {
	t.Helper()
	oldV, oldC, oldB := internal.BuildVersion, internal.GitCommit, internal.BuildTime
	internal.BuildVersion, internal.GitCommit, internal.BuildTime = version, commit, built
	t.Cleanup(func() { internal.BuildVersion, internal.GitCommit, internal.BuildTime = oldV, oldC, oldB })
}

// R1: `ifc version` prints every build value, works outside a project and with no login.
func TestVersionText(t *testing.T) {
	setBuildValues(t, "v1.2.3", "abc123def456", "2026-12-15T10:00:00Z")
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	stdout, stderr, err := runIfc(t, "version")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	want := "ifc v1.2.3\n" +
		"commit:     abc123def456\n" +
		"built:      2026-12-15T10:00:00Z\n" +
		"go:         " + runtime.Version() + "\n" +
		"platform:   " + runtime.GOOS + "/" + runtime.GOARCH + "\n"
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
}

// R2: `ifc version --json` prints one JSON object with schemaVersion and the build values.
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
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, stdout)
	}
	want := map[string]any{
		"schemaVersion": float64(1),
		"version":       "v1.2.3",
		"commit":        "abc123def456",
		"buildTime":     "2026-12-15T10:00:00Z",
		"goVersion":     runtime.Version(),
		"os":            runtime.GOOS,
		"arch":          runtime.GOARCH,
	}
	if len(got) != len(want) {
		t.Errorf("keys = %v, want exactly %d keys", got, len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if !strings.HasPrefix(stdout, "{\n  \"") {
		t.Errorf("stdout is not indented with 2 spaces:\n%s", stdout)
	}
}

// R3: `ifc version` takes no arguments.
func TestVersionRejectsArgs(t *testing.T) {
	stdout, _, err := runIfc(t, "version", "extra")
	if err == nil {
		t.Fatal("err = nil, want an error for an extra argument")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// R4: `ifc --version` keeps its one-line output.
func TestRootVersionFlagUnchanged(t *testing.T) {
	stdout, _, err := runIfc(t, "--version")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if want := "ifc version " + rootCmd.Version + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// Inner: currentBuildInfo reads the build globals, the runtime and the JSON schema version.
func TestBuildInfoFromGlobals(t *testing.T) {
	setBuildValues(t, "v9.9.9", "deadbeef", "yesterday")
	want := buildInfo{
		SchemaVersion: internal.JSONSchemaVersion,
		Version:       "v9.9.9",
		Commit:        "deadbeef",
		BuildTime:     "yesterday",
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
	}
	if got := currentBuildInfo(); got != want {
		t.Errorf("currentBuildInfo() = %+v, want %+v", got, want)
	}
}

// Inner: the JSON key names are part of the contract that schemaVersion versions.
func TestBuildInfoJSONKeys(t *testing.T) {
	b, err := json.Marshal(buildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schemaVersion":0,"version":"","commit":"","buildTime":"","goVersion":"","os":"","arch":""}`
	if string(b) != want {
		t.Errorf("json = %s, want %s", b, want)
	}
}
