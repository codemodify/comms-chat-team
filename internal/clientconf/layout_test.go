package clientconf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// inHome gives the test a home of its own: the user's folders in it.
func inHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(Environment+"_TOKEN", "")
	return home
}

// This device's token, which versions before 2026-11-26 kept in the
// settings file, moves to its own file in the data folder once, only the
// user may read it; the settings keep everything else; Load reads it
// there; a second Load moves nothing.
func TestTheDevicesTokenMovesOutOfTheSettings(t *testing.T) {
	home := inHome(t)
	file := filepath.Join(home, ".config", Places, File)
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte(`{"server": "ws://127.0.0.1:1/clients", "token": "ct_secret", "web": "off"}`), 0o640)
	os.Chmod(file, 0o640)
	loaded, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Config.Token != "ct_secret" || loaded.Server != "ws://127.0.0.1:1/clients" || loaded.Web != "off" {
		t.Fatalf("token %q, server %q, web %q", loaded.Config.Token, loaded.Server, loaded.Web)
	}
	tokenFile := filepath.Join(home, ".data", Places, DeviceTokenFile)
	if loaded.DeviceTokenPath() != tokenFile {
		t.Fatalf("token at %s, want %s", loaded.DeviceTokenPath(), tokenFile)
	}
	if data, err := os.ReadFile(tokenFile); err != nil || strings.TrimSpace(string(data)) != "ct_secret" {
		t.Fatalf("%s: %q %v", tokenFile, data, err)
	}
	if st, _ := os.Stat(tokenFile); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("the token file's mode %v", st.Mode().Perm())
	}
	settings, _ := os.ReadFile(file)
	var kept map[string]any
	if json.Unmarshal(settings, &kept) != nil || kept["token"] != nil || kept["server"] != "ws://127.0.0.1:1/clients" || kept["web"] != "off" {
		t.Fatalf("the settings read %s", settings)
	}
	if st, _ := os.Stat(file); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Fatalf("the settings' mode %v, want 0640 kept", st.Mode().Perm())
	}
	if len(loaded.Moved) != 1 {
		t.Fatalf("moved %q", loaded.Moved)
	}
	again, err := Load("")
	if err != nil || again.Config.Token != "ct_secret" || len(again.Moved) != 0 {
		t.Fatalf("again: token %q, moved %q, %v", again.Config.Token, again.Moved, err)
	}
	// signed out: the file goes, the settings stay without a token
	if err := again.SaveDeviceToken(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tokenFile); !os.IsNotExist(err) {
		t.Fatal("the token file is still there")
	}
}

// A token file there already is never written over: the settings file's
// token stays in it, and is read from it.
func TestTheDevicesTokenFileIsNeverWrittenOver(t *testing.T) {
	home := inHome(t)
	file := filepath.Join(home, ".config", Places, File)
	tokenFile := filepath.Join(home, ".data", Places, DeviceTokenFile)
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.MkdirAll(filepath.Dir(tokenFile), 0o700)
	os.WriteFile(file, []byte(`{"token": "ct_inline"}`), 0o600)
	os.WriteFile(tokenFile, []byte("ct_kept\n"), 0o600)
	loaded, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(tokenFile); string(data) != "ct_kept\n" {
		t.Fatalf("the token file reads %q", data)
	}
	if settings, _ := os.ReadFile(file); !strings.Contains(string(settings), "ct_inline") {
		t.Fatalf("the settings read %s", settings)
	}
	if loaded.Config.Token != "ct_inline" || len(loaded.Moved) != 0 {
		t.Fatalf("token %q, moved %q", loaded.Config.Token, loaded.Moved)
	}
}
