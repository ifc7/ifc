package fileio

import (
	"os"
	"path/filepath"
	"testing"
)

// writeOld creates dir/ifc.yaml containing "old" with the given mode.
func writeOld(t *testing.T, mode os.FileMode) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, "ifc.yaml")
	if err := os.WriteFile(path, []byte("old"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // undo umask
		t.Fatal(err)
	}
	return dir, path
}

// A file edited in place is empty for a moment, so a crash can leave it truncated.
// A hard link to the old file shows whether WriteFile replaced it or edited it.
func TestWriteFile_ReplacesInsteadOfTruncating(t *testing.T) {
	dir, path := writeOld(t, 0o644)
	oldLink := filepath.Join(dir, "old-link")
	if err := os.Link(path, oldLink); err != nil {
		t.Skipf("hard links not supported: %v", err)
	}

	if err := WriteFile([]byte("new"), path); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Fatalf("path = %q, want %q", got, "new")
	}
	if got, _ := os.ReadFile(oldLink); string(got) != "old" {
		t.Fatalf("old file was edited in place: it now reads %q", got)
	}
}

func TestWriteFile_LeavesNoTempFiles(t *testing.T) {
	dir, path := writeOld(t, 0o644)
	if err := WriteFile([]byte("new"), path); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "ifc.yaml" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected only ifc.yaml in dir, got %v", names)
	}
}

func TestWriteFile_KeepsFileMode(t *testing.T) {
	_, path := writeOld(t, 0o600)
	if err := WriteFile([]byte("new"), path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %o, want 600", got)
	}
}

func TestWriteFile_NewFileIsWorldReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ifc.yaml")
	if err := WriteFile([]byte("new"), path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got&0o044 != 0o044 {
		t.Fatalf("mode = %o, want group and others to be able to read", got)
	}
}

// When the file can't be replaced, WriteFile must say so and leave the original alone.
func TestWriteFile_FailureKeepsOriginal(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir, path := writeOld(t, 0o644)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if err := WriteFile([]byte("new"), path); err == nil {
		t.Fatal("expected an error writing into a read-only directory")
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Fatalf("original changed to %q", got)
	}
}
