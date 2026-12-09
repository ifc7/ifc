package httperr

import (
	"fmt"
	"testing"
)

func TestStatusError(t *testing.T) {
	tests := []struct {
		code              int
		auth, unavailable bool
	}{
		{400, false, false},
		{401, true, false},
		{403, true, false},
		{404, false, false},
		{429, false, true},
		{500, false, true},
		{503, false, true},
	}
	for _, tt := range tests {
		err := fmt.Errorf("error fetching revisions: %w", Status(tt.code))
		if want := fmt.Sprintf("error fetching revisions: HTTP %d", tt.code); err.Error() != want {
			t.Errorf("message = %q, want %q", err, want)
		}
		se, ok := As(err)
		if !ok {
			t.Fatalf("As(%v) found no StatusError", err)
		}
		if se.StatusCode != tt.code || se.IsAuth() != tt.auth || se.IsUnavailable() != tt.unavailable {
			t.Errorf("HTTP %d: code=%d auth=%v unavailable=%v", tt.code, se.StatusCode, se.IsAuth(), se.IsUnavailable())
		}
	}
	if _, ok := As(fmt.Errorf("plain")); ok {
		t.Error("As found a StatusError in a plain error")
	}
}
