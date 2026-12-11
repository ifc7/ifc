//go:build unix

package project

import (
	"errors"
	"os"
	"testing"

	"github.com/ifc7/ifc/internal"
)

func TestLock(t *testing.T) {
	t.Run("second caller fails fast while the lock is held", func(t *testing.T) {
		t.Chdir(t.TempDir())

		unlock, err := Lock()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Lock(); !errors.Is(err, ErrLocked) {
			t.Fatalf("second Lock() error = %v, want ErrLocked", err)
		}
		unlock()

		unlock2, err := Lock()
		if err != nil {
			t.Fatalf("Lock() after release failed: %v", err)
		}
		unlock2()
	})

	t.Run("creates .ifc when it does not exist yet", func(t *testing.T) {
		t.Chdir(t.TempDir())

		unlock, err := Lock()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		if _, err := os.Stat(internal.IfcFolder); err != nil {
			t.Fatalf("expected %s to exist: %v", internal.IfcFolder, err)
		}
	})

	t.Run("error message tells the user what to do", func(t *testing.T) {
		t.Chdir(t.TempDir())

		unlock, err := Lock()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		_, err = Lock()
		const want = "another ifc command is running in this project (.ifc/lock); wait for it to finish and try again"
		if err == nil || err.Error() != want {
			t.Fatalf("error = %v, want %q", err, want)
		}
	})
}
