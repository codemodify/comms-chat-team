package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The look is a setting, apart from what the UI remembers: with a theme
// file, the theme goes there and not in the state file; a state file from
// before (its theme in it) still gives the start theme until one is kept.
func TestTheLookIsKeptApartFromTheState(t *testing.T) {
	dir := t.TempDir()
	state, theme := filepath.Join(dir, "data", "s.json"), filepath.Join(dir, "config", "t.json")
	os.MkdirAll(filepath.Dir(state), 0o700)
	os.WriteFile(state, []byte(`{"theme": "dark", "pane": "channels"}`), 0o600)
	if got := StartTheme(theme, state); got.Name != "dark" {
		t.Fatalf("an earlier state file's theme: %q", got.Name)
	}
	view := &TUI{}
	view.stateFile, view.themeFile, view.theme = state, theme, "dark"
	view.saveState()
	if data, _ := os.ReadFile(theme); !strings.Contains(string(data), `"theme": "dark"`) {
		t.Fatalf("the theme file reads %s", data)
	}
	if data, _ := os.ReadFile(state); strings.Contains(string(data), "theme") {
		t.Fatalf("the state file reads %s", data)
	}
	os.WriteFile(theme, []byte(`{"theme": "light"}`), 0o600)
	if got := StartTheme(theme, state); got.Name != "light" {
		t.Fatalf("the theme file's theme: %q", got.Name)
	}
}
