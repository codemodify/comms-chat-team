package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
	httpserver "goframework.io/networking-http-server"
	disk "goframework.io/vfs-source-disk"
)

// open's page is the user's alone, refreshes to the link, escaped, and
// replaces the one before.
func TestTheOpenPage(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "run")
	for _, link := range []string{"http://127.0.0.1:7482/?launch=first", `http://127.0.0.1:7482/?launch=a&b="<c>"`} {
		page, err := writeOpenPage(folder, link)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(page)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("the page: %v %v", info, err)
		}
		data, _ := os.ReadFile(page)
		escaped := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(link)
		if !strings.Contains(string(data), `content="0;url=`+escaped+`"`) || strings.Contains(string(data), "<c>") {
			t.Errorf("the page for %s: %s", link, data)
		}
	}
}

// captured runs do with os.Stdout going to a pipe, and returns what it
// printed.
func captured(t *testing.T, do func() error) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = writer
	failed := do()
	os.Stdout = saved
	writer.Close()
	data, _ := io.ReadAll(reader)
	if failed != nil {
		t.Fatal(failed)
	}
	return string(data)
}

// link and open with sign-in off (the default, the owner 2026-11-14) give
// the page's plain address, no key made in the runtime folder; with
// sign-in on, a launch link and the key beside it.
func TestTheLinkCommandsBothWays(t *testing.T) {
	loaded := clientconf.Loaded{Places: disk.Places{Runtime: filepath.Join(t.TempDir(), "run")}}
	loaded.WUI.Listen = "0.0.0.0:7482"
	var opened []string
	saved := openAddress
	openAddress = func(address string) error { opened = append(opened, address); return nil }
	defer func() { openAddress = saved }()

	if got := captured(t, func() error { return giveLink("link", loaded) }); got != "http://127.0.0.1:7482/\n" {
		t.Errorf("link with sign-in off: %q", got)
	}
	if err := giveLink("open", loaded); err != nil || len(opened) != 1 || opened[0] != "http://127.0.0.1:7482/" {
		t.Errorf("open with sign-in off: %v %q", err, opened)
	}
	if _, err := os.Stat(loaded.Places.Runtime); !os.IsNotExist(err) {
		t.Errorf("the runtime folder with sign-in off: %v, want nothing made", err)
	}
	loaded.WUI.SignIn = true
	if got := captured(t, func() error { return giveLink("link", loaded) }); !strings.HasPrefix(got, "http://127.0.0.1:7482/?"+httpserver.LaunchParameter+"=") {
		t.Errorf("link with sign-in on: %q", got)
	}
	if _, err := os.Stat(filepath.Join(loaded.Places.Runtime, clientconf.KeyFile)); err != nil {
		t.Errorf("the key with sign-in on: %v", err)
	}
}
