package commands

import (
	"context"
	"strings"
	"testing"
)

// Rule 5: ifc login never starts the browser device flow when it cannot prompt.
func TestLogin_NonInteractive_FailsFast(t *testing.T) {
	for name, tc := range map[string]struct {
		args     []string
		ci       string
		terminal bool
		expErr   bool
	}{
		"--non-interactive":     {args: []string{"--non-interactive"}, terminal: true, expErr: true},
		"CI=true":               {ci: "true", terminal: true, expErr: true},
		"stdin is not terminal": {terminal: false, expErr: true},
		"interactive terminal":  {terminal: true, expErr: false},
	} {
		t.Run(name, func(t *testing.T) {
			startHub(t, newFakeHub())
			t.Setenv("CI", tc.ci)
			origTerm, origLogin := stdinIsTerminal, deviceLogin
			t.Cleanup(func() { stdinIsTerminal, deviceLogin = origTerm, origLogin })
			stdinIsTerminal = func() bool { return tc.terminal }
			calls := 0
			deviceLogin = func(context.Context) error { calls++; return nil }

			_, _, err := runIfc(t, append([]string{"login"}, tc.args...)...)

			if !tc.expErr {
				if err != nil || calls != 1 {
					t.Fatalf("interactive login: err = %v, device flow calls = %d", err, calls)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "set IFC_TOKEN") {
				t.Fatalf("expected an error pointing to IFC_TOKEN, got %v", err)
			}
			if calls != 0 {
				t.Fatal("the device flow started in non-interactive mode")
			}
		})
	}
}
