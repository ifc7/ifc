// Package httpx builds the HTTP client every hub call uses, so no network call can
// hang a command forever.
package httpx

import (
	"net"
	"net/http"
	"time"
)

// RequestTimeout bounds how long one request waits for the hub: to connect, to finish
// the TLS handshake, and for the response headers to arrive. Tests lower it.
var RequestTimeout = 30 * time.Second

// Retries is how many times NewClient's clients retry a failed safe request.
// The root command sets it from --retries / IFC_RETRIES.
var Retries = DefaultRetries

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
	return &http.Client{Transport: newRetryTransport(tr, Retries)}
}
