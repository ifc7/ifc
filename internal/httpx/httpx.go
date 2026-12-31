// Package httpx builds the HTTP client every hub call uses, so no network call can
// hang a command forever.
package httpx

import (
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RequestTimeout bounds how long one request waits for the hub: to connect, to finish
// the TLS handshake, and for the response headers to arrive. Tests lower it.
var RequestTimeout = 30 * time.Second

// Retries is how many times NewClient's clients retry a failed safe request.
// The root command sets it from --retries / IFC_RETRIES.
var Retries = DefaultRetries

// LogRequests makes NewClient's clients log every try of every request at debug level.
// The root command sets it from --debug / IFC_DEBUG.
var LogRequests bool

// NewClient returns an HTTP client for hub calls. It keeps http.DefaultTransport's
// settings, including proxies from HTTP_PROXY, HTTPS_PROXY and NO_PROXY, and gives up
// on a request that gets no answer within RequestTimeout. Safe requests that fail
// because the hub is briefly unavailable are tried again up to Retries times.
func NewClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	tr.DialContext = (&net.Dialer{Timeout: RequestTimeout, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = RequestTimeout
	tr.ResponseHeaderTimeout = RequestTimeout
	var next http.RoundTripper = tr
	if LogRequests {
		next = &logTransport{next: tr} // inside the retries, so each try is logged
	}
	return &http.Client{Transport: newRetryTransport(next, Retries)}
}

// logTransport logs each request: method, URL, status or error, and duration. It never
// logs headers, bodies or the query and user parts of the URL, which can hold secrets.
type logTransport struct {
	next http.RoundTripper
}

func (t *logTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	rsp, err := t.next.RoundTrip(req)
	safe := (&url.URL{Scheme: req.URL.Scheme, Host: req.URL.Host, Path: req.URL.Path, RawPath: req.URL.RawPath}).String()
	var result slog.Attr
	if err != nil {
		// An error may quote the URL it failed on.
		msg := strings.ReplaceAll(err.Error(), req.URL.String(), safe)
		if q := req.URL.RawQuery; q != "" {
			msg = strings.ReplaceAll(msg, q, "REDACTED")
		}
		result = slog.String("error", msg)
	} else {
		result = slog.Int("status", rsp.StatusCode)
	}
	slog.LogAttrs(req.Context(), slog.LevelDebug, "hub request",
		slog.String("method", req.Method), slog.String("url", safe), result,
		slog.Duration("duration", time.Since(start).Round(time.Millisecond)))
	return rsp, err
}
