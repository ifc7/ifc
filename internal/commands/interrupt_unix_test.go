//go:build unix

package commands

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestHelperIfc is not a test: TestInterrupt runs the test binary again with
// IFC_HELPER_ARGS set, and this function then runs ifc through Execute, exactly as
// main does, so the real signal handling and exit code are used.
func TestHelperIfc(t *testing.T) {
	args := os.Getenv("IFC_HELPER_ARGS")
	if args == "" {
		t.Skip("helper process for TestInterrupt")
	}
	rootCmd.SetArgs(strings.Fields(args))
	Execute()
	os.Exit(0)
}

// Rule 4: Ctrl-C (SIGINT) or SIGTERM stops a command cleanly with exit code 130.
func TestInterrupt(t *testing.T) {
	for name, sig := range map[string]syscall.Signal{"SIGINT": syscall.SIGINT, "SIGTERM": syscall.SIGTERM} {
		t.Run(name, func(t *testing.T) {
			hits := startHangingHub(t)
			freshCheckout(t, useOnlyYAML, map[string]string{})

			cmd := exec.Command(os.Args[0], "-test.run=^TestHelperIfc$")
			cmd.Env = append(os.Environ(), "IFC_HELPER_ARGS=fetch --non-interactive")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(10 * time.Second)
			for hits.Load() == 0 {
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					t.Fatal("ifc never reached the hub")
				}
				time.Sleep(10 * time.Millisecond)
			}

			start := time.Now()
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			var err error
			select {
			case err = <-done:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("ifc did not stop within 5s of %s", name)
			}

			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 130 {
				t.Fatalf("exit = %v, want code 130\nstderr: %s", err, stderr.String())
			}
			if !strings.Contains(stderr.String(), "interrupted") {
				t.Fatalf("stderr does not say interrupted:\n%s", stderr.String())
			}
			if time.Since(start) > 2*time.Second {
				t.Fatalf("stopping took %v", time.Since(start))
			}
			got, readErr := os.ReadFile("ifc.yaml")
			if readErr != nil || string(got) != useOnlyYAML {
				t.Fatalf("ifc.yaml changed: %q, %v", got, readErr)
			}
		})
	}
}
