//go:build unix

package commands

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/project"
)

const lockTestSpec = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

// lockTestEnv gives the test an empty user config and no token, so no real login is used.
func lockTestEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(internal.EnvToken, "")
	t.Setenv(internal.EnvHubURL, "http://127.0.0.1:1") // never reach a real hub
	t.Setenv("NO_COLOR", "1")
}

// holdLock takes the project lock for the rest of the test, like a second ifc run would.
func holdLock(t *testing.T) {
	t.Helper()
	unlock, err := project.Lock()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
}

func TestWriteCommands_RefuseWhileLocked(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "add", args: []string{"add", "api.yaml", "pets", "--non-interactive"}},
		{name: "use", args: []string{"use", "ifc7.dev/i/acme/pets"}},
		{name: "fetch", args: []string{"fetch"}},
		{name: "commit", args: []string{"commit", "--non-interactive"}},
		{name: "push", args: []string{"push", "--non-interactive"}},
		{name: "checkout", args: []string{"checkout"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lockTestEnv(t)
			freshCheckout(t, "use: []\nown: []\n", map[string]string{"api.yaml": lockTestSpec})
			before, err := os.ReadFile(internal.IfcConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			holdLock(t)

			_, _, err = runIfc(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), "another ifc command is running in this project") {
				t.Fatalf("%s: expected lock error, got %v", tc.name, err)
			}
			after, err := os.ReadFile(internal.IfcConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("%s changed ifc.yaml while locked:\n%s", tc.name, after)
			}
		})
	}
}

func TestInit_RefusesWhileLocked(t *testing.T) {
	lockTestEnv(t)
	t.Chdir(t.TempDir())
	holdLock(t)

	_, _, err := runIfc(t, "init", "--non-interactive")
	if err == nil || !strings.Contains(err.Error(), "another ifc command is running in this project") {
		t.Fatalf("expected lock error, got %v", err)
	}
	if _, err := os.Stat(internal.IfcConfigFile); !os.IsNotExist(err) {
		t.Fatalf("init created %s while locked", internal.IfcConfigFile)
	}
}

func TestReadOnlyCommands_RunWhileLocked(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "status", args: []string{"status"}},
		{name: "lint", args: []string{"lint", "api.yaml"}},
		{name: "compare", args: []string{"compare", "api.yaml", "api.yaml"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lockTestEnv(t)
			freshCheckout(t, "use: []\nown: []\n", map[string]string{"api.yaml": lockTestSpec})
			holdLock(t)

			if _, stderr, err := runIfc(t, tc.args...); err != nil {
				t.Fatalf("%s failed while lock held: %v\nstderr: %s", tc.name, err, stderr)
			}
		})
	}
}

func TestWriteCommands_OutsideProjectCreateNoIfcFolder(t *testing.T) {
	lockTestEnv(t)
	t.Chdir(t.TempDir())

	if _, _, err := runIfc(t, "fetch"); err == nil {
		t.Fatal("expected fetch outside a project to fail")
	}
	if _, err := os.Stat(internal.IfcFolder); !os.IsNotExist(err) {
		t.Fatalf("fetch outside a project created %s", internal.IfcFolder)
	}
}
