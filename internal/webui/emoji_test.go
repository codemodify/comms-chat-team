package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// The page's emoji picker reads goframework's emoji table at /emoji.json
// (the desktop UI's picker's): Unicode's groups in order, base forms with
// their names; the page asks for it there.
func TestThePagesEmojiAreGoframeworks(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	address := server.Listener.Addr().String()
	page := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}, "app.js": {Data: []byte("export {}")}}
	web, err := New(Config{SignIn: true, Daemon: "ws://127.0.0.1:1/clients", Page: page, Log: func(string, ...any) {}, Listen: address})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = web
	server.Start()
	defer server.Close()
	session := signInTo(t, web, address)
	request, _ := http.NewRequest(http.MethodGet, "http://"+address+"/emoji.json", nil)
	if session != nil {
		request.AddCookie(session)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	var groups []emojiGroup
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/json" || json.Unmarshal(body, &groups) != nil {
		t.Fatalf("/emoji.json: %d %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	if len(groups) < 8 || groups[0].Name != "Smileys & Emotion" {
		t.Fatalf("the groups: %d, the first %+v", len(groups), groups[0].Name)
	}
	found := map[string]bool{}
	for _, g := range groups {
		for _, e := range g.Emoji {
			found[e[0]] = true
			if strings.Contains(e[1], "skin tone") {
				t.Fatalf("a skin-tone form among the base forms: %v", e)
			}
		}
	}
	for _, quick := range []string{"👍", "👀", "✅", "🔥"} {
		if !found[quick] {
			t.Errorf("%s is not in the table", quick)
		}
	}
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "emoji.json") {
		t.Error("the page does not read emoji.json")
	}
}
