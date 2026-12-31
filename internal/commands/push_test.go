package commands

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/client"
)

func TestPushSkippedExitsPartial(t *testing.T) {
	hub := newFakeHub()
	startHub(t, hub)
	freshCheckout(t, "use: []\nown:\n  - name: new-api\n    ref: \"\"\n    path: api/new.yaml\n", map[string]string{
		"api/new.yaml": restV1,
	})

	// Non-JSON mode prints the skip message to stderr and exits ExitPartial.
	resetCommands(t, rootCmd)
	nonJSONOut, nonJSONErr := captureFile(t, "stdout"), captureFile(t, "stderr")
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = nonJSONOut, nonJSONErr
	rootCmd.SetArgs([]string{"push", "--non-interactive"})
	code := execute(context.Background(), rootCmd, nonJSONErr)
	os.Stdout, os.Stderr = origOut, origErr
	if code != ExitPartial {
		t.Fatalf("exit = %d, want %d; stderr:\n%s", code, ExitPartial, readCapture(t, nonJSONErr))
	}
	if out := readCapture(t, nonJSONOut); strings.Contains(out, "Skipping") {
		t.Errorf("skip message is on stdout:\n%s", out)
	}
	skipErr := readCapture(t, nonJSONErr)
	if !strings.Contains(skipErr, `Skipping "new-api"`) || !strings.Contains(skipErr, "--owner") {
		t.Fatalf("stderr missing skip message:\n%s", skipErr)
	}
	if strings.Contains(skipErr, "set owner in ifc.yaml") {
		t.Errorf("skip message suggests an owner field in ifc.yaml: %s", skipErr)
	}
	if !strings.Contains(skipErr, "1 interface skipped") {
		t.Fatalf("stderr missing summary:\n%s", skipErr)
	}

	// With --json, the report is still written to stdout and exit code is ExitPartial.
	resetCommands(t, rootCmd)
	outFile, errFile := captureFile(t, "stdout"), captureFile(t, "stderr")
	os.Stdout, os.Stderr = outFile, errFile
	defer func() { os.Stdout, os.Stderr = origOut, origErr }()
	rootCmd.SetArgs([]string{"push", "--non-interactive", "--json"})
	code = execute(context.Background(), rootCmd, errFile)
	if code != ExitPartial {
		t.Fatalf("exit = %d, want %d; stderr:\n%s", code, ExitPartial, readCapture(t, errFile))
	}
	if stderr := readCapture(t, errFile); !strings.Contains(stderr, `Skipping "new-api"`) || !strings.Contains(stderr, "1 interface skipped") {
		t.Fatalf("stderr missing skip message or summary:\n%s", stderr)
	}
	report := decodePushReport(t, readCapture(t, outFile))
	if len(report.Interfaces) != 1 || report.Interfaces[0].Status != "skipped" {
		t.Fatalf("unexpected report: %+v", report.Interfaces)
	}

	// --allow-skipped opts back into exit 0.
	code, stderr := runExit(t, "push", "--non-interactive", "--json", "--allow-skipped")
	wantStatus(t, code, stderr, ExitOK)
}

func TestPushOwnerFlagCreatesInterface(t *testing.T) {
	const orgID = "org_01acme00000000000000000000"
	const ifcID = "interface_01created000000000000000"
	var gotOwner string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/users/current":
			writeJSON(w, http.StatusOK, client.User{Id: testUserID, Slug: "ci-user", Name: "CI"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/organizations":
			writeJSON(w, http.StatusOK, []client.Organization{{Id: orgID, Slug: "acme", Name: "Acme"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/interfaces":
			var req client.CreateInterfaceRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode CreateInterface: %v", err)
			}
			gotOwner = req.Owner
			writeJSON(w, http.StatusCreated, client.Interface{
				Id:           ifcID,
				Name:         req.Name,
				Slug:         "new-api",
				Owner:        orgID,
				CanonicalUrl: "/i/acme/new-api",
				Type:         req.Type,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/interfaces/"+ifcID+"/revisions":
			writeJSON(w, http.StatusCreated, client.InterfaceRevisionDescriptor{
				Id:        "revision_01created0000000000000000",
				CreatedAt: time.Date(2026, time.November, 1, 0, 0, 1, 0, time.UTC),
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "not found"})
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(internal.EnvHubURL, srv.URL)
	t.Setenv(internal.EnvToken, testToken)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("NO_COLOR", "1")

	manifest := `{
  "interfaces": {
    "new-api": {
      "name": "new-api",
      "type": "OPENAPI",
      "revisions": {
        "sha1": {
          "id": "sha1",
          "checksum": "sha1",
          "createdAt": "2026-11-01T00:00:00Z",
          "createdBy": "` + testUserID + `",
          "specification": "b3BlbmFwaTogMy4wLjAK"
        }
      },
      "releases": {}
    }
  }
}`
	freshCheckout(t, "use: []\nown:\n  - name: new-api\n    ref: \"\"\n    path: api/new.yaml\n", map[string]string{
		"api/new.yaml":           restV1,
		internal.IfcManifestPath: manifest,
	})

	stdout, stderr, err := runIfc(t, "push", "--non-interactive", "--owner", "acme", "--json")
	if err != nil {
		t.Fatalf("push --owner: %v\n%s", err, stderr)
	}
	if gotOwner != orgID {
		t.Fatalf("created interface owner = %q, want %q", gotOwner, orgID)
	}
	report := decodePushReport(t, stdout)
	if len(report.Interfaces) != 1 || report.Interfaces[0].Status != "pushed" {
		t.Fatalf("unexpected report: %+v", report.Interfaces)
	}
	if !strings.Contains(report.Interfaces[0].Ref, "/i/acme/new-api") {
		t.Fatalf("ref = %q, want /i/acme/new-api", report.Interfaces[0].Ref)
	}
	cfgBytes, err := os.ReadFile(filepath.Clean(internal.IfcConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgBytes), "/i/acme/new-api") {
		t.Fatalf("ifc.yaml was not updated with ref:\n%s", string(cfgBytes))
	}
}
