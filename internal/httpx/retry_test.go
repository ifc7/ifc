package httpx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

// step is one scripted answer from the fake transport: a status, or an error.
type step struct {
	status     int
	retryAfter string
	err        error
}

// scripted is a RoundTripper that answers with steps in order and repeats the last.
type scripted struct {
	steps  []step
	calls  int
	bodies []*trackedBody
}

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

func (s *scripted) RoundTrip(req *http.Request) (*http.Response, error) {
	st := s.steps[min(s.calls, len(s.steps)-1)]
	s.calls++
	if st.err != nil {
		return nil, st.err
	}
	body := &trackedBody{Reader: strings.NewReader("body")}
	s.bodies = append(s.bodies, body)
	h := http.Header{}
	if st.retryAfter != "" {
		h.Set("Retry-After", st.retryAfter)
	}
	return &http.Response{StatusCode: st.status, Header: h, Body: body, Request: req}, nil
}

// recordWaits replaces the wait between tries with one that records its length and
// returns at once, and makes the jitter pick the largest delay.
func recordWaits(t *testing.T) *[]time.Duration {
	t.Helper()
	var waits []time.Duration
	origSleep, origJitter := sleep, jitter
	sleep = func(ctx context.Context, d time.Duration) error {
		waits = append(waits, d)
		return ctx.Err()
	}
	jitter = func(n int64) int64 { return n - 1 }
	t.Cleanup(func() { sleep, jitter = origSleep, origJitter })
	return &waits
}

func do(t *testing.T, rt http.RoundTripper, method string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, "https://hub.example/api", nil)
	if err != nil {
		t.Fatal(err)
	}
	return rt.RoundTrip(req)
}

func TestRetry_GetSucceedsAfter503s(t *testing.T) {
	waits := recordWaits(t)
	next := &scripted{steps: []step{{status: 503}, {status: 503}, {status: 200}}}

	rsp, err := do(t, newRetryTransport(next, 3), http.MethodGet)

	if err != nil || rsp.StatusCode != 200 {
		t.Fatalf("got %v, %v; want 200", rsp, err)
	}
	if next.calls != 3 {
		t.Fatalf("calls = %d, want 3", next.calls)
	}
	if len(*waits) != 2 {
		t.Fatalf("waits = %v, want 2", *waits)
	}
	for i, b := range next.bodies[:2] {
		if !b.closed {
			t.Fatalf("discarded response %d was not closed", i)
		}
	}
}

func TestRetry_GivesUpAfterRetries(t *testing.T) {
	recordWaits(t)
	next := &scripted{steps: []step{{status: 503}}}

	rsp, err := do(t, newRetryTransport(next, 3), http.MethodGet)

	if err != nil || rsp.StatusCode != 503 {
		t.Fatalf("got %v, %v; want the last 503", rsp, err)
	}
	if next.calls != 4 {
		t.Fatalf("calls = %d, want 1 try + 3 retries", next.calls)
	}
}

func TestRetry_WhatIsRetried(t *testing.T) {
	for name, tc := range map[string]struct {
		method string
		step   step
		calls  int
	}{
		"GET 429":                   {http.MethodGet, step{status: 429}, 4},
		"GET 500":                   {http.MethodGet, step{status: 500}, 4},
		"GET 502":                   {http.MethodGet, step{status: 502}, 4},
		"GET 504":                   {http.MethodGet, step{status: 504}, 4},
		"HEAD 503":                  {http.MethodHead, step{status: 503}, 4},
		"GET connection reset":      {http.MethodGet, step{err: syscall.ECONNRESET}, 4},
		"GET connection refused":    {http.MethodGet, step{err: syscall.ECONNREFUSED}, 4},
		"GET unexpected EOF":        {http.MethodGet, step{err: io.ErrUnexpectedEOF}, 4},
		"GET 404":                   {http.MethodGet, step{status: 404}, 1},
		"GET 401":                   {http.MethodGet, step{status: 401}, 1},
		"GET 501":                   {http.MethodGet, step{status: 501}, 1},
		"GET deadline":              {http.MethodGet, step{err: context.DeadlineExceeded}, 1},
		"GET other error":           {http.MethodGet, step{err: errors.New("tls: bad certificate")}, 1},
		"POST 503":                  {http.MethodPost, step{status: 503}, 1},
		"POST connection reset":     {http.MethodPost, step{err: syscall.ECONNRESET}, 1},
		"PUT 503":                   {http.MethodPut, step{status: 503}, 1},
		"DELETE 503":                {http.MethodDelete, step{status: 503}, 1},
		"PATCH 429 with RetryAfter": {http.MethodPatch, step{status: 429, retryAfter: "1"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			recordWaits(t)
			next := &scripted{steps: []step{tc.step}}
			rsp, _ := do(t, newRetryTransport(next, 3), tc.method)
			if rsp != nil {
				_ = rsp.Body.Close()
			}
			if next.calls != tc.calls {
				t.Fatalf("calls = %d, want %d", next.calls, tc.calls)
			}
		})
	}
}

func TestRetry_ZeroRetriesTriesOnce(t *testing.T) {
	recordWaits(t)
	next := &scripted{steps: []step{{status: 503}}}
	rsp, _ := do(t, newRetryTransport(next, 0), http.MethodGet)
	_ = rsp.Body.Close()
	if next.calls != 1 {
		t.Fatalf("calls = %d, want 1", next.calls)
	}
}

func TestRetry_Backoff(t *testing.T) {
	waits := recordWaits(t)
	next := &scripted{steps: []step{{status: 503}}}
	rsp, _ := do(t, newRetryTransport(next, 8), http.MethodGet)
	_ = rsp.Body.Close()

	// jitter picks the top of each range: 250ms, 500ms, 1s, 2s, 4s, 8s, then the 10s cap.
	want := []time.Duration{
		250*time.Millisecond - 1, 500*time.Millisecond - 1, time.Second - 1, 2*time.Second - 1,
		4*time.Second - 1, 8*time.Second - 1, 10*time.Second - 1, 10*time.Second - 1,
	}
	if len(*waits) != len(want) {
		t.Fatalf("waits = %v", *waits)
	}
	for i := range want {
		if (*waits)[i] != want[i] {
			t.Fatalf("wait %d = %v, want %v (all: %v)", i, (*waits)[i], want[i], *waits)
		}
	}
}

func TestRetry_HonorsRetryAfter(t *testing.T) {
	for name, tc := range map[string]struct {
		header string
		want   time.Duration
		approx bool
	}{
		"seconds":            {header: "2", want: 2 * time.Second},
		"capped":             {header: "3600", want: 10 * time.Second},
		"http date":          {header: time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat), want: 3 * time.Second, approx: true},
		"date in the past":   {header: "Wed, 21 Oct 2015 07:28:00 GMT", want: 0},
		"garbage → backoff":  {header: "soon", want: 250*time.Millisecond - 1},
		"negative → backoff": {header: "-5", want: 250*time.Millisecond - 1},
	} {
		t.Run(name, func(t *testing.T) {
			waits := recordWaits(t)
			next := &scripted{steps: []step{{status: 429, retryAfter: tc.header}, {status: 200}}}
			rsp, err := do(t, newRetryTransport(next, 3), http.MethodGet)
			if err != nil || rsp.StatusCode != 200 {
				t.Fatalf("got %v, %v", rsp, err)
			}
			if len(*waits) != 1 {
				t.Fatalf("waits = %v", *waits)
			}
			got := (*waits)[0]
			if tc.approx {
				if got < tc.want-1500*time.Millisecond || got > tc.want {
					t.Fatalf("wait = %v, want about %v", got, tc.want)
				}
			} else if got != tc.want {
				t.Fatalf("wait = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRetry_CancelStopsTheWait(t *testing.T) {
	next := &scripted{steps: []step{{status: 503, retryAfter: "8"}}}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://hub.example/api", nil)

	start := time.Now()
	_, err := newRetryTransport(next, 3).RoundTrip(req)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("cancel did not stop the 8s wait (took %v)", time.Since(start))
	}
	if next.calls != 1 || !next.bodies[0].closed {
		t.Fatalf("calls = %d, body closed = %v", next.calls, next.bodies[0].closed)
	}
}
