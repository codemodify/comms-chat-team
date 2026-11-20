// Package e2e runs comms-chat-team's programs as they ship, each person in
// folders of their own, and uses them as people do.
package e2e

// The smoke test's host part (the owner, 2026-11-15: the pre-try gate,
// which is also the app's regression test): a team server on the loopback
// interface, its org made with init and a second person with user add;
// ana's client daemon set up with her token (handed straight from init's
// output to setup, never printed), bob's with none, so that he signs in
// with his password in the terminal UI's sign-in screen. Both terminal
// UIs in pseudo-terminals, driven by their keys: a channel, joined,
// messages both ways, a topic, a thread, a reaction, an edit, a delete, a
// direct message, a file, a search, a mention's notification,
// do-not-disturb; the web UI's server; the desktop UI's headless frame.
// Each step is small and named. The real windows, the real terminals and
// the browser are the VM part: e2e/smoke/vm.py, run by goframework's
// tools/pretry.py.
//
// After every change: go test ./e2e/. Before a hand-off:
// python3 ~/go/src/goframework.io/tools/pretry.py comms-chat-team.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"goframework.io/app-plugin/apptest"
)

// step runs one named step as a subtest, so a failure names what broke;
// the steps after a failed one are skipped (they build on it).
func step(t *testing.T, name string, do func(t *testing.T)) {
	t.Helper()
	if t.Failed() {
		t.Run(name, func(t *testing.T) { t.Skip("an earlier step failed") })
		return
	}
	if !t.Run(name, do) {
		t.Fail()
	}
}

const smokeWait = 15 * time.Second

// The keys' sequences beyond tty_test.go's. The terminal in memory speaks
// the kitty keyboard protocol, so the terminal UI takes exactly the GUI's
// keys (the owner, 2026-11-18), sent as that protocol writes them.
const (
	keyShiftEnter  = "\x1b[13;2u"  // Send (the GUI's Shift+Enter; Enter starts a line)
	keyCtrlShiftD  = "\x1b[100;6u" // Delete the message selected
	keyCtrlShiftY  = "\x1b[121;6u" // 👍 on the message selected
	keyCtrlComma   = "\x1b[44;5u"  // Settings
	keyKittyEscape = "\x1b[27u"    // Escape, as the kitty protocol sends it (a lone ESC waits to see whether a sequence follows)
	keyAltX        = "\x1b[120;3u" // quits (the suite's TUI quit)
)

// run runs a command-line command of a program and returns its output.
// The output is never logged: init's and user add's hold a token.
func run(t *testing.T, env []string, stdin string, program string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, program, args...)
	command.Env = env
	command.Stdin = strings.NewReader(stdin)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v (its output withheld: it may hold a token)", filepath.Base(program), args[min(2, len(args)-1)], err)
	}
	return string(output)
}

// tokenIn is the token a line "token for ... (shown once): <token>" gives.
func tokenIn(t *testing.T, output string) string {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if _, token, found := strings.Cut(line, "(shown once): "); found && strings.TrimSpace(token) != "" {
			return strings.TrimSpace(token)
		}
	}
	t.Fatal("no token in the output (withheld)")
	return ""
}

var inviteCode = regexp.MustCompile(`cct-inv-[a-z2-7]{26}`)

// codeIn is the code a line "code (shown once): <code>" gives.
func codeIn(t *testing.T, output string) string {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if _, code, found := strings.Cut(line, "code (shown once): "); found && strings.TrimSpace(code) != "" {
			return strings.TrimSpace(code)
		}
	}
	t.Fatal("no invite code in the output (withheld)")
	return ""
}

// waitOutput runs output until what it prints holds every one of wants.
func waitOutput(t *testing.T, what string, output func() string, wants ...string) {
	t.Helper()
	deadline := time.Now().Add(smokeWait)
	for {
		got := output()
		missing := ""
		for _, want := range wants {
			if !strings.Contains(got, want) {
				missing = want
			}
		}
		if missing == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s (%q):\n%s", what, missing, got)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// loopbackFeeds serves two RSS feeds on the loopback interface, a.xml and
// b.xml, and returns their base address.
func loopbackFeeds(t *testing.T) string {
	feed := func(title, link string) string {
		return `<?xml version="1.0"?><rss version="2.0"><channel><title>` + title + `</title><link>http://example.invalid/</link>` +
			`<item><title>` + title + ` entry</title><link>` + link + `</link><guid>` + link + `</guid><description>Read it.</description></item></channel></rss>`
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/a.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		io.WriteString(w, feed("First feed", "http://example.invalid/a1"))
	})
	mux.HandleFunc("/b.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		io.WriteString(w, feed("Second feed", "http://example.invalid/b1"))
	})
	feeds := httptest.NewServer(mux)
	t.Cleanup(feeds.Close)
	return feeds.URL
}

// person is one person's machine: their folders, settings and client daemon.
type person struct {
	handle string
	places *apptest.Places
	config string // comms-chat-teamd.json, which the daemon and the UIs read
	wui    string // where their web UI serves the page
}

func newPerson(t *testing.T, handle, server string) *person {
	made := &person{handle: handle, places: apptest.NewPlaces(t), wui: apptest.Address(t)}
	made.config = filepath.Join(made.places.Config, "comms-chat-team", "comms-chat-teamd.json")
	settings := map[string]any{
		"server":     "ws://" + server + "/clients",
		"listen":     []string{"unix://" + filepath.Join(made.places.Runtime, "comms-chat-team", "client.sock")},
		"webClients": "ws://" + apptest.Address(t) + "/clients",
		"wui":        map[string]any{"listen": made.wui},
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	os.MkdirAll(filepath.Dir(made.config), 0o700)
	if err := os.WriteFile(made.config, data, 0o600); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(made.places.Home, "Downloads"), 0o700)
	return made
}

func TestSmoke(t *testing.T) {
	top := t // what is started lives for the whole smoke, not for the step that starts it
	serverBinary := apptest.Build(t, "../cmd/comms-chat-team-server")
	teamdBinary := apptest.Build(t, "../cmd/comms-chat-teamd")
	tuiBinary := apptest.Build(t, "../cmd/comms-chat-team-tui")
	wuiBinary := apptest.Build(t, "../cmd/comms-chat-team-wui")
	guiBinary := apptest.Build(t, "../cmd/comms-chat-team")
	// The feed connector beside the server, which finds bridge-* there.
	feedBinary := apptest.Build(t, "../cmd/bridge-feed")
	if data, err := os.ReadFile(feedBinary); err != nil || os.WriteFile(filepath.Join(filepath.Dir(serverBinary), "bridge-feed"), data, 0o755) != nil {
		t.Fatalf("the feed connector beside the server: %v", err)
	}
	feeds := loopbackFeeds(t)

	server := apptest.Address(t)
	serverPlaces := apptest.NewPlaces(t)
	serverConfig := filepath.Join(serverPlaces.Config, "comms-chat-team-server.json")
	os.WriteFile(serverConfig, []byte(`{"listen": ["ws://`+server+`/clients"], "mcp": "off"}`), 0o600)
	ana, bob := newPerson(t, "ana", server), newPerson(t, "bob", server)
	const bobPassword = "a smoke test's password"
	const anaPassword = "ana's smoke test password"
	var anaTUI, bobTUI *tty
	var anaToken string

	step(t, "server: init makes the org and ana, user add bob, user password his", func(t *testing.T) {
		anaToken = tokenIn(t, run(t, serverPlaces.Environ(), "", serverBinary, "--config", serverConfig, "init", "--org", "Acme", "--handle", "ana", "--name", "Ana"))
		tokenIn(t, run(t, serverPlaces.Environ(), "", serverBinary, "--config", serverConfig, "user", "add", "--handle", "bob", "--name", "Bob"))
		run(t, serverPlaces.Environ(), bobPassword+"\n", serverBinary, "--config", serverConfig, "user", "password", "--handle", "bob")
		// ana's too: Admin's sensitive changes ask it again
		run(t, serverPlaces.Environ(), anaPassword+"\n", serverBinary, "--config", serverConfig, "user", "password", "--handle", "ana")
	})
	step(t, "server serves", func(t *testing.T) {
		apptest.Start(top, serverBinary, apptest.Options{Env: serverPlaces.Environ(), Args: []string{"--config", serverConfig, "serve"},
			Addresses: []string{server}})
	})
	step(t, "ana's client daemon: setup with her token, then serve", func(t *testing.T) {
		run(t, ana.places.Environ(), "", teamdBinary, "--config", ana.config, "setup", "--server", "ws://"+server+"/clients", "--token", anaToken)
		apptest.Start(top, teamdBinary, apptest.Options{Env: ana.places.Environ(), Args: []string{"--config", ana.config, "serve"}})
	})
	step(t, "ana's terminal UI: the org, online, no channel yet", func(t *testing.T) {
		anaTUI = startTTY(top, "tui-ana", tuiBinary, ana.places.Environ(), "--config", ana.config)
		anaTUI.waitFor(t, "the org online", smokeWait, "Acme", "● online", "Ctrl+N makes one")
		anaTUI.save("main")
	})
	step(t, "ana's terminal UI: Ctrl+N makes #general", func(t *testing.T) {
		anaTUI.send(t, ctrl('n'))
		anaTUI.waitFor(t, "the dialog", smokeWait, "New channel")
		anaTUI.typeText(t, "general")
		anaTUI.send(t, keyEnter)
		anaTUI.waitFor(t, "the channel", smokeWait, "#general", "Message #general")
	})
	step(t, "bob's client daemon serves, signed out", func(t *testing.T) {
		apptest.Start(top, teamdBinary, apptest.Options{Env: bob.places.Environ(), Args: []string{"--config", bob.config, "serve"}})
	})
	step(t, "bob's terminal UI: signs in with his handle and password", func(t *testing.T) {
		bobTUI = startTTY(top, "tui-bob", tuiBinary, bob.places.Environ(), "--config", bob.config)
		bobTUI.waitFor(t, "the sign-in screen", smokeWait, "Sign in to comms-chat-team", "Handle", "Password")
		bobTUI.save("sign-in")
		bobTUI.typeText(t, "bob")
		bobTUI.send(t, keyEnter)
		bobTUI.typeText(t, bobPassword)
		bobTUI.send(t, keyEnter)
		bobTUI.waitFor(t, "the org online", smokeWait, "Acme", "● online", "#general")
	})
	step(t, "bob's terminal UI: Ctrl+J joins #general", func(t *testing.T) {
		bobTUI.waitFor(t, "not joined", smokeWait, "Ctrl+J joins it")
		bobTUI.send(t, ctrl('j'))
		bobTUI.waitUntil(t, "joined", smokeWait, func(screen string) bool { return !strings.Contains(screen, "Ctrl+J joins it") })
	})
	step(t, "ana writes in #general, bob reads it", func(t *testing.T) {
		anaTUI.typeText(t, "hello from ana")
		anaTUI.send(t, keyShiftEnter)
		bobTUI.waitFor(t, "ana's message", smokeWait, "hello from ana")
	})
	step(t, "bob answers, ana reads it", func(t *testing.T) {
		bobTUI.typeText(t, "hi ana, bob here")
		bobTUI.send(t, keyShiftEnter)
		anaTUI.waitFor(t, "bob's answer", smokeWait, "hi ana, bob here")
		anaTUI.save("general")
	})
	step(t, "ana edits a message (Up in the empty composer), bob sees it edited", func(t *testing.T) {
		anaTUI.typeText(t, "a message to edit")
		anaTUI.send(t, keyShiftEnter)
		bobTUI.waitFor(t, "the message", smokeWait, "a message to edit")
		anaTUI.waitFor(t, "the composer empty", smokeWait, "Message #general")
		anaTUI.send(t, "\x1b[A")
		anaTUI.waitFor(t, "the edit dialog", smokeWait, "Edit")
		anaTUI.send(t, ctrl('u'))
		anaTUI.typeText(t, "a message, edited")
		anaTUI.send(t, keyEnter)
		bobTUI.waitFor(t, "the edit", smokeWait, "(edited) a message, edited")
	})
	step(t, "ana deletes it (Ctrl+Shift+D, confirmed), it leaves nothing on bob's screen", func(t *testing.T) {
		anaTUI.click(t, "a message, edited")
		anaTUI.send(t, keyCtrlShiftD)
		anaTUI.waitFor(t, "the question", smokeWait, "Delete for everyone?")
		anaTUI.send(t, keyTab)
		anaTUI.send(t, keyEnter)
		bobTUI.waitUntil(t, "the message gone, no tombstone", smokeWait, func(screen string) bool {
			return !strings.Contains(screen, "a message, edited") && !strings.Contains(screen, "(deleted)")
		})
		anaTUI.click(t, "Message #general") // the composer again
	})
	step(t, "ana starts a topic (Ctrl+T), bob sees it among the topics", func(t *testing.T) {
		anaTUI.send(t, ctrl('t'))
		anaTUI.waitFor(t, "the dialog", smokeWait, "Topic", "Start")
		anaTUI.typeText(t, "Release")
		anaTUI.send(t, keyEnter)
		anaTUI.typeText(t, "the release notes are in")
		anaTUI.send(t, keyShiftEnter)
		anaTUI.waitFor(t, "the topic open", smokeWait, "#general › Release", "the release notes are in")
		bobTUI.waitFor(t, "the topic", smokeWait, "Release")
		anaTUI.send(t, keyEscape)
		anaTUI.waitUntil(t, "back in the channel", smokeWait, func(screen string) bool { return !strings.Contains(screen, "#general › Release") })
	})
	step(t, "bob replies in a thread on ana's message, ana sees the reply count", func(t *testing.T) {
		bobTUI.click(t, "hello from ana")
		bobTUI.send(t, keyEnter)
		bobTUI.waitFor(t, "the new thread", smokeWait, "new thread")
		bobTUI.typeText(t, "a reply in the thread")
		bobTUI.send(t, keyShiftEnter)
		bobTUI.waitFor(t, "the thread", smokeWait, "› hello from ana", "a reply in the thread")
		anaTUI.waitFor(t, "the reply count", smokeWait, "↳ 1 reply")
		bobTUI.save("thread")
		bobTUI.send(t, keyEscape)
		bobTUI.waitFor(t, "back in the channel", smokeWait, "Message #general")
		bobTUI.click(t, "Message #general") // the composer again
	})
	step(t, "ana reacts 👍 to bob's message, bob sees it", func(t *testing.T) {
		anaTUI.click(t, "hi ana, bob here")
		anaTUI.send(t, keyCtrlShiftY)
		bobTUI.waitFor(t, "the reaction", smokeWait, "👍 1")
		anaTUI.click(t, "Message #general")
		anaTUI.save("general-reacted")
	})
	step(t, "ana sends bob a direct message (Ctrl+O), bob is told, opens it (Alt+Down) and goes back (Alt+Up)", func(t *testing.T) {
		anaTUI.send(t, ctrl('o'))
		anaTUI.waitFor(t, "the dialog", smokeWait, "New direct message")
		anaTUI.typeText(t, "@bob")
		anaTUI.send(t, keyEnter)
		anaTUI.waitFor(t, "the conversation", smokeWait, "Message bob")
		anaTUI.typeText(t, "are you around?")
		anaTUI.send(t, keyShiftEnter)
		bobTUI.waitFor(t, "told, the conversation listed", smokeWait, "@1", "are you around?")
		bobTUI.save("direct-told")
		bobTUI.send(t, "\x1b[1;3B") // Alt+Down: the next conversation
		bobTUI.waitFor(t, "the conversation", smokeWait, "Message ana", "@ana are you around?")
		bobTUI.send(t, "\x1b[1;3A") // Alt+Up: back to #general
		bobTUI.waitFor(t, "#general", smokeWait, "Message #general")
	})
	step(t, "ana attaches a file (Ctrl+U) in #general, bob sees it", func(t *testing.T) {
		anaTUI.send(t, "\x1b[1;3A") // Alt+Up: back to #general
		anaTUI.waitFor(t, "#general", smokeWait, "Message #general")
		notes := filepath.Join(ana.places.Home, "notes.txt")
		if err := os.WriteFile(notes, []byte("meeting notes\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		anaTUI.send(t, ctrl('u'))
		anaTUI.waitFor(t, "the dialog", smokeWait, "Attach a file")
		anaTUI.typeText(t, notes)
		anaTUI.send(t, keyEnter)
		anaTUI.waitFor(t, "the file pending", smokeWait, "📎 notes.txt", "(Shift+Enter sends)")
		anaTUI.send(t, keyShiftEnter)
		bobTUI.waitFor(t, "the file", smokeWait, "📎 notes.txt (14 B)")
	})
	step(t, "bob searches (Ctrl+F) and finds the topic's message", func(t *testing.T) {
		bobTUI.send(t, ctrl('f'))
		bobTUI.waitFor(t, "the search", smokeWait, "Search")
		bobTUI.typeText(t, "release")
		bobTUI.send(t, keyEnter)
		bobTUI.waitFor(t, "the hit", smokeWait, "1 found.", "the release notes are in")
		bobTUI.save("search")
		bobTUI.send(t, keyEscape)
	})
	step(t, "bob mentions ana while she reads another conversation: ana is notified", func(t *testing.T) {
		anaTUI.send(t, "\x1b[1;3B") // Alt+Down: to the direct conversation
		anaTUI.waitFor(t, "the direct conversation", smokeWait, "Message bob")
		bobTUI.waitFor(t, "#general", smokeWait, "Message #general")
		bobTUI.typeText(t, "@ana the build is green")
		bobTUI.send(t, keyShiftEnter)
		anaTUI.waitFor(t, "the notification", smokeWait, "Bob in #general: @ana the build is") // the toast wraps the rest
		anaTUI.save("notified")
	})
	step(t, "ana turns do-not-disturb on (Ctrl+,), bob sees her busy", func(t *testing.T) {
		anaTUI.send(t, keyCtrlComma)
		anaTUI.waitFor(t, "the account dialog", smokeWait, "Account", "@ana", "Do not disturb…")
		anaTUI.click(t, "Do not disturb…")
		anaTUI.waitFor(t, "the lengths", smokeWait, "No notifications while it lasts")
		anaTUI.send(t, keyEnter)
		anaTUI.waitFor(t, "the status bar", smokeWait, "do not disturb")
		// bob's rail on the direct messages (its @, the first row), where
		// ana's presence shows
		bobTUI.send(t, "\x1b[<0;3;1M")
		bobTUI.send(t, "\x1b[<0;3;1m")
		bobTUI.waitFor(t, "ana busy", smokeWait, "DIRECT MESSAGES", "⊘")
		bobTUI.save("ana-busy")
	})
	step(t, "ana's web UI serves its page, sign-in off", func(t *testing.T) {
		apptest.Start(top, wuiBinary, apptest.Options{Env: ana.places.Environ(), Args: []string{"--config", ana.config}, Addresses: []string{ana.wui}})
		response, err := http.Get("http://" + ana.wui + "/")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `id="root"`) {
			t.Fatalf("GET /: %d\n%.300s", response.StatusCode, body)
		}
		response, err = http.Get("http://" + ana.wui + "/sign-in")
		if err != nil {
			t.Fatal(err)
		}
		var signIn struct{ On bool }
		json.NewDecoder(response.Body).Decode(&signIn)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || signIn.On {
			t.Fatalf("GET /sign-in: %d, on %v", response.StatusCode, signIn.On)
		}
	})
	serverCLI := func(t *testing.T, stdin string, args ...string) string {
		return run(t, serverPlaces.Environ(), stdin, serverBinary, append([]string{"--config", serverConfig}, args...)...)
	}
	teamdCLI := func(t *testing.T, who *person, stdin string, args ...string) string {
		return run(t, who.places.Environ(), stdin, teamdBinary, append([]string{"--config", who.config}, args...)...)
	}
	carl := newPerson(t, "carl", server)
	step(t, "server: invite create; carl's client daemon: setup --invite makes his account, serves online", func(t *testing.T) {
		code := codeIn(t, serverCLI(t, "", "invite", "create", "--role", "member", "--expires", "1d"))
		teamdCLI(t, carl, code+"\ncarl's own password\n", "setup", "--server", "ws://"+server+"/clients", "--invite", "--handle", "carl", "--name", "Carl")
		apptest.Start(top, teamdBinary, apptest.Options{Env: carl.places.Environ(), Args: []string{"--config", carl.config, "serve"}})
		waitOutput(t, "carl online", func() string { return teamdCLI(t, carl, "", "status") }, ": online", "Acme, as @carl")
		if list := serverCLI(t, "", "invite", "list"); !strings.Contains(list, "1/1 used") || !strings.Contains(list, "spent") {
			t.Fatalf("the invite listed:\n%s", list)
		}
		if users := serverCLI(t, "", "user", "list"); !strings.Contains(users, "@carl  member  active") {
			t.Fatalf("the people:\n%s", users)
		}
	})
	step(t, "server: bridge add, edit, pause, resume, remove over the feed connector and a loopback feed", func(t *testing.T) {
		teamdCLI(t, ana, "", "create-channel", "--name", "news")
		serverCLI(t, "", "bridge", "add", "--channel", "news", "--connector", "bridge-feed", "--settings", "url="+feeds+"/a.xml,poll=1")
		waitOutput(t, "the first feed's entry in #news", func() string { return teamdCLI(t, ana, "", "history", "--channel", "news") }, "example.invalid/a1")
		if list := serverCLI(t, "", "bridge", "list"); !strings.Contains(list, "bridge-feed") {
			t.Fatalf("the bridges:\n%s", list)
		}
		serverCLI(t, "", "bridge", "edit", "--channel", "news", "--settings", "url="+feeds+"/b.xml,poll=1")
		waitOutput(t, "the second feed's entry in #news", func() string { return teamdCLI(t, ana, "", "history", "--channel", "news") }, "example.invalid/b1")
		serverCLI(t, "", "bridge", "pause", "--channel", "news")
		serverCLI(t, "", "bridge", "resume", "--channel", "news")
		serverCLI(t, "", "bridge", "remove", "--channel", "news")
		if list := serverCLI(t, "", "bridge", "list"); strings.Contains(list, "bridge-feed") {
			t.Fatalf("the bridges after remove:\n%s", list)
		}
		if history := teamdCLI(t, ana, "", "history", "--channel", "news"); !strings.Contains(history, "example.invalid/a1") {
			t.Fatalf("#news lost its history:\n%s", history)
		}
		if org := serverCLI(t, "", "org", "--edit-limit", "15m"); !strings.Contains(org, "edit limit 15m0s") {
			t.Fatalf("the org:\n%s", org)
		}
	})
	step(t, "server: message move turns a message into a topic of a new channel", func(t *testing.T) {
		teamdCLI(t, ana, "", "send", "--channel", "general", "--text", "a message to move")
		var seq string
		waitOutput(t, "the message in #general", func() string {
			history := teamdCLI(t, ana, "", "history", "--channel", "general")
			for _, line := range strings.Split(history, "\n") {
				if strings.Contains(line, "a message to move") {
					seq = strings.Fields(line)[0]
				}
			}
			return history
		}, "a message to move")
		if out := serverCLI(t, "", "message", "move", "--channel", "general", "--seq", seq, "--new-channel", "incidents", "--title", "Moved"); !strings.Contains(out, "moved to #incidents › Moved") {
			t.Fatalf("message move:\n%s", out)
		}
		// A command's events reach the clients at the running server's next
		// commit (its readme): one of ana's.
		teamdCLI(t, ana, "", "send", "--channel", "general", "--text", "after the move")
		waitOutput(t, "the message in #incidents", func() string {
			// The channel may not be known to ana's daemon yet: an error then.
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			command := exec.CommandContext(ctx, teamdBinary, "--config", ana.config, "history", "--channel", "incidents")
			command.Env = ana.places.Environ()
			output, _ := command.CombinedOutput()
			return string(output)
		}, "a message to move")
		if history := teamdCLI(t, ana, "", "history", "--channel", "general"); strings.Contains(history, "a message to move") {
			t.Fatalf("#general kept the message moved:\n%s", history)
		}
	})
	step(t, "server: topic delete, then channel delete, for good", func(t *testing.T) {
		teamdCLI(t, ana, "", "send", "--channel", "incidents", "--topic", "Second", "--text", "a second topic")
		waitOutput(t, "the second topic", func() string { return teamdCLI(t, ana, "", "history", "--channel", "incidents") }, "a second topic")
		if out := serverCLI(t, "", "topic", "delete", "--channel", "incidents", "--title", "Moved", "--yes"); !strings.Contains(out, "deleted") {
			t.Fatalf("topic delete:\n%s", out)
		}
		// A command's events reach the clients at the running server's next
		// commit (its readme): one of ana's.
		teamdCLI(t, ana, "", "send", "--channel", "general", "--text", "after the topic's delete")
		waitOutput(t, "the moved topic gone", func() string {
			history := teamdCLI(t, ana, "", "history", "--channel", "incidents")
			if strings.Contains(history, "a message to move") {
				return ""
			}
			return history
		}, "a second topic")
		if out := serverCLI(t, "", "channel", "delete", "--name", "incidents", "--yes"); !strings.Contains(out, "#incidents deleted") {
			t.Fatalf("channel delete:\n%s", out)
		}
		teamdCLI(t, ana, "", "send", "--channel", "general", "--text", "after the channel's delete")
		waitOutput(t, "#incidents gone from ana's daemon", func() string {
			status := teamdCLI(t, ana, "", "status")
			if strings.Contains(status, "#incidents") {
				return ""
			}
			return status
		}, "#general")
		// #general is never deleted.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		refused := exec.CommandContext(ctx, serverBinary, "--config", serverConfig, "channel", "delete", "--name", "general", "--yes")
		refused.Env = serverPlaces.Environ()
		if output, err := refused.CombinedOutput(); err == nil || !strings.Contains(string(output), "default channel") {
			t.Fatalf("#general deleted: %v\n%s", err, output)
		}
	})
	// Admin in the terminal UI's Settings (Ctrl+,; ana, the owner): an invite made and
	// redeemed on dee's sign-in screen, a feed bridge added, edited and
	// removed, a channel deleted with its name typed back.
	adminTUI := func(t *testing.T, section string) {
		anaTUI.send(t, keyEscape)
		anaTUI.send(t, keyCtrlComma)
		anaTUI.waitFor(t, "Settings, Admin's pages in it", smokeWait, "Settings", "Account", "Admin", "People…", "Server…")
		anaTUI.click(t, section+"…")
	}
	var code string
	step(t, "ana's terminal UI: Settings (Ctrl+,) › Invites… makes an invite, its code shown once", func(t *testing.T) {
		adminTUI(t, "Invites")
		anaTUI.waitFor(t, "Invites", smokeWait, "Create invite…")
		anaTUI.click(t, "Create invite…")
		anaTUI.waitFor(t, "the form", smokeWait, "Create an invite", "Good for")
		column, row := 0, 0
		for y, line := range anaTUI.screen.Screen() {
			if at := strings.LastIndex(line, "Create"); at >= 0 && !strings.Contains(line, "Create an invite") {
				column, row = len([]rune(line[:at])), y
			}
		}
		anaTUI.send(t, fmt.Sprintf("\x1b[<0;%d;%dM", column+4, row+1))
		anaTUI.send(t, fmt.Sprintf("\x1b[<0;%d;%dm", column+4, row+1))
		anaTUI.waitUntil(t, "the code", smokeWait, func(screen string) bool { code = inviteCode.FindString(screen); return code != "" })
		anaTUI.send(t, keyEscape)
	})
	dee := newPerson(t, "dee", server)
	step(t, "dee's terminal UI: I have an invite… makes her account and signs her in", func(t *testing.T) {
		apptest.Start(top, teamdBinary, apptest.Options{Env: dee.places.Environ(), Args: []string{"--config", dee.config, "serve"}})
		deeTUI := startTTY(top, "tui-dee", tuiBinary, dee.places.Environ(), "--config", dee.config)
		deeTUI.waitFor(t, "the sign-in screen", smokeWait, "Sign in to comms-chat-team", "I have an invite…")
		deeTUI.click(t, "I have an invite…") // the server's address is her settings'

		deeTUI.waitFor(t, "the invite's form", smokeWait, "Make my account")
		for _, typed := range []string{code, "dee", "Dee", "dee's own password", "dee's own password"} {
			deeTUI.typeText(t, typed)
			deeTUI.send(t, keyEnter)
		}
		deeTUI.waitFor(t, "dee online", smokeWait, "Acme", "● online", "#general")
		deeTUI.save("invited")
		deeTUI.stop() // the terminal closed: the TUI has no quit key, as the GUI
	})
	step(t, "ana's terminal UI: Settings › Bridges… adds a feed bridge to a new channel, edits it to another feed, removes it", func(t *testing.T) {
		adminTUI(t, "Bridges")
		anaTUI.waitFor(t, "Bridges", smokeWait, "New bridge…")
		anaTUI.click(t, "New bridge…")
		anaTUI.waitFor(t, "the platforms", smokeWait, "New bridge: the platform", "Web feed")
		anaTUI.click(t, "Web feed")
		anaTUI.click(t, "Next")
		anaTUI.waitFor(t, "the feed's form", smokeWait, "Feed address *", "Replies by default")
		anaTUI.typeText(t, feeds+"/a.xml")
		anaTUI.click(t, "new channel's name")
		anaTUI.typeText(t, "feeds")
		anaTUI.click(t, "Save")
		anaTUI.waitFor(t, "the bridge listed, working", smokeWait, "#feeds ⇄ feed · working")
		waitOutput(t, "the first feed's entry in #feeds", func() string { return teamdCLI(t, ana, "", "history", "--channel", "feeds") }, "example.invalid/a1")
		anaTUI.save("bridge-added")
		anaTUI.click(t, "Edit…")
		anaTUI.waitFor(t, "the editor", smokeWait, "Bridge of #feeds", "Remove…")
		anaTUI.send(t, ctrl('u'))
		anaTUI.typeText(t, feeds+"/b.xml")
		anaTUI.click(t, "Save")
		waitOutput(t, "the second feed's entry in #feeds", func() string { return teamdCLI(t, ana, "", "history", "--channel", "feeds") }, "example.invalid/b1")
		anaTUI.waitFor(t, "the list again", smokeWait, "#feeds ⇄ feed", "Edit…")
		anaTUI.click(t, "Edit…")
		anaTUI.waitFor(t, "the editor", smokeWait, "Remove…")
		anaTUI.click(t, "Remove…")
		anaTUI.waitFor(t, "asked", smokeWait, "Remove the bridge?")
		anaTUI.send(t, keyTab) // Cancel is the default (R211): Tab to Remove
		anaTUI.send(t, keyEnter)
		anaTUI.waitFor(t, "no bridge", smokeWait, "No bridges yet.")
		if list := serverCLI(t, "", "bridge", "list"); strings.Contains(list, "bridge-feed") {
			t.Fatalf("the bridges after remove:\n%s", list)
		}
	})
	step(t, "ana's terminal UI: Settings › Channels… deletes #feeds, its name typed back, her password asked", func(t *testing.T) {
		adminTUI(t, "Channels")
		anaTUI.waitFor(t, "Channels", smokeWait, "#feeds ·", "Delete…")
		_, row, _ := anaTUI.where("#feeds ·")
		line := anaTUI.screen.Screen()[row]
		at := strings.Index(line, "Delete…")
		x := len([]rune(line[:at])) + 3
		anaTUI.send(t, fmt.Sprintf("\x1b[<0;%d;%dM", x, row+1))
		anaTUI.send(t, fmt.Sprintf("\x1b[<0;%d;%dm", x, row+1))
		anaTUI.waitFor(t, "the name asked", smokeWait, "Delete #feeds?", "Type its name")
		anaTUI.typeText(t, "feeds")
		anaTUI.send(t, keyEnter)
		anaTUI.waitFor(t, "the password asked", smokeWait, "Confirm it's you")
		anaTUI.typeText(t, anaPassword)
		anaTUI.send(t, keyEnter)
		anaTUI.waitUntil(t, "#feeds gone from the sidebar and Channels", smokeWait, func(screen string) bool {
			for _, line := range strings.Split(screen, "\n") {
				if strings.Contains(line, "#feeds") && !strings.Contains(line, "is deleted") {
					return false
				}
			}
			return strings.Contains(screen, "#news · 1 member") // Channels again, without it
		})
		anaTUI.send(t, keyEscape)
	})
	step(t, "ana's desktop UI paints a frame offscreen", func(t *testing.T) {
		picture := filepath.Join(t.TempDir(), "gui.png")
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		command := exec.CommandContext(ctx, guiBinary, "--config", ana.config, "--headless", picture)
		command.Env = ana.places.Environ()
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		data, err := os.ReadFile(picture)
		if err != nil || len(data) < 1000 {
			t.Fatalf("the frame: %d bytes, %v", len(data), err)
		}
		if out := os.Getenv("SMOKE_OUT"); out != "" {
			os.MkdirAll(out, 0o755)
			os.WriteFile(filepath.Join(out, "gui-ana-headless.png"), data, 0o644)
		}
	})
	step(t, "bob's terminal UI: a message the server refuses says so; Escape once says Press Escape again to discard and keeps it, Escape again discards it (the GUI's Discard, moved from Alt+X)", func(t *testing.T) {
		bobTUI.send(t, ctrl('k'))
		bobTUI.waitFor(t, "the switcher", smokeWait, "Switch to")
		bobTUI.typeText(t, "general")
		bobTUI.send(t, keyEnter)
		bobTUI.waitFor(t, "#general", smokeWait, "Message #general")
		teamdCLI(t, bob, "", "send", "--channel", "general", "--text", strings.Repeat("x", 10001))
		// the note wraps in 120 columns: read it without the spaces and the borders
		says := func(words string) func(string) bool {
			flat := func(text string) string {
				return strings.Map(func(r rune) rune {
					if r == ' ' || r == '\n' || r >= 0x2500 && r <= 0x257f {
						return -1
					}
					return r
				}, text)
			}
			return func(screen string) bool { return strings.Contains(flat(screen), flat(words)) }
		}
		bobTUI.waitUntil(t, "not sent", smokeWait, says("✗ not sent: chatapi: invalid request"))
		bobTUI.waitUntil(t, "Escape twice discards", smokeWait, says("Escape twice discards"))
		bobTUI.send(t, keyKittyEscape)
		bobTUI.waitUntil(t, "the hint", smokeWait, says("Press Escape again to discard"))
		bobTUI.save("discard-hint")
		bobTUI.send(t, keyKittyEscape)
		bobTUI.waitUntil(t, "discarded", smokeWait, func(screen string) bool { return !says("not sent")(screen) })
		bobTUI.save("discarded")
	})
	step(t, "both terminal UIs: Ctrl+C and Ctrl+L are no keys (the GUI's keys only); Alt+X quits (the owner, 2026-11-18)", func(t *testing.T) {
		for _, tty := range []*tty{bobTUI, anaTUI} {
			tty.send(t, ctrl('c')+ctrl('l'))
		}
		time.Sleep(time.Second)
		for _, tty := range []*tty{bobTUI, anaTUI} {
			select {
			case <-tty.ended:
				t.Fatalf("%s: Ctrl+C or Ctrl+L ended the terminal UI", tty.name)
			default:
			}
			tty.quit(t, keyAltX)
		}
	})
}
