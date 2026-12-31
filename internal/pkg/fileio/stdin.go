package fileio

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// StdinArg is the argument that means "read the document from standard input".
const StdinArg = "-"

// Stdin is where StdinArg reads from. Tests replace it.
var Stdin io.Reader = os.Stdin

// IsStdin reports whether path means standard input.
func IsStdin(path string) bool { return path == StdinArg }

// ReadInput reads a file, or standard input when path is "-".
// A file actually named "-" is reachable as "./-".
//
// Standard input can be read once, so a command must accept at most one "-"
// per run.
func ReadInput(path string) ([]byte, error) {
	if !IsStdin(path) {
		return os.ReadFile(path)
	}
	data, err := io.ReadAll(Stdin)
	if err != nil {
		return nil, fmt.Errorf("standard input: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("nothing on standard input")
	}
	return data, nil
}
