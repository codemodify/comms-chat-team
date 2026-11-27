package layout

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A file moves once, its mode kept, the move told; a file at the new
// place is never written over, the old one left.
func TestMoveOnce(t *testing.T) {
	dir := t.TempDir()
	old, new := filepath.Join(dir, "config", "a.json"), filepath.Join(dir, "data", "a.json")
	os.MkdirAll(filepath.Dir(old), 0o700)
	os.WriteFile(old, []byte("1"), 0o640)
	os.Chmod(old, 0o640)
	line, err := MoveOnce(old, new)
	if err != nil || line == "" {
		t.Fatalf("%q %v", line, err)
	}
	if data, _ := os.ReadFile(new); string(data) != "1" {
		t.Fatalf("%q", data)
	}
	if st, _ := os.Stat(new); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	if _, err := os.Lstat(old); !os.IsNotExist(err) {
		t.Fatal("the old file is still there")
	}
	os.WriteFile(old, []byte("2"), 0o600)
	if line, err := MoveOnce(old, new); err != nil || line != "" {
		t.Fatalf("%q %v", line, err)
	}
	if data, _ := os.ReadFile(new); string(data) != "1" {
		t.Fatalf("written over: %q", data)
	}
	if data, _ := os.ReadFile(old); string(data) != "2" {
		t.Fatalf("the old one: %q", data)
	}
	if line, err := MoveOnce(filepath.Join(dir, "none"), filepath.Join(dir, "other")); err != nil || line != "" {
		t.Fatalf("nothing to move: %q %v", line, err)
	}
}
