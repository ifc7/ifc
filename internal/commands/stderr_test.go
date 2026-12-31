package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/ui"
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

// runIfcBoth runs the same command in two equal setups, without and with extra
// flags, so a command that changes files or the hub can be compared.
func runIfcBoth(t *testing.T, setup func(t *testing.T), flag string, args ...string) (plain, flagged [2]string) {
	t.Helper()
	for i, out := range []*[2]string{&plain, &flagged} {
		run := args
		if i == 1 {
			run = append([]string{flag}, args...)
		}
		t.Run([]string{"without", "with"}[i]+" "+flag, func(t *testing.T) {
			setup(t)
			stdout, stderr, err := runIfc(t, run...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", run, err, stderr)
			}
			*out = [2]string{stdout, stderr}
		})
	}
	return plain, flagged
}

// fetchedProject is a hub with rest-api and billing-api and a fetched checkout
// whose new-api was never pushed.
func fetchedProject(t *testing.T) {
	t.Helper()
	hub := newFakeHub()
	hub.addInterface(restID, "rest-api", restV1)
	hub.addInterface(billingID, "billing-api", billingV1)
	startHub(t, hub)
	statusProject(t)
	if _, stderr, err := runIfc(t, "fetch", "--owned"); err != nil {
		t.Fatalf("fetch: %v\n%s", err, stderr)
	}
}

// --quiet hides messages and warnings; results and exit status do not change.
func TestQuietFlag_HidesMessages(t *testing.T) {
	for _, flag := range []string{"--quiet", "-q"} {
		t.Run("commit "+flag, func(t *testing.T) {
			plain, quiet := runIfcBoth(t, fetchedProject, flag, "commit", "--non-interactive")
			if !strings.Contains(plain[1], `[warn] Skipping "new-api"`) {
				t.Fatalf("commit without %s has no warning:\n%s", flag, plain[1])
			}
			if quiet[1] != "" {
				t.Errorf("commit %s wrote stderr:\n%s", flag, quiet[1])
			}
		})
	}
	t.Run("status stdout is the same", func(t *testing.T) {
		statusProject(t)
		plain, _, err := runIfc(t, "status")
		if err != nil {
			t.Fatal(err)
		}
		quiet, stderr, err := runIfc(t, "status", "-q")
		if err != nil || stderr != "" {
			t.Fatalf("status -q: %v\n%s", err, stderr)
		}
		if quiet != plain || plain == "" {
			t.Errorf("status -q stdout = %q, want %q", quiet, plain)
		}
	})
	t.Run("push --json stdout is the same", func(t *testing.T) {
		setup := func(t *testing.T) {
			fetchedProject(t)
			if _, stderr, err := runIfc(t, "commit", "--non-interactive"); err != nil {
				t.Fatalf("commit: %v\n%s", err, stderr)
			}
		}
		plain, quiet := runIfcBoth(t, setup, "-q", "push", "--non-interactive", "--json",
			"ifc7.dev/i/interface-7/rest-api")
		if quiet[0] != plain[0] || plain[0] == "" {
			t.Errorf("push -q --json stdout = %q, want %q", quiet[0], plain[0])
		}
		if quiet[1] != "" {
			t.Errorf("push -q wrote stderr:\n%s", quiet[1])
		}
	})
	t.Run("log warnings are hidden", func(t *testing.T) {
		for _, quiet := range []bool{false, true} {
			hub := newFakeHub()
			hub.addInterface(restID, "rest-api", restV1)
			startHub(t, hub)
			freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV1})
			if _, stderr, err := runIfc(t, "fetch", "--owned"); err != nil {
				t.Fatalf("fetch: %v\n%s", err, stderr)
			}
			hub.interfaces[restID].ifc.Name = "renamed-api"
			args := []string{"fetch", "--owned"}
			if quiet {
				args = append(args, "-q")
			}
			_, stderr, err := runIfc(t, args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, stderr)
			}
			if got := strings.Contains(stderr, "name changed from"); got == quiet {
				t.Errorf("%v: stderr = %q", args, stderr)
			}
		}
	})
	t.Run("errors and hints still show", func(t *testing.T) {
		hub := newFakeHub()
		hub.rejectAll = true
		startHub(t, hub)
		freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV1})

		_, stderr, err := runIfcMain(t, "fetch", "--owned", "-q")
		if err == nil {
			t.Fatal("fetch against a 401 hub succeeded")
		}
		for _, want := range []string{"Error:", internal.EnvToken} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr is missing %q:\n%s", want, stderr)
			}
		}
	})
	t.Run("login hides only the spinner and the success message", func(t *testing.T) {
		startHub(t, newFakeHub())
		t.Setenv("CI", "")
		origTerm, origLogin := stdinIsTerminal, deviceLogin
		t.Cleanup(func() { stdinIsTerminal, deviceLogin = origTerm, origLogin })
		stdinIsTerminal = func() bool { return true }
		deviceLogin = func(context.Context) error {
			// Like auth.Login: the URL and code go straight to stderr.
			_, _ = fmt.Fprintln(os.Stderr, "Open this URL")
			ui.StartSpinner("Waiting for authorization...")()
			return nil
		}

		_, stderr, err := runIfc(t, "login", "-q")
		if err != nil {
			t.Fatal(err)
		}
		if stderr != "Open this URL\n" {
			t.Errorf("stderr = %q, want only the URL line", stderr)
		}
	})
}

// downHub is a hub whose interface locator always answers 503, asking for an
// immediate retry so the default retries do not slow the test down.
func downHub(t *testing.T) *flakyHub {
	t.Helper()
	hub := newFakeHub()
	hub.addInterface(restID, "rest-api", restV1)
	flaky := &flakyHub{hub: hub, fail: func(r *http.Request, _ int) bool { return r.Method+" "+r.URL.Path == restLocator }}
	startHubHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		flaky.ServeHTTP(w, r)
	}))
	freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV1})
	return flaky
}

// requestLines are the lines --debug logs for hub requests.
func requestLines(stderr string) []string {
	var lines []string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.Contains(l, `msg="hub request"`) {
			lines = append(lines, l)
		}
	}
	return lines
}

// --debug logs every try of every hub request, without the token.
func TestDebugFlag_LogsHubRequests(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		args []string
		want int
	}{
		"flag":              {args: []string{"--debug"}, want: 4},
		"env":               {env: "1", want: 4},
		"flag beats env":    {env: "1", args: []string{"--debug=false"}},
		"verbose":           {args: []string{"--verbose"}},
		"nothing":           {},
		"quiet beats env":   {env: "1", args: []string{"--quiet"}},
		"debug and verbose": {args: []string{"--debug", "--verbose"}, want: 4},
	} {
		t.Run(name, func(t *testing.T) {
			flaky := downHub(t)
			t.Setenv(internal.EnvDebug, tc.env)

			_, stderr, err := runIfc(t, append([]string{"fetch", "--owned", "--non-interactive"}, tc.args...)...)
			if err == nil {
				t.Fatal("fetch succeeded against a hub that answers 503")
			}
			if got := flaky.count(restLocator); got != 4 {
				t.Fatalf("hub saw %d tries, want 4", got)
			}
			lines := requestLines(stderr)
			if len(lines) != tc.want {
				t.Fatalf("%d request lines, want %d:\n%s", len(lines), tc.want, stderr)
			}
			for _, l := range lines {
				for _, want := range []string{"method=GET", "/i/interface-7/rest-api", "status=503", "duration="} {
					if !strings.Contains(l, want) {
						t.Errorf("line is missing %q: %s", want, l)
					}
				}
			}
			if strings.Contains(stderr, testToken) {
				t.Errorf("the token is in stderr:\n%s", stderr)
			}
		})
	}
}

// --debug does not change stdout, and does not stay on for the next command.
func TestDebugFlag_KeepsStdoutAndDoesNotLeak(t *testing.T) {
	fetchedProject(t)
	if _, stderr, err := runIfc(t, "commit", "--non-interactive"); err != nil {
		t.Fatalf("commit: %v\n%s", err, stderr)
	}

	stdout, stderr, err := runIfc(t, "push", "--non-interactive", "--json", "--debug",
		"ifc7.dev/i/interface-7/rest-api")
	if err != nil {
		t.Fatalf("push --debug: %v\n%s", err, stderr)
	}
	if len(requestLines(stderr)) == 0 {
		t.Errorf("no request lines:\n%s", stderr)
	}
	if !json.Valid([]byte(stdout)) {
		t.Errorf("stdout is not one JSON document:\n%s", stdout)
	}

	_, stderr, err = runIfc(t, "fetch", "--owned")
	if err != nil || len(requestLines(stderr)) != 0 || strings.Contains(stderr, "level=DEBUG") {
		t.Errorf("after --debug: err = %v, stderr:\n%s", err, stderr)
	}
}
