package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
)

// What the window remembers is state: an earlier version's file in the
// settings folder moves to the data folder once.
func TestTheWindowsStateMovesToTheDataFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	old := filepath.Join(home, ".config", clientconf.Places, stateFileName)
	os.MkdirAll(filepath.Dir(old), 0o700)
	os.WriteFile(old, []byte(`{"pane":"search"}`), 0o600)
	path, err := StateFile()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".data", clientconf.Places, stateFileName); path != want {
		t.Fatalf("%s, want %s", path, want)
	}
	if data, _ := os.ReadFile(path); string(data) != `{"pane":"search"}` {
		t.Fatalf("%q", data)
	}
	if _, err := os.Lstat(old); !os.IsNotExist(err) {
		t.Fatal("the old file is still there")
	}
}
