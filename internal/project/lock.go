package project

import (
	"errors"
	"path/filepath"

	"github.com/ifc7/ifc/internal"
)

// ErrLocked is returned by Lock when another ifc process holds the project lock.
var ErrLocked = errors.New("another ifc command is running in this project (.ifc/lock); wait for it to finish and try again")

// lockPath is the advisory lock file shared by every ifc command that writes the project.
var lockPath = filepath.Join(internal.IfcFolder, "lock")
