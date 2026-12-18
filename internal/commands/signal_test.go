package commands

import (
	"context"
	"errors"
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
	if got := interruptedError(ctx, nil); got != nil {
		t.Fatalf("a command that finished despite the signal should succeed, got %v", got)
	}
}
