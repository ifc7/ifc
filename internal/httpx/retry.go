package httpx

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"syscall"
	"time"
)

const (
	// DefaultRetries is how many times a failed safe request is tried again.
	DefaultRetries = 3
	// baseDelay is the backoff range before the first retry; it doubles for each next one.
	baseDelay = 250 * time.Millisecond
	// maxDelay caps every wait between tries, including one the hub asks for.
	maxDelay = 10 * time.Second
)

// Test hooks: how to wait between tries, and how to pick a random delay in [0, n).
var (
	sleep = func(ctx context.Context, d time.Duration) error {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
	jitter = rand.Int64N
)

// retryTransport tries a safe request again when the hub is briefly unavailable:
// HTTP 429, 500, 502, 503 or 504, or a dropped or refused connection. Requests that
// change something (POST, PUT, PATCH, DELETE) are sent once, because a retry could
// apply the change twice.
type retryTransport struct {
	next    http.RoundTripper
	retries int
}

func newRetryTransport(next http.RoundTripper, retries int) http.RoundTripper {
	return &retryTransport{next: next, retries: retries}
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !safeToRetry(req) {
		return t.next.RoundTrip(req)
	}
	for try := 0; ; try++ {
		rsp, err := t.next.RoundTrip(req)
		if try == t.retries || !worthRetrying(req.Context(), rsp, err) {
			return rsp, err
		}
		wait := backoff(try)
		if rsp != nil {
			if d, ok := retryAfter(rsp.Header.Get("Retry-After")); ok {
				wait = d
			}
			// Read the rest of the body so the connection can be reused.
			_, _ = io.Copy(io.Discard, io.LimitReader(rsp.Body, 64<<10))
			_ = rsp.Body.Close()
		}
		if err := sleep(req.Context(), wait); err != nil {
			return nil, err
		}
	}
}

// safeToRetry reports whether sending req again cannot change anything on the hub.
func safeToRetry(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return req.Body == nil || req.Body == http.NoBody
	}
	return false
}

func worthRetrying(ctx context.Context, rsp *http.Response, err error) bool {
	if ctx.Err() != nil {
		return false // the command was cancelled or ran out of time
	}
	if err != nil {
		return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
			errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
	}
	switch rsp.StatusCode {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// backoff is the wait before retry number try+1: a random time below 250ms × 2^try,
// at most 10s ("full jitter", so many CI jobs don't retry in step).
func backoff(try int) time.Duration {
	limit := maxDelay
	if try < 10 {
		limit = min(maxDelay, baseDelay<<try)
	}
	return time.Duration(jitter(int64(limit)))
}

// retryAfter parses a Retry-After header: seconds or an HTTP date, capped at maxDelay.
func retryAfter(v string) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return min(time.Duration(secs)*time.Second, maxDelay), true
	}
	if at, err := http.ParseTime(v); err == nil {
		return min(max(time.Until(at), 0), maxDelay), true
	}
	return 0, false
}
