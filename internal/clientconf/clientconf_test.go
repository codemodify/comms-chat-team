package clientconf

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// load reads settings, given as the file's JSON.
func load(t *testing.T, settings string) (Loaded, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), File)
	if err := os.WriteFile(file, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(file)
}

// The default origins are the web UI's, made from its address and names as
// comms-chat-team-wui makes its own (R38): the page by 127.0.0.1 and by
// localhost, as before, and a name the web UI is given; the daemon takes
// the page's connection on its own loopback WebSocket.
func TestTheDefaultOriginsAreTheWebUIs(t *testing.T) {
	loaded, err := load(t, `{"wui": {"hosts": ["chat.lan:7482"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.WUI.Listen != "127.0.0.1:7482" || loaded.WebClients != "ws://127.0.0.1:7481/clients" {
		t.Errorf("wui.listen %q, webClients %q; want 127.0.0.1:7482, ws://127.0.0.1:7481/clients", loaded.WUI.Listen, loaded.WebClients)
	}
	for _, want := range []string{"http://127.0.0.1:7482", "http://localhost:7482", "http://chat.lan:7482"} {
		if !slices.Contains(loaded.Origins, want) {
			t.Errorf("%q not in %q", want, loaded.Origins)
		}
	}
	if slices.Contains(loaded.Origins, "http://evil.example:7482") {
		t.Errorf("another name in %q", loaded.Origins)
	}
	if got := loaded.WebURL("ccw_x"); got != "http://127.0.0.1:7482/#token=ccw_x" {
		t.Errorf("the link: %q", got)
	}
	if _, err := load(t, `{"wui": {"hosts": ["http://chat.lan"]}}`); err == nil {
		t.Error("a name that is not a Host value: no error")
	}
}

// Settings from before comms-chat-team-wui keep working: "web" giving the
// page's address is read as wui.listen; "off" turns the web UI off; given
// origins replace the default whole.
func TestTheSettingsBefore(t *testing.T) {
	loaded, err := load(t, `{"web": "127.0.0.1:7492"}`)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.WUI.Listen != "127.0.0.1:7492" || !slices.Contains(loaded.Origins, "http://localhost:7492") {
		t.Errorf("web 127.0.0.1:7492: wui.listen %q, origins %q", loaded.WUI.Listen, loaded.Origins)
	}
	if loaded, err = load(t, `{"web": "off"}`); err != nil || len(loaded.Origins) != 0 {
		t.Errorf("web off: origins %q, %v", loaded.Origins, err)
	}
	if loaded, err = load(t, `{"origins": ["https://chat.example.com"]}`); err != nil || !slices.Equal(loaded.Origins, []string{"https://chat.example.com"}) {
		t.Errorf("origins given: %q, %v", loaded.Origins, err)
	}
}
