package commands

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestInterruptedError(t *testing.T) {
	cmdErr := errors.New("Get \"https://hub\": context canceled")

	ctx, cancel := context.WithCancel(t.Context())
	if got := interruptedError(ctx, cmdErr); got != cmdErr {
		t.Fatalf("not interrupted: got %v, want the command's error", got)
	}
	if got := interruptedError(ctx, nil); got != nil {
		t.Fatalf("no error and no signal: got %v", got)
	}
	cancel()
	got := interruptedError(ctx, cmdErr)
	if exitCode(got) != 130 || got.Error() != "interrupted" {
		t.Fatalf("interrupted: got %v with code %d", got, exitCode(got))
	}
	saveErr := fmt.Errorf("error pushing interfaces: %w (also failed: %w)", cmdErr, &saveError{err: errors.New("disk full")})
	got = interruptedError(ctx, saveErr)
	if want := "interrupted; also failed to write project changes: disk full"; exitCode(got) != 130 || got.Error() != want {
		t.Fatalf("interrupted and not saved: got %q with code %d, want %q", got, exitCode(got), want)
	}
	if got := interruptedError(ctx, nil); got != nil {
		t.Fatalf("a command that finished despite the signal should succeed, got %v", got)
	}
}
