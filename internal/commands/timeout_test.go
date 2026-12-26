package commands

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/httpx"
)

// useOnlyYAML tracks one remote interface, so fetch makes exactly one kind of hub call.
const useOnlyYAML = "use:\n    - ref: ifc7.dev/i/someone-else/private-api\nown: []\n"

// startHangingHub points IFC_HUB_URL at a hub that accepts every request and never
// answers it. It returns the number of requests the hub has received.
func startHangingHub(t *testing.T) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs first: unblock handlers so Close returns
	t.Setenv(internal.EnvHubURL, srv.URL)
	t.Setenv(internal.EnvToken, testToken)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("NO_COLOR", "1")
	return &hits
}

// setRequestTimeout lowers the per-request timeout for one test.
func setRequestTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	orig := httpx.RequestTimeout
	httpx.RequestTimeout = d
	t.Cleanup(func() { httpx.RequestTimeout = orig })
}

// Rule 1: every hub request has a time limit.
func TestFetch_HubHangs_TimesOut(t *testing.T) {
	setRequestTimeout(t, 200*time.Millisecond)
	hits := startHangingHub(t)
	freshCheckout(t, useOnlyYAML, map[string]string{})

	start := time.Now()
	_, _, err := runIfc(t, "fetch", "--non-interactive")
	elapsed := time.Since(start)

	if err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("fetch took %v; the request was not abandoned", elapsed)
	}
	if hits.Load() == 0 {
		t.Fatal("hub saw no request")
	}
}

// Rule 2: --timeout / IFC_TIMEOUT limit the whole command.
func TestTimeout_StopsSlowCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		args []string
	}{
		"flag":             {args: []string{"--timeout", "500ms"}},
		"env":              {env: "500ms"},
		"flag wins on env": {env: "1h", args: []string{"--timeout", "500ms"}},
	} {
		t.Run(name, func(t *testing.T) {
			startHangingHub(t) // the 30s per-request timeout must not be what stops it
			t.Setenv(internal.EnvTimeout, tc.env)
			freshCheckout(t, useOnlyYAML, map[string]string{})

			start := time.Now()
			_, _, err := runIfc(t, append([]string{"fetch", "--non-interactive"}, tc.args...)...)
			elapsed := time.Since(start)

			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected a deadline error, got %v", err)
			}
			if elapsed > 3*time.Second {
				t.Fatalf("fetch took %v with a 500ms timeout", elapsed)
			}
		})
	}
}

func TestTimeout_InvalidValue(t *testing.T) {
	for name, tc := range map[string]struct {
		env    string
		args   []string
		expErr []string
	}{
		"flag":     {args: []string{"--timeout", "soon"}, expErr: []string{"soon", "timeout"}},
		"env":      {env: "soon", expErr: []string{"soon", internal.EnvTimeout}},
		"negative": {env: "-5s", expErr: []string{"-5s", internal.EnvTimeout}},
	} {
		t.Run(name, func(t *testing.T) {
			hits := startHangingHub(t)
			t.Setenv(internal.EnvTimeout, tc.env)
			freshCheckout(t, useOnlyYAML, map[string]string{})

			_, _, err := runIfc(t, append([]string{"fetch", "--non-interactive"}, tc.args...)...)
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, want := range tc.expErr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not mention %q", err, want)
				}
			}
			if hits.Load() != 0 {
				t.Fatal("the hub was called despite a bad timeout")
			}
		})
	}
}

func TestResolveTimeout(t *testing.T) {
	for name, tc := range map[string]struct {
		flagSet bool
		flag    time.Duration
		env     string
		exp     time.Duration
		expErr  bool
	}{
		"nothing set":     {exp: 0},
		"env":             {env: "2m", exp: 2 * time.Minute},
		"env with spaces": {env: " 2m ", exp: 2 * time.Minute},
		"flag":            {flagSet: true, flag: time.Second, exp: time.Second},
		"flag wins":       {flagSet: true, flag: time.Second, env: "2m", exp: time.Second},
		"flag 0 wins":     {flagSet: true, flag: 0, env: "2m", exp: 0},
		"bad env":         {env: "soon", expErr: true},
		"negative env":    {env: "-1s", expErr: true},
		"negative flag":   {flagSet: true, flag: -time.Second, expErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolveTimeout(tc.flagSet, tc.flag, tc.env)
			if (err != nil) != tc.expErr {
				t.Fatalf("err = %v, want error %v", err, tc.expErr)
			}
			if err == nil && got != tc.exp {
				t.Fatalf("got %v, want %v", got, tc.exp)
			}
		})
	}
}
