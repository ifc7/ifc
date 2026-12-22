package commands

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/internal/pkg/testutils"
	"github.com/ifc7/ifc/internal/project"
)

const offlineSpec = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

// offlineManifest is a manifest that already holds "pets", committed once but never pushed.
func offlineManifest(t *testing.T) string {
	t.Helper()
	rev := client.InterfaceRevision{Id: "old", Checksum: "old", CreatedAt: time.Now(), Notes: testutils.Ptr("First version")}
	m := project.Manifest{Interfaces: map[string]*project.ManifestInterface{
		"pets": {
			Interface: client.Interface{Id: "pets", Name: "pets", Type: client.OPENAPI, LatestRevision: &rev},
			Revisions: map[string]*client.InterfaceRevision{"old": &rev},
			Releases:  map[string]*client.InterfaceRelease{},
		},
	}}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// R2 + R4 (#60): with no login, commit records a new revision of an interface that is
// already in the local manifest, ref or not, and never calls the hub. An interface that
// was never committed is skipped with a hint that does not point back at push.
func TestCommit_OfflineRevision(t *testing.T) {
	isolateNoAuth(t)
	requests := startAnonHub(t)
	freshCheckout(t, "own:\n    - name: pets\n      path: pets.yaml\n    - name: new-api\n      path: new.yaml\n", map[string]string{
		"pets.yaml":              offlineSpec,
		"new.yaml":               offlineSpec,
		internal.IfcManifestPath: offlineManifest(t),
	})

	_, stderr, err := runIfc(t, "commit", "--non-interactive", "--notes", "Second version")
	if err != nil {
		t.Fatalf("commit: %v\n%s", err, stderr)
	}
	if got := requests(); len(got) != 0 {
		t.Fatalf("commit sent %d request(s) to the hub", len(got))
	}
	const hint = `Skipping "new-api": not committed yet. Run 'ifc commit' interactively once to add it.`
	if !strings.Contains(stderr, hint) {
		t.Fatalf("stderr lacks %q:\n%s", hint, stderr)
	}

	b, err := os.ReadFile(internal.IfcManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var m project.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	pets := m.Interfaces["pets"]
	if pets == nil || len(pets.Revisions) != 2 || pets.LatestRevision == nil ||
		pets.LatestRevision.Notes == nil || *pets.LatestRevision.Notes != "Second version" {
		t.Fatalf("pets has no new revision: %s", b)
	}
	if _, ok := m.Interfaces["new-api"]; ok {
		t.Fatal("new-api was committed without its prompt")
	}
}

// R3 (#60): a commit error names the interface, not its empty ref.
func TestCommit_ErrorNamesInterface(t *testing.T) {
	isolateNoAuth(t)
	t.Setenv("CI", "")
	orig := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = orig })
	freshCheckout(t, "own:\n    - name: rest-api\n      path: missing.yaml\n", map[string]string{})

	_, stderr, err := runIfc(t, "commit", "--notes", "First version")
	if err == nil || exitCode(err) != ExitFailure {
		t.Fatalf("err = %v (exit %d), want exit %d\n%s", err, exitCode(err), ExitFailure, stderr)
	}
	const want = `error committing "rest-api": error reading local copy missing.yaml`
	if !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("error = %q, want prefix %q", err, want)
	}
}
