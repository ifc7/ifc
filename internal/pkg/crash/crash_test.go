package crash

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestRecover(t *testing.T) {
	run := func() (err error) {
		defer Recover(&err)
		panic("boom")
	}
	err := run()
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a *PanicError", err)
	}
	if pe.Value != "boom" || err.Error() != "internal error: boom" {
		t.Fatalf("err = %q, value = %v", err, pe.Value)
	}
	if !strings.Contains(string(pe.Stack), "TestRecover") {
		t.Fatalf("stack does not name the panicking function:\n%s", pe.Stack)
	}
}

func TestRecover_NoPanic(t *testing.T) {
	want := errors.New("plain")
	run := func() (err error) {
		defer Recover(&err)
		return want
	}
	if err := run(); err != want {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestGuard(t *testing.T) {
	ch := make(chan error, 1)
	go func() {
		ch <- Guard(func() error {
			var m map[string]int
			m["x"] = 1 //nolint:staticcheck // deliberate nil map write: a runtime error
			return nil
		})()
	}()
	err := <-ch
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a *PanicError", err)
	}
	// A runtime error stays reachable through Unwrap.
	var re runtime.Error
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want it to unwrap to a runtime.Error", err)
	}
}
