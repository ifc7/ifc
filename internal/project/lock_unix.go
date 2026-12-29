//go:build unix

package project

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/ifc7/ifc/internal"
)

// Lock takes an exclusive lock on .ifc/lock in the current directory, creating .ifc
// if needed. It fails fast with ErrLocked instead of waiting when another ifc
// process holds it. Call the returned function to release it. The operating system
// also releases the lock when the process exits, even if it is killed, so a crashed
// run never leaves the project locked.
func Lock() (unlock func(), err error) {
	if err := os.MkdirAll(internal.IfcFolder, 0755); err != nil {
		return nil, fmt.Errorf("error creating %s: %w", internal.IfcFolder, err)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return nil, fmt.Errorf("error opening %s: %w", lockPath, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("error locking %s: %w", lockPath, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
