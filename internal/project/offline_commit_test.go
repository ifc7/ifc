package project

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/internal/pkg/testutils"
	"github.com/ifc7/ifc/internal/tui"
)

// R1 (#60): the first commit of a new interface records it locally without the hub,
// so the Quickstart can run commit before login. The mock has no expectations:
// any hub call fails the test.
func TestCommit_NewInterfaceOffline(t *testing.T) {
	orig := promptNewInterfaceCommit
	promptNewInterfaceCommit = func(_ context.Context, name string, typ client.InterfaceType) (tui.NewInterface, error) {
		return tui.NewInterface{Name: name, Description: "Pets", Type: typ}, nil
	}
	t.Cleanup(func() { promptNewInterfaceCommit = orig })

	file := filepath.Join(t.TempDir(), "openapi.yaml")
	spec := []byte("openapi: 3.0.0\ninfo:\n  title: t\n  version: 0.1.0\npaths: {}\n")
	if err := os.WriteFile(file, spec, 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := projectWithMockClient(t, Config{Own: []Owned{{Name: "rest-api", Path: file}}}, *NewManifest(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := proj.Commit(t.Context(), CommitParams{Notes: testutils.Ptr("First version")}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	entry, ok := proj.manifest.Interfaces["rest-api"]
	if !ok || entry.LatestRevision == nil {
		t.Fatalf("rest-api not committed: %+v", proj.manifest.Interfaces)
	}
	if entry.LatestRevision.CreatedBy != "" {
		t.Fatalf("CreatedBy = %q, want empty (push sets the author)", entry.LatestRevision.CreatedBy)
	}
	if n := entry.LatestRevision.Notes; n == nil || *n != "First version" {
		t.Fatalf("notes = %v", n)
	}
}

// R2 (#60): a new revision of an interface already in the local manifest does not ask
// the hub for the current user. Only the ref lookup is allowed.
func TestCommit_NewRevisionDoesNotAskForUser(t *testing.T) {
	failOnPrompt(t)
	proj, err := projectWithMockClient(t,
		Config{Own: []Owned{{Name: "ifc7-rest", Ref: "ifc7.dev/i/interface7/rest-api", Path: testApiPath}}},
		mustParseManifest(t, testManifestBytes),
		func(mock *client.MockClientWithResponsesIfc) {
			mock.EXPECT().
				GetInterfaceByCanonicalPathWithResponse(gomock.Any(), gomock.Eq("ifc7.dev"), gomock.Eq("interface7"), gomock.Eq("rest-api")).
				Return(&client.CanonicalInterfaceMeta{Id: "interface_01kn3ma93qe59r0p8kw6821y2n"}, http.StatusOK, nil).
				AnyTimes()
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := proj.Commit(t.Context(), CommitParams{NonInteractive: true, Notes: testutils.Ptr("offline")}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	for _, ifc := range proj.manifest.Interfaces {
		if ifc.LatestRevision == nil || ifc.LatestRevision.Notes == nil || *ifc.LatestRevision.Notes != "offline" {
			t.Fatalf("no new revision: %+v", ifc.LatestRevision)
		}
	}
}
