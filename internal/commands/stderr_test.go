package commands

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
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

// startAnonHub serves a hub that answers 401 to everything and records each request's
// Authorization header.
func startAnonHub(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"unauthorized"}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv(internal.EnvHubURL, srv.URL)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, auths...)
	}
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
		startAnonHub(t)
		freshCheckout(t, "use:\n  - ref: ifc7.dev/i/acme/pets\nown: []\n", map[string]string{
			"api.yaml": specYAML,
		})

		_, stderr, err := runIfc(t, "fetch", "--verbose")
		if err == nil {
			t.Fatal("expected fetch to fail against a 401 hub")
		}
		if !strings.Contains(stderr, "failed to read client credentials") {
			t.Fatalf("expected debug credential log on stderr, got:\n%s", stderr)
		}
	})
}

func TestHubCommands_WithoutLoginSendUnauthenticatedRequests(t *testing.T) {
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
			auths := startAnonHub(t)
			freshCheckout(t, tc.ifcYAML, map[string]string{"api.yaml": specYAML})

			stdout, stderr, err := runIfc(t, tc.args...)
			if err == nil {
				t.Fatalf("%s expected error from 401 hub, got nil", tc.name)
			}
			msg := err.Error()
			if tc.inStdout {
				msg = stdout
			}
			if !strings.Contains(msg, "HTTP 401") {
				t.Fatalf("%s expected the hub's 401, got err=%v stdout=%q", tc.name, err, stdout)
			}
			got := auths()
			if len(got) == 0 {
				t.Fatalf("%s sent no request to the hub", tc.name)
			}
			for _, a := range got {
				if a != "" {
					t.Fatalf("%s sent Authorization header %q without a login", tc.name, a)
				}
			}
			if strings.Contains(stderr, "failed to read client credentials") || strings.Contains(stderr, "writing file") {
				t.Fatalf("%s leaked debug noise to stderr:\n%s", tc.name, stderr)
			}
		})
	}
}

// Commands that do something, rather than report something, leave stdout empty.
func TestMessagesGoToStderr(t *testing.T) {
	hub := newFakeHub()
	hub.addInterface(restID, "rest-api", restV1)
	hub.addInterface(billingID, "billing-api", billingV1)
	startHub(t, hub)
	statusProject(t) // rest-api differs from the hub, billing-api does not, new-api was never pushed
	orig := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = orig })
	t.Setenv("CI", "")

	for _, tc := range []struct {
		edit       string // a file to change first
		args       []string
		wantStderr []string
	}{
		{args: []string{"fetch", "--owned"}},
		{args: []string{"commit", "--non-interactive"}, wantStderr: []string{`[warn] Skipping "new-api"`}},
		{args: []string{"push", "--non-interactive", "ifc7.dev/i/interface-7/rest-api"}, wantStderr: []string{
			`[ok] Pushed revision for "rest-api".`,
		}},
		{args: []string{"push", "--non-interactive", "ifc7.dev/i/interface-7/billing-api"}, wantStderr: []string{
			`[info] Interface "billing-api" is up to date.`,
		}},
		{edit: "api/v0.yaml", args: []string{"checkout", "rest-api"}, wantStderr: []string{
			`[warn] Skipped "rest-api": local modifications`,
		}},
		{args: []string{"scan"}, wantStderr: []string{"No untracked interface specifications found."}},
	} {
		if tc.edit != "" {
			if err := os.WriteFile(tc.edit, []byte(restV1), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		stdout, stderr, err := runIfc(t, tc.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", tc.args, err, stderr)
		}
		if stdout != "" {
			t.Errorf("%v wrote messages to stdout:\n%s", tc.args, stdout)
		}
		for _, want := range tc.wantStderr {
			if !strings.Contains(stderr, want) {
				t.Errorf("%v: stderr is missing %q:\n%s", tc.args, want, stderr)
			}
		}
	}
}

// Through a pipe, status prints the table and nothing that a script must skip.
func TestStatusStdoutIsOnlyTheReport(t *testing.T) {
	const title = "Owned interface status"
	for name, terminal := range map[string]bool{"pipe": false, "terminal": true} {
		t.Run(name, func(t *testing.T) {
			colorEnv(t)
			t.Setenv("NO_COLOR", "1")
			if terminal {
				terminalFor(t, "stdout")
			}
			statusProject(t)
			stdout, stderr, err := runIfc(t, "status")
			if err != nil || stderr != "" {
				t.Fatalf("status: %v\n%s", err, stderr)
			}
			if got := strings.Contains(stdout, title); got != terminal {
				t.Errorf("title on stdout = %v, want %v:\n%s", got, terminal, stdout)
			}
			if !terminal && !strings.HasPrefix(stdout, "  status ") {
				t.Errorf("stdout does not start with the column header:\n%s", stdout)
			}
			for _, want := range []string{"rest-api", "billing-api", "new-api", "3 owned interface(s)"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout is missing %q:\n%s", want, stdout)
				}
			}
		})
	}
	t.Run("no owned interfaces", func(t *testing.T) {
		t.Setenv("NO_COLOR", "1")
		freshCheckout(t, "use: []\n", map[string]string{})
		stdout, stderr, err := runIfc(t, "status")
		if err != nil {
			t.Fatal(err)
		}
		if stdout != "" || !strings.Contains(stderr, "No owned interfaces tracked in ifc.yaml.") {
			t.Errorf("stdout = %q, stderr = %q, want the message on stderr only", stdout, stderr)
		}
	})
}
