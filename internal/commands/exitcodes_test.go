package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/internal/pkg/auth"
	"github.com/ifc7/ifc/internal/pkg/crash"
	"github.com/ifc7/ifc/internal/pkg/httperr"
	"github.com/ifc7/ifc/pkg/plugins/runner"
)

// TestExitStatusValues pins the numbers, which are a contract with CI scripts.
// The other tests use the constants, so only this one catches a renumbering.
func TestExitStatusValues(t *testing.T) {
	for _, tt := range []struct {
		name      string
		got, want int
	}{
		{"ExitOK", ExitOK, 0},
		{"ExitFailure", ExitFailure, 1},
		{"ExitUsage", ExitUsage, 2},
		{"ExitPolicy", ExitPolicy, 3},
		{"ExitAuth", ExitAuth, 4},
		{"ExitUnavailable", ExitUnavailable, 5},
		{"ExitInternal", ExitInternal, 6},
		{"ExitInterrupted", ExitInterrupted, 130},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

func TestExitCode(t *testing.T) {
	netErr := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	urlErr := func(err error) error { return &url.Error{Op: "Get", URL: "https://ifc7.dev/i/a/b", Err: err} }
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, ExitOK},
		{"plain error", errors.New("unreadable file"), ExitFailure},
		{"explicit code", &ExitError{Code: ExitPolicy, Err: errors.New("gate blocked")}, ExitPolicy},
		{"explicit code wins over its cause", &ExitError{Code: ExitPolicy, Err: httperr.Status(503)}, ExitPolicy},
		{"usage error", fmt.Errorf("lint: %w", &UsageError{Err: errors.New("unknown flag: --x")}), ExitUsage},
		{"cobra unknown command", errors.New(`unknown command "bogus" for "ifc"`), ExitUsage},
		{"cobra required flag", errors.New(`required flag(s) "name" not set`), ExitUsage},
		{"token rejected", fmt.Errorf("resolve: %w", client.ErrTokenRejected), ExitAuth},
		{"login required", fmt.Errorf("unable to refresh token: %w", auth.ErrLoginRequired), ExitAuth},
		{"no saved login", fmt.Errorf("read: %w", auth.ErrCredentialsNotFound), ExitAuth},
		{"HTTP 401", fmt.Errorf("fetch: %w", httperr.Status(401)), ExitAuth},
		{"HTTP 403", fmt.Errorf("fetch: %w", httperr.Status(403)), ExitAuth},
		{"HTTP 404", fmt.Errorf("fetch: %w", httperr.Status(404)), ExitFailure},
		{"HTTP 429", fmt.Errorf("fetch: %w", httperr.Status(429)), ExitUnavailable},
		{"HTTP 500", fmt.Errorf("fetch: %w", httperr.Status(500)), ExitUnavailable},
		{"HTTP 503", fmt.Errorf("fetch: %w", httperr.Status(503)), ExitUnavailable},
		{"connection refused", urlErr(netErr), ExitUnavailable},
		{"request timeout", urlErr(context.DeadlineExceeded), ExitUnavailable},
		// A local time budget is not a hub outage.
		{"plugin budget", fmt.Errorf("%w: %w", runner.ErrBudgetExceeded, context.DeadlineExceeded), ExitFailure},
		{"panic", crash.New("boom"), ExitInternal},
		{"panic of a network error", crash.New(netErr), ExitInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exitCode(tt.err); got != tt.want {
				t.Errorf("exitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestCommonExitCode(t *testing.T) {
	auth401 := httperr.Status(401)
	down := httperr.Status(503)
	tests := []struct {
		name string
		errs []error
		want int
	}{
		{"all auth", []error{auth401, client.ErrTokenRejected}, ExitAuth},
		{"all unavailable", []error{down, down}, ExitUnavailable},
		{"mixed", []error{auth401, down}, ExitFailure},
		{"one generic", []error{down, errors.New("bad file")}, ExitFailure},
		{"unknown cause", []error{down, nil}, ExitFailure},
		{"all panics", []error{crash.New("boom"), crash.New("boom")}, ExitInternal},
		// A bug in ifc is reported as one, whatever else failed.
		{"panic first", []error{crash.New("boom"), down}, ExitInternal},
		{"panic last", []error{auth401, errors.New("bad file"), fmt.Errorf("lint: %w", crash.New("boom"))}, ExitInternal},
	}
	for _, tt := range tests {
		if got := commonExitCode(tt.errs); got != tt.want {
			t.Errorf("%s: commonExitCode = %d, want %d", tt.name, got, tt.want)
		}
	}
}

// TestReadmeExitStatusTable keeps the README's exit-status table identical to
// exitStatuses, which ifc --help prints.
func TestReadmeExitStatusTable(t *testing.T) {
	f, err := os.Open("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var got []exitStatus
	inSection := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			inSection = line == "### Exit status"
			continue
		}
		if !inSection || !strings.HasPrefix(line, "| ") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), " | ")
		code, err := strconv.Atoi(cells[0])
		if err != nil || len(cells) != 3 {
			continue // header and separator rows
		}
		got = append(got, exitStatus{Code: code, Meaning: cells[1], Example: cells[2]})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != fmt.Sprint(exitStatuses) {
		t.Fatalf("README exit-status table differs from exitStatuses\nREADME: %v\ncode:   %v", got, exitStatuses)
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Join(strings.Fields(exitStatusStability), " "); !strings.Contains(string(readme), want) {
		t.Errorf("README does not state the stability promise:\n%s", want)
	}
}

func TestRootHelpListsExitStatuses(t *testing.T) {
	for _, s := range exitStatuses {
		line := fmt.Sprintf("%-4d %s: %s", s.Code, s.Meaning, s.Example)
		if !strings.Contains(rootCmd.Long, line) {
			t.Errorf("ifc --help is missing %q", line)
		}
	}
	if !strings.Contains(rootCmd.Long, exitStatusStability) {
		t.Error("ifc --help is missing the stability promise")
	}
}

// runExit runs ifc through execute, as main does, and returns the exit status
// and everything written to stderr.
func runExit(t *testing.T, args ...string) (code int, stderr string) {
	t.Helper()
	resetCommands(t, rootCmd)
	outFile, errFile := captureFile(t, "stdout"), captureFile(t, "stderr")
	origOut, origErr := os.Stdout, os.Stderr
	prevLogger := slog.Default()
	os.Stdout, os.Stderr = outFile, errFile
	defer func() {
		slog.SetDefault(prevLogger)
		os.Stdout, os.Stderr = origOut, origErr
	}()
	rootCmd.SetArgs(args)
	code = execute(t.Context(), rootCmd, errFile)
	return code, readCapture(t, errFile)
}

func wantStatus(t *testing.T, code int, stderr string, wantCode int, wantStderr ...string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("exit = %d, want %d; stderr:\n%s", code, wantCode, stderr)
	}
	for _, w := range wantStderr {
		if !strings.Contains(stderr, w) {
			t.Errorf("stderr is missing %q:\n%s", w, stderr)
		}
	}
}

// TestExitStatusEndToEnd runs real commands and checks the status and hint each
// kind of failure ends with.
func TestExitStatusEndToEnd(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		code, stderr := runExit(t, "--help")
		wantStatus(t, code, stderr, ExitOK)
	})
	t.Run("unknown flag", func(t *testing.T) {
		code, stderr := runExit(t, "push", "--bogus")
		wantStatus(t, code, stderr, ExitUsage, "unknown flag: --bogus", "Run 'ifc push --help' for usage.")
	})
	t.Run("unknown command", func(t *testing.T) {
		code, stderr := runExit(t, "bogus")
		wantStatus(t, code, stderr, ExitUsage, `unknown command "bogus"`, "Run 'ifc --help' for usage.")
	})
	t.Run("missing argument", func(t *testing.T) {
		code, stderr := runExit(t, "use")
		wantStatus(t, code, stderr, ExitUsage, "accepts 1 arg(s), received 0", "Run 'ifc use --help' for usage.")
	})
	t.Run("invalid flag combination", func(t *testing.T) {
		code, stderr := runExit(t, "lint", "--fail-on", "fatal")
		wantStatus(t, code, stderr, ExitUsage, "Run 'ifc lint --help' for usage.")
	})
	for _, args := range [][]string{{"--timeout", "-5s"}, {"--retries", "11"}} {
		t.Run("invalid "+args[0], func(t *testing.T) {
			code, stderr := runExit(t, append([]string{"status"}, args...)...)
			wantStatus(t, code, stderr, ExitUsage, "invalid "+args[0], "Run 'ifc status --help' for usage.")
		})
	}
	for _, env := range []string{internal.EnvTimeout, internal.EnvRetries} {
		t.Run("invalid "+env, func(t *testing.T) {
			t.Setenv(env, "soon")
			code, stderr := runExit(t, "status")
			wantStatus(t, code, stderr, ExitUsage, "invalid "+env)
		})
	}
	t.Run("not a project", func(t *testing.T) {
		t.Chdir(t.TempDir())
		code, stderr := runExit(t, "status")
		wantStatus(t, code, stderr, ExitFailure, "ifc.yaml")
		if lines := strings.Count(strings.TrimSpace(stderr), "\n") + 1; lines != 1 {
			t.Errorf("want the error alone, without a hint; stderr:\n%s", stderr)
		}
	})

	const ref = "ifc7.dev/i/interface-7/rest-api"
	hubProject := func(t *testing.T) *fakeHub {
		hub := newFakeHub()
		hub.addInterface(restID, "rest-api", restV1)
		startHub(t, hub)
		freshCheckout(t, "use: []\nown: []\n", map[string]string{})
		return hub
	}
	t.Run("token rejected", func(t *testing.T) {
		hubProject(t).rejectAll = true
		code, stderr := runExit(t, "use", ref)
		wantStatus(t, code, stderr, ExitAuth, "IFC_TOKEN was rejected", "Check that IFC_TOKEN is current")
	})
	t.Run("not logged in", func(t *testing.T) {
		hubProject(t)
		t.Setenv(internal.EnvToken, "")
		code, stderr := runExit(t, "use", ref)
		wantStatus(t, code, stderr, ExitAuth, "HTTP 401", "Run 'ifc login', or set IFC_TOKEN.")
	})
	t.Run("forbidden", func(t *testing.T) {
		hubProject(t) // the fake hub answers 403 for an interface it does not have
		code, stderr := runExit(t, "use", "ifc7.dev/i/interface-7/private-api")
		wantStatus(t, code, stderr, ExitAuth, "HTTP 403", "does not have permission")
	})
	t.Run("hub error", func(t *testing.T) {
		hubProject(t).statusAll = http.StatusServiceUnavailable
		code, stderr := runExit(t, "use", ref)
		wantStatus(t, code, stderr, ExitUnavailable, "HTTP 503", "is unavailable; check your network connection")
	})
	t.Run("rate limited", func(t *testing.T) {
		hubProject(t).statusAll = http.StatusTooManyRequests
		code, stderr := runExit(t, "use", ref)
		wantStatus(t, code, stderr, ExitUnavailable, "HTTP 429", "is limiting requests")
	})
	t.Run("hub unreachable", func(t *testing.T) {
		hubProject(t)
		closed := httptest.NewServer(http.NotFoundHandler())
		closed.Close()
		t.Setenv(internal.EnvHubURL, closed.URL)
		code, stderr := runExit(t, "use", ref)
		wantStatus(t, code, stderr, ExitUnavailable, "connection refused", "The hub at "+closed.URL)
	})
}

// addPanicCommand adds a hidden command that panics, with a local --verbose flag.
func addPanicCommand(t *testing.T) {
	t.Helper()
	c := &cobra.Command{
		Use:    "test-panic",
		Hidden: true,
		RunE: func(*cobra.Command, []string) error {
			var m map[string]int
			m["x"] = 1 //nolint:staticcheck // deliberate nil map write, to panic
			return nil
		},
	}
	c.Flags().Bool("verbose", false, "")
	prepareCommand(c)
	rootCmd.AddCommand(c)
	t.Cleanup(func() { rootCmd.RemoveCommand(c) })
}

// A panic must exit 6, not Go's default 2, which means "incorrect usage".
func TestExitStatusPanic(t *testing.T) {
	addPanicCommand(t)

	code, stderr := runExit(t, "test-panic")
	wantStatus(t, code, stderr, ExitInternal,
		"Error: internal error: assignment to entry in nil map",
		"This is a bug in ifc. Please report it at "+reportIssueURL,
		"Run the command again with --verbose to include the stack trace.")
	if strings.Contains(stderr, "goroutine ") {
		t.Errorf("stack trace printed without --verbose:\n%s", stderr)
	}

	code, stderr = runExit(t, "test-panic", "--verbose")
	wantStatus(t, code, stderr, ExitInternal, "internal error", "goroutine ", "TestExitStatusPanic")
	if strings.Contains(stderr, "Run the command again with --verbose") {
		t.Errorf("suggests --verbose when it was given:\n%s", stderr)
	}
}

// When one interface crashes a plugin and another fails for its own reason, lint
// still reports the crash as a bug in ifc.
func TestMixedFailuresReportThePanic(t *testing.T) {
	errs := []error{httperr.Status(503), crash.New("boom")}
	err := &ExitError{
		Code: commonExitCode(errs),
		Err:  &summaryError{msg: "lint failed for a.yaml, b.yaml", errs: errs},
	}
	var stderr strings.Builder
	code := exitCode(err)
	reportError(&stderr, nil, err, code)
	wantStatus(t, code, stderr.String(), ExitInternal, "lint failed for a.yaml, b.yaml", "This is a bug in ifc.")
}

func TestLintExitStatusFollowsCause(t *testing.T) {
	hub := govHub(t)
	hub.policyStatus[restID] = http.StatusServiceUnavailable
	_, _, err := runIfc(t, "lint", "--hub", "rest-api")
	wantExit(t, err, ExitUnavailable)
	var se *httperr.StatusError
	if !errors.As(err, &se) || se.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("err = %v, want the HTTP 503 to stay reachable for the hint", err)
	}
}

// Only a wrong reference is reported as one. Any other failure of the hub lookup
// names its own cause, so nobody looks for a typo during an outage.
func TestUseReportsTheCause(t *testing.T) {
	const pathRef = "ifc7.dev/i/interface-7/rest-api"
	for name, tt := range map[string]struct {
		status      int  // the hub's answer to every request
		unreachable bool // nothing listens at IFC_HUB_URL
		ref         string
		wantCode    int
		wantStderr  string
		wantInvalid bool
	}{
		"unreachable":           {unreachable: true, ref: pathRef, wantCode: ExitUnavailable, wantStderr: "error fetching interface " + pathRef + ": Get "},
		"unreachable, id":       {unreachable: true, ref: restID, wantCode: ExitUnavailable, wantStderr: "error fetching interface " + restID + ": Get "},
		"401":                   {status: 401, ref: pathRef, wantCode: ExitAuth, wantStderr: "IFC_TOKEN was rejected by the hub (HTTP 401)"},
		"403":                   {status: 403, ref: pathRef, wantCode: ExitAuth, wantStderr: "HTTP 403"},
		"429":                   {status: 429, ref: pathRef, wantCode: ExitUnavailable, wantStderr: "HTTP 429"},
		"503":                   {status: 503, ref: pathRef, wantCode: ExitUnavailable, wantStderr: "HTTP 503"},
		"503, id":               {status: 503, ref: restID, wantCode: ExitUnavailable, wantStderr: "HTTP 503"},
		"404 is a wrong ref":    {status: 404, ref: pathRef, wantCode: ExitFailure, wantStderr: "HTTP 404", wantInvalid: true},
		"bad format, wrong ref": {status: 503, ref: "invalid", wantCode: ExitFailure, wantStderr: "error resolving ref invalid", wantInvalid: true},
	} {
		t.Run(name, func(t *testing.T) {
			hub := newFakeHub()
			hub.statusAll = tt.status
			startHub(t, hub)
			if tt.unreachable {
				srv := httptest.NewServer(http.NotFoundHandler())
				srv.Close()
				t.Setenv(internal.EnvHubURL, srv.URL)
			}
			freshCheckout(t, "use: []\n", map[string]string{})

			code, stderr := runExit(t, "use", tt.ref)
			wantStatus(t, code, stderr, tt.wantCode, tt.wantStderr)
			if got := strings.Contains(stderr, "invalid reference"); got != tt.wantInvalid {
				t.Errorf("says \"invalid reference\" = %v, want %v:\n%s", got, tt.wantInvalid, stderr)
			}
		})
	}
}
