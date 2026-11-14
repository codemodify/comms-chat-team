package clientconf

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	httpserver "goframework.io/networking-http-server"
	disk "goframework.io/vfs-source-disk"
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
	if got := loaded.PageAddress(); got != "http://127.0.0.1:7482/" {
		t.Errorf("the page's address: %q", got)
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

// The daemon's token and the launch key are made once in the runtime
// folder, only the user may read them; a UI presents the token over a
// WebSocket, none on the socket, a given one anywhere; a link
// LaunchLink makes signs a browser in, once, to a Launch holding the key,
// as comms-chat-team-wui's does; the page's address for each listen
// address.
func TestTheTokenAndTheLinks(t *testing.T) {
	loaded := Loaded{Places: disk.Places{Runtime: filepath.Join(t.TempDir(), "run")}}
	token, err := loaded.Token()
	if err != nil || len(token) < 40 {
		t.Fatalf("the token: %d characters, %v", len(token), err)
	}
	for _, name := range []string{TokenFile, KeyFile} {
		if _, err := os.Stat(filepath.Join(loaded.Places.Runtime, name)); name == KeyFile && err == nil {
			t.Fatalf("%s made before it was asked for", name)
		}
	}
	for _, c := range []struct{ address, given, want string }{
		{"unix:///run/client.sock", "", ""},
		{"unix:///run/client.sock", "given", "given"},
		{"ws://127.0.0.1:7481/clients", "", token},
		{"wss://chat.lan/clients", "", token},
		{"ws://127.0.0.1:7481/clients", "given", "given"},
	} {
		if got, err := loaded.DaemonToken(c.address, c.given); err != nil || got != c.want {
			t.Errorf("%s, given %q: %q, %v", c.address, c.given, got, err)
		}
	}
	key, err := loaded.LaunchKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{TokenFile, KeyFile} {
		if info, err := os.Stat(filepath.Join(loaded.Places.Runtime, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info, err)
		}
	}
	if again, err := loaded.Token(); err != nil || again != token {
		t.Errorf("the token read again: %v", err)
	}
	launch, err := httpserver.NewLaunch(httpserver.LaunchSettings{Cookie: "comms-chat-team-wui-7482", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	loaded.WUI.Listen = "127.0.0.1:7482"
	if link, err := loaded.LaunchLink(); err != nil || link != "http://127.0.0.1:7482/" {
		t.Errorf("the link with sign-in off (the default): %q %v, want the plain address", link, err)
	}
	loaded.WUI.SignIn = true
	link, err := loaded.LaunchLink()
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{http.StatusOK, http.StatusUnauthorized} {
		recorder := httptest.NewRecorder()
		launch.Require(http.NotFoundHandler()).ServeHTTP(recorder, httptest.NewRequest("GET", link, nil))
		if recorder.Code != want {
			t.Errorf("the link, use %d: %d, want %d", i+1, recorder.Code, want)
		}
	}
	for listen, want := range map[string]string{
		"127.0.0.1:7482": "http://127.0.0.1:7482/",
		"0.0.0.0:7482":   "http://127.0.0.1:7482/",
		":7482":          "http://127.0.0.1:7482/",
		"[::]:7482":      "http://127.0.0.1:7482/",
		"[::1]:7482":     "http://[::1]:7482/",
		"localhost:7482": "http://localhost:7482/",
	} {
		loaded.WUI.Listen = listen
		if got := loaded.PageAddress(); got != want {
			t.Errorf("%s: %s, want %s", listen, got, want)
		}
	}
}
