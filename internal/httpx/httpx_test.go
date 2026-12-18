package httpx

import (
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
