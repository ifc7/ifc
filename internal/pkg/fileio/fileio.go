// Package fileio provides convenient functions for reading and writing files and directories to a filesystem
// They may not be the most efficient implementations but the focus is on ease of use
package fileio

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// WriteFile writes the given data to a file at the given path. It creates the file if it does not exist, and overwrites it if it does.
// If directories in the file path do not exist, they are created.
//
// The write is atomic: data goes to a temporary file in the same directory, which is
// flushed to disk and then renamed over filePath. A crash or a failed write leaves
// either the old file or the new one, never a partly written file. An existing
// file keeps its permissions; a new one is created with 0644.
func WriteFile(data []byte, filePath string) error {
	fmt.Fprintln(os.Stderr, "Writing file to", filePath)
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0777); err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if info, err := os.Stat(filePath); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(filePath)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		return err
	}
	committed = true
	return nil
}

// ReadFile reads the file at the given path into memory and returns its contents as a byte slice.
// If the file does not exist, an error is returned.
func ReadFile(filePath string) ([]byte, error) {
	fo, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = fo.Close()
	}()
	stat, err := fo.Stat()
	if err != nil {
		return nil, err
	}
	fb := make([]byte, stat.Size())
	_, err = bufio.NewReader(fo).Read(fb)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return fb, err
}

// DirExists checks if a path exists and is a directory.
func DirExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false // Path does not exist
		}
		// Handle other potential errors like permission issues
		fmt.Fprintf(os.Stderr, "Error during os.Stat for path %s: %v\n", path, err)
		return false
	}
	return info.IsDir() // Returns true if it is a directory
}

// FileExists checks if a path exists and is a file.
func FileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false // Path does not exist
		}
		// Handle other potential errors like permission issues
		fmt.Fprintf(os.Stderr, "Error during os.Stat for path %s: %v\n", path, err)
	}
	return !info.IsDir()
}
