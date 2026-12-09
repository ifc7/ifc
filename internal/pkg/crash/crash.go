// Package crash turns panics into errors, so a bug ends the CLI with a clear
// "internal error" and exit status 1 instead of Go's default status 2, which
// ifc reserves for policy failures such as a blocked lint gate.
//
// A panic can only be recovered in the goroutine that raised it, so every
// goroutine that runs non-trivial code recovers with Guard or Recover.
package crash

import (
	"fmt"
	"runtime/debug"
)

// PanicError is a recovered panic.
type PanicError struct {
	// Value is the value passed to panic.
	Value any
	// Stack is the panicking goroutine's stack trace.
	Stack []byte
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("internal error: %v", e.Value)
}

// Unwrap returns the panic value when it is an error, such as a runtime error.
func (e *PanicError) Unwrap() error {
	if err, ok := e.Value.(error); ok {
		return err
	}
	return nil
}

// New returns a *PanicError for a value from recover, with the current stack.
// Call it in the deferred function that recovered.
func New(v any) *PanicError {
	return &PanicError{Value: v, Stack: debug.Stack()}
}

// Recover stores a *PanicError in *errp if the surrounding function panics.
// Use it directly in a defer statement:
//
//	func run() (err error) {
//		defer crash.Recover(&err)
//		...
//	}
func Recover(errp *error) {
	if v := recover(); v != nil {
		*errp = New(v)
	}
}

// Guard wraps fn so that a panic in it is returned as a *PanicError. Use it for
// functions run in their own goroutine, such as errgroup.Group.Go.
func Guard(fn func() error) func() error {
	return func() (err error) {
		defer Recover(&err)
		return fn()
	}
}
