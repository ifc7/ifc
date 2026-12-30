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

	"github.com/ifc7/ifc/internal"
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

// Ctrl-C does not hide that the project files could not be saved: push may already
// have changed the hub, so the user must know the local files are out of date.
func TestInterrupt_PushReportsFailedSave(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	hub := newFakeHub()
	hub.addInterface(restID, "rest-api", restV1)
	startHub(t, hub)
	freshCheckout(t, restOnlyYAML, map[string]string{"api/v0.yaml": restV2})
	for _, args := range [][]string{{"fetch", "--owned"}, {"commit", "--notes", "v2"}} {
		if _, stderr, err := runIfc(t, append(args, "--non-interactive")...); err != nil {
			t.Fatalf("%s: %v\n%s", args[0], err, stderr)
		}
	}
	hits := startHangingHub(t) // from here on the hub never answers

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperIfc$")
	cmd.Env = append(os.Environ(), "IFC_HELPER_ARGS=push --non-interactive")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
	defer kill.Stop()
	for deadline := time.Now().Add(9 * time.Second); hits.Load() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("ifc never reached the hub\nstderr: %s", stderr.String())
		}
	}
	// push holds its lock and waits for the hub, so only the save is left to fail.
	if err := os.Chmod(internal.IfcFolder, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(internal.IfcFolder, 0o755) })
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if got := cmd.ProcessState.ExitCode(); got != 130 {
		t.Errorf("exit = %d, want 130", got)
	}
	for _, want := range []string{"interrupted", "failed to write project changes", "permission denied"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr is missing %q:\n%s", want, stderr.String())
		}
	}
	if strings.Contains(stderr.String(), "context canceled") {
		t.Errorf("stderr shows the canceled request, which is only noise:\n%s", stderr.String())
	}
}
