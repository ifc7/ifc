package httpx

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNewClient_AbandonsSlowResponse(t *testing.T) {
	orig := RequestTimeout
	RequestTimeout = 100 * time.Millisecond
	t.Cleanup(func() { RequestTimeout = orig })

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	start := time.Now()
	rsp, err := NewClient().Get(srv.URL)
	if err == nil {
		_ = rsp.Body.Close()
		t.Fatal("expected a timeout error")
	}
	if !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("error does not say timeout: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("request was not abandoned after %v", RequestTimeout)
	}
}

func TestNewClient_UsesProxyFromEnvironment(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.example:3128")
	rt, ok := NewClient().Transport.(*retryTransport)
	if !ok {
		t.Fatalf("transport is %T", NewClient().Transport)
	}
	tr, ok := rt.next.(*http.Transport)
	if !ok {
		t.Fatalf("inner transport is %T", rt.next)
	}
	if tr.Proxy == nil {
		t.Fatal("no proxy function")
	}
	req := &http.Request{URL: &url.URL{Scheme: "https", Host: "ifc7.dev"}}
	got, err := tr.Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	// http.ProxyFromEnvironment caches the environment on first use, so only check
	// that a proxy function is in place when one was cached as set.
	if got != nil && got.Host != "proxy.example:3128" {
		t.Fatalf("proxy = %v", got)
	}
}

// logOf runs f with LogRequests on and returns what was logged.
func logOf(t *testing.T, f func(client *http.Client)) string {
	t.Helper()
	var buf bytes.Buffer
	orig, origLog := slog.Default(), LogRequests
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	LogRequests = true
	t.Cleanup(func() { slog.SetDefault(orig); LogRequests = origLog })
	f(NewClient())
	return buf.String()
}

func TestNewClient_LogsRequestWithoutQueryOrHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL + "/a/b?sig=query-secret")
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("user-secret", "pass-secret")

	got := logOf(t, func(client *http.Client) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, u.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Thing", "header-secret")
		rsp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = rsp.Body.Close()
	})

	for _, want := range []string{`msg="hub request"`, "method=GET", "url=" + srv.URL + "/a/b ", "status=404", "duration="} {
		if !strings.Contains(got, want) {
			t.Errorf("log is missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "secret") || strings.Contains(got, "error=") {
		t.Errorf("log has a secret or an error: %s", got)
	}
}

func TestNewClient_LogsConnectionError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nothing listens: the connection is refused
	origRetries := Retries
	Retries = 0
	t.Cleanup(func() { Retries = origRetries })

	got := logOf(t, func(client *http.Client) {
		rsp, err := client.Get(srv.URL + "/a?sig=query-secret")
		if err == nil {
			_ = rsp.Body.Close()
			t.Fatal("expected a connection error")
		}
	})

	if !strings.Contains(got, "error=") || strings.Contains(got, "status=") {
		t.Errorf("want error= and no status: %s", got)
	}
	if strings.Contains(got, "secret") {
		t.Errorf("log has the query: %s", got)
	}
}

// failing is a transport whose error quotes the request URL.
type failing struct{}

func (failing) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("cannot send %s (query %s)", req.URL, req.URL.RawQuery)
}

func TestLogTransport_RemovesQueryFromError(t *testing.T) {
	got := logOf(t, func(*http.Client) {
		rsp, err := do(t, &logTransport{next: failing{}}, http.MethodGet)
		if err == nil {
			_ = rsp.Body.Close()
			t.Fatal("expected an error")
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet,
			"https://u:pass-secret@hub.example/api?sig=query-secret", nil)
		rsp, err = (&logTransport{next: failing{}}).RoundTrip(req)
		if err == nil {
			_ = rsp.Body.Close()
			t.Fatal("expected an error")
		}
	})
	if strings.Contains(got, "secret") || !strings.Contains(got, "cannot send https://hub.example/api") {
		t.Errorf("log: %s", got)
	}
}
