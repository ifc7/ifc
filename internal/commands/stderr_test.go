package commands

import (
	"os"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal"
)

func isolateNoAuth(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv(internal.EnvToken, "")
	t.Setenv("NO_COLOR", "1")
}

func TestLocalCommands_NoStderrNoiseWithoutLogin(t *testing.T) {
	const specYAML = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

	isolateNoAuth(t)
	t.Chdir(t.TempDir())

	if err := os.WriteFile("api.yaml", []byte(specYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "init", args: []string{"init", "--non-interactive"}},
		{name: "add", args: []string{"add", "api.yaml", "pets", "--non-interactive"}},
		{name: "status", args: []string{"status"}},
		{name: "compare", args: []string{"compare", "api.yaml", "api.yaml"}},
		{name: "lint", args: []string{"lint", "api.yaml"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, err := runIfc(t, tc.args...)
			if err != nil {
				t.Fatalf("%s failed: %v\nstderr: %s", tc.name, err, stderr)
			}
			if stderr != "" {
				t.Fatalf("%s wrote unexpected stderr:\n%s", tc.name, stderr)
			}
		})
	}
}

func TestVerboseFlag_EnablesDebugOutput(t *testing.T) {
	const specYAML = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

	t.Run("init --verbose logs file writes", func(t *testing.T) {
		isolateNoAuth(t)
		t.Chdir(t.TempDir())

		_, stderr, err := runIfc(t, "init", "--verbose")
		if err != nil {
			t.Fatalf("init --verbose failed: %v\nstderr: %s", err, stderr)
		}
		if !strings.Contains(stderr, "writing file") || !strings.Contains(stderr, "ifc.yaml") {
			t.Fatalf("expected writing file debug log on stderr, got:\n%s", stderr)
		}
	})

	t.Run("subsequent non-verbose command stays quiet", func(t *testing.T) {
		isolateNoAuth(t)
		t.Chdir(t.TempDir())

		_, stderr, err := runIfc(t, "init")
		if err != nil {
			t.Fatalf("init failed: %v\nstderr: %s", err, stderr)
		}
		if stderr != "" {
			t.Fatalf("expected empty stderr after --verbose test, got:\n%s", stderr)
		}
	})

	t.Run("fetch --verbose logs credential read detail on stderr", func(t *testing.T) {
		isolateNoAuth(t)
		freshCheckout(t, "use:\n  - ref: ifc7.dev/i/acme/pets\nown: []\n", map[string]string{
			"api.yaml": specYAML,
		})

		_, stderr, err := runIfc(t, "fetch", "--verbose")
		if err == nil || !strings.Contains(err.Error(), "not logged in; run ifc login or set IFC_TOKEN") {
			t.Fatalf("expected not logged in error, got: %v", err)
		}
		if !strings.Contains(stderr, "failed to read client credentials") {
			t.Fatalf("expected debug credential log on stderr, got:\n%s", stderr)
		}
	})
}

func TestHubCommands_NotLoggedInError(t *testing.T) {
	const specYAML = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

	for _, tc := range []struct {
		name     string
		ifcYAML  string
		args     []string
		inStdout bool
	}{
		{
			name:    "use",
			ifcYAML: "use: []\nown: []\n",
			args:    []string{"use", "ifc7.dev/i/acme/pets"},
		},
		{
			name:    "fetch",
			ifcYAML: "use:\n  - ref: ifc7.dev/i/acme/pets\nown: []\n",
			args:    []string{"fetch"},
		},
		{
			name:    "push",
			ifcYAML: "use: []\nown:\n  - name: pets\n    ref: ifc7.dev/i/acme/pets\n    path: api.yaml\n",
			args:    []string{"push", "--non-interactive"},
		},
		{
			name:     "lint --hub",
			ifcYAML:  "use: []\nown:\n  - name: pets\n    ref: ifc7.dev/i/acme/pets\n    path: api.yaml\n",
			args:     []string{"lint", "--hub"},
			inStdout: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateNoAuth(t)
			freshCheckout(t, tc.ifcYAML, map[string]string{"api.yaml": specYAML})

			stdout, stderr, err := runIfc(t, tc.args...)
			if err == nil {
				t.Fatalf("%s expected error, got nil", tc.name)
			}
			msg := err.Error()
			if tc.inStdout {
				msg = stdout
			}
			if !strings.Contains(msg, "not logged in; run ifc login or set IFC_TOKEN") {
				t.Fatalf("%s expected not logged in message, got err=%v stdout=%q", tc.name, err, stdout)
			}
			if strings.Contains(stderr, "failed to read client credentials") || strings.Contains(stderr, "writing file") {
				t.Fatalf("%s leaked debug noise to stderr:\n%s", tc.name, stderr)
			}
		})
	}
}
