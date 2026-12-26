package commands

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/ifc7/ifc/internal"
)

// flakyHub answers with 503 where fail says so and passes every other request to hub.
// It counts requests by "METHOD path".
type flakyHub struct {
	hub  *fakeHub
	fail func(r *http.Request, nth int) bool // nth counts requests with this method and path, from 1

	mu   sync.Mutex
	hits map[string]int
}

func (f *flakyHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.Method + " " + r.URL.Path
	f.mu.Lock()
	if f.hits == nil {
		f.hits = map[string]int{}
	}
	f.hits[key]++
	nth := f.hits[key]
	f.mu.Unlock()
	if f.fail(r, nth) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "try again"})
		return
	}
	f.hub.ServeHTTP(w, r)
}

func (f *flakyHub) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[key]
}

const restOnlyYAML = `use: []
own:
    - name: rest-api
      ref: ifc7.dev/i/interface-7/rest-api
      path: api/v0.yaml
`

const restLocator = "GET /i/interface-7/rest-api"

// Rule 3: a GET that gets 503 twice succeeds on the third try.
func TestFetch_RetriesOn503(t *testing.T) {
	hub := newFakeHub()
	hub.addInterface(restID, "rest-api", restV1)
	flaky := &flakyHub{hub: hub, fail: func(r *http.Request, nth int) bool {
		return r.Method+" "+r.URL.Path == restLocator && nth <= 2
	}}
	startHubHandler(t, flaky)
	freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV1})

	if _, stderr, err := runIfc(t, "fetch", "--owned", "--non-interactive"); err != nil {
		t.Fatalf("fetch: %v\n%s", err, stderr)
	}
	if got := flaky.count(restLocator); got != 3 {
		t.Fatalf("hub saw %d tries, want 3", got)
	}
}

// Rule 3: creating a revision is sent once, even when the hub answers 503.
func TestPush_NoRetryOnPOST(t *testing.T) {
	hub := newFakeHub()
	hub.addInterface(restID, "rest-api", restV1)
	flaky := &flakyHub{hub: hub, fail: func(r *http.Request, _ int) bool { return r.Method == http.MethodPost }}
	startHubHandler(t, flaky)
	freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV2})

	if _, stderr, err := runIfc(t, "fetch", "--owned", "--non-interactive"); err != nil {
		t.Fatalf("fetch: %v\n%s", err, stderr)
	}
	if _, stderr, err := runIfc(t, "commit", "--non-interactive", "--notes", "n"); err != nil {
		t.Fatalf("commit: %v\n%s", err, stderr)
	}
	stdout, _, _ := runIfc(t, "push", "--non-interactive", "--json")

	posts := flaky.count("POST /api/v0/interfaces/" + restID + "/revisions")
	if posts != 1 {
		t.Fatalf("revision POST sent %d times, want 1", posts)
	}
	if report := decodePushReport(t, stdout); report.Interfaces[0].Status == "pushed" {
		t.Fatalf("push reported success after a 503: %+v", report)
	}
}

// Rule 3: --retries 0 / IFC_RETRIES=0 turn retries off.
func TestRetries_Zero(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		args []string
	}{
		"flag":             {args: []string{"--retries", "0"}},
		"env":              {env: "0"},
		"flag wins on env": {env: "5", args: []string{"--retries", "0"}},
	} {
		t.Run(name, func(t *testing.T) {
			hub := newFakeHub()
			hub.addInterface(restID, "rest-api", restV1)
			flaky := &flakyHub{hub: hub, fail: func(*http.Request, int) bool { return true }}
			startHubHandler(t, flaky)
			t.Setenv(internal.EnvRetries, tc.env)
			freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV1})

			_, _, err := runIfc(t, append([]string{"fetch", "--owned", "--non-interactive"}, tc.args...)...)
			if err == nil {
				t.Fatal("fetch succeeded against a hub that always answers 503")
			}
			if got := flaky.count(restLocator); got != 1 {
				t.Fatalf("hub saw %d tries, want 1", got)
			}
		})
	}
}

func TestRetries_InvalidValue(t *testing.T) {
	for name, tc := range map[string]struct {
		env    string
		args   []string
		expErr []string
	}{
		"flag":          {args: []string{"--retries", "many"}, expErr: []string{"many", "retries"}},
		"negative flag": {args: []string{"--retries", "-1"}, expErr: []string{"-1", "retries"}},
		"env":           {env: "many", expErr: []string{"many", internal.EnvRetries}},
		"negative env":  {env: "-2", expErr: []string{"-2", internal.EnvRetries}},
	} {
		t.Run(name, func(t *testing.T) {
			hits := startHangingHub(t)
			t.Setenv(internal.EnvRetries, tc.env)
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
				t.Fatal("the hub was called despite a bad retry count")
			}
		})
	}
}

func TestResolveRetries(t *testing.T) {
	for name, tc := range map[string]struct {
		flagSet bool
		flag    int
		env     string
		exp     int
		expErr  bool
	}{
		"nothing set":   {exp: 3},
		"env":           {env: "5", exp: 5},
		"env spaces":    {env: " 5 ", exp: 5},
		"env zero":      {env: "0", exp: 0},
		"flag":          {flagSet: true, flag: 1, exp: 1},
		"flag wins":     {flagSet: true, flag: 1, env: "5", exp: 1},
		"bad env":       {env: "many", expErr: true},
		"negative env":  {env: "-1", expErr: true},
		"negative flag": {flagSet: true, flag: -1, expErr: true},
		"too many":      {env: "11", expErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolveRetries(tc.flagSet, tc.flag, tc.env)
			if (err != nil) != tc.expErr {
				t.Fatalf("err = %v, want error %v", err, tc.expErr)
			}
			if err == nil && got != tc.exp {
				t.Fatalf("got %d, want %d", got, tc.exp)
			}
		})
	}
}
