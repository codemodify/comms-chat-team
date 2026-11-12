package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/clientd"
	"goframework.io/app-plugin/apptest"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/protocol"
	logspec "goframework.io/logging-spec"
	disk "goframework.io/vfs-source-disk"
)

// TestOnlyTheUserComesIn (goframework R112): the daemon's socket admits
// this user's programs without a token, and refuses a wrong one; a ws://
// given in listen, and webClients, which every user of the machine
// reaches, admit only a client presenting the token of
// comms-chat-teamd.token (made only the user may read it), which
// comms-chat-team-wui presents; no token or a wrong one is refused. The
// web token of older versions is gone.
func TestOnlyTheUserComesIn(t *testing.T) {
	runtime, err := os.MkdirTemp("", "cct") // short: a socket's path is bounded
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtime) })
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "web-token"), []byte("ccw_old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	socket := "unix://" + filepath.ToSlash(filepath.Join(runtime, "client.sock"))
	listen, web := "ws://"+apptest.Address(t)+"/clients", "ws://"+apptest.Address(t)+"/clients"
	loaded := clientconf.Loaded{Places: disk.Places{Runtime: runtime, State: state}, Config: clientconf.Config{
		Listen: []string{socket, listen}, WebClients: web, Origins: []string{"http://127.0.0.1:7482"},
	}}
	opened, err := clientd.Open(clientd.Options{Cache: filepath.Join(t.TempDir(), "client.db"), Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	d := &daemon{loaded: loaded, client: opened}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := d.serveUIs(ctx, loaded.Config, protocol.Info{Name: Name, Version: "test"}, logspec.Discard, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		d.stopServing(context.Background())
		opened.Close()
	}()

	file := filepath.Join(runtime, clientconf.TokenFile)
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the token file: %v %v", info, err)
	}
	data, _ := os.ReadFile(file)
	token := strings.TrimSpace(string(data))
	if _, err := os.Stat(filepath.Join(state, "web-token")); !os.IsNotExist(err) {
		t.Errorf("the old web token: %v", err)
	}
	for _, each := range []struct {
		name, address, token string
		admitted             bool
	}{
		{"the socket, no token", socket, "", true},
		{"the socket, a wrong token", socket, "guessed", false},
		{"listen's ws://, no token", listen, "", false},
		{"listen's ws://, a wrong token", listen, "guessed", false},
		{"listen's ws://, the token file's", listen, token, true},
		{"webClients, no token", web, "", false},
		{"webClients, a wrong token", web, "guessed", false},
		{"webClients, the old web token", web, "ccw_old", false},
		{"webClients, the token file's", web, token, true},
	} {
		connecting, stop := context.WithTimeout(ctx, 10*time.Second)
		connection, err := client.Connect(connecting, client.Options{Address: each.address, Name: "test", Version: "test", Token: each.token})
		stop()
		if each.admitted != (err == nil) {
			t.Errorf("%s: %v, admitted %v", each.name, err, err == nil)
		}
		if err == nil {
			if _, err := clientapi.NewClient(connection).State(ctx); err != nil {
				t.Errorf("%s: a call: %v", each.name, err)
			}
			connection.Close()
		}
	}
}
