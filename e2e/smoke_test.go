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
	"goframework.io/app-plugin/apptest/terminal"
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

// secretsShown are what a screen may show that no log or file keeps: an
// invite's code, a device's token. redacted masks them in every screen a
// terminal UI's Save writes or a failure shows (apptest/terminal's
// Options.Redact, R344).
var secretsShown = regexp.MustCompile(`cct-inv-[a-z2-7]+|cct_[A-Za-z0-9_-]+`)

func redacted(screen string) string { return secretsShown.ReplaceAllString(screen, "<secret>") }

// The terminal UIs run in goframework.io/app-plugin/apptest/terminal
// (R236): keys by terminal/input's names, written as the kitty keyboard
// protocol the TUI pushes says, so the TUI takes exactly the GUI's keys
// (the owner, 2026-11-18); each step drives them through its own t (In).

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
	guiBinary := apptest.Build(t, "../cmd/comms-chat-team-gui")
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
	var anaTUI, bobTUI *terminal.Terminal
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
		anaTUI = terminal.Start(top, "tui-ana", tuiBinary, terminal.Options{Env: ana.places.Environ(), Args: []string{"--config", ana.config}, Timeout: smokeWait, Redact: redacted})
		anaTUI.In(t).WaitFor("the org online", "Acme", "● online", "Ctrl+N makes one")
		anaTUI.Save("main")
	})
	step(t, "ana's terminal UI: Ctrl+N makes #general", func(t *testing.T) {
		anaTUI.In(t).Key("ctrl+n")
		anaTUI.In(t).WaitFor("the dialog", "New channel")
		anaTUI.In(t).Type("general")
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitFor("the channel", "#general", "Message #general")
	})
	step(t, "bob's client daemon serves, signed out", func(t *testing.T) {
		apptest.Start(top, teamdBinary, apptest.Options{Env: bob.places.Environ(), Args: []string{"--config", bob.config, "serve"}})
	})
	step(t, "bob's terminal UI: signs in with his handle and password", func(t *testing.T) {
		bobTUI = terminal.Start(top, "tui-bob", tuiBinary, terminal.Options{Env: bob.places.Environ(), Args: []string{"--config", bob.config}, Timeout: smokeWait, Redact: redacted})
		bobTUI.In(t).WaitFor("the sign-in screen", "Sign in to comms-chat-team", "Handle", "Password")
		bobTUI.Save("sign-in")
		bobTUI.In(t).Type("bob")
		bobTUI.In(t).Key("enter")
		bobTUI.In(t).Type(bobPassword)
		bobTUI.In(t).Key("enter")
		bobTUI.In(t).WaitFor("the org online", "Acme", "● online", "#general")
	})
	step(t, "bob's terminal UI: Ctrl+J joins #general", func(t *testing.T) {
		bobTUI.In(t).WaitFor("not joined", "Ctrl+J joins it")
		bobTUI.In(t).Key("ctrl+j")
		bobTUI.In(t).WaitUntil("joined", func(screen string) bool { return !strings.Contains(screen, "Ctrl+J joins it") })
	})
	step(t, "ana writes in #general, bob reads it", func(t *testing.T) {
		anaTUI.In(t).Type("hello from ana")
		anaTUI.In(t).Key("shift+enter")
		bobTUI.In(t).WaitFor("ana's message", "hello from ana")
	})
	step(t, "bob answers, ana reads it", func(t *testing.T) {
		bobTUI.In(t).Type("hi ana, bob here")
		bobTUI.In(t).Key("shift+enter")
		anaTUI.In(t).WaitFor("bob's answer", "hi ana, bob here")
		anaTUI.Save("general")
	})
	step(t, "ana edits a message (Up in the empty composer), bob sees it edited", func(t *testing.T) {
		anaTUI.In(t).Type("a message to edit")
		anaTUI.In(t).Key("shift+enter")
		bobTUI.In(t).WaitFor("the message", "a message to edit")
		anaTUI.In(t).WaitFor("the composer empty", "Message #general")
		anaTUI.In(t).Key("up")
		anaTUI.In(t).WaitFor("the edit dialog", "Edit")
		anaTUI.In(t).Key("ctrl+u")
		anaTUI.In(t).Type("a message, edited")
		anaTUI.In(t).Key("enter")
		bobTUI.In(t).WaitFor("the edit", "(edited) a message, edited")
	})
	step(t, "ana deletes it (Ctrl+Shift+D, confirmed), it leaves nothing on bob's screen", func(t *testing.T) {
		anaTUI.In(t).Click("a message, edited")
		anaTUI.In(t).Key("ctrl+shift+d")
		anaTUI.In(t).WaitFor("the question", "Delete for everyone?")
		anaTUI.In(t).Key("tab")
		anaTUI.In(t).Key("enter")
		bobTUI.In(t).WaitUntil("the message gone, no tombstone", func(screen string) bool {
			return !strings.Contains(screen, "a message, edited") && !strings.Contains(screen, "(deleted)")
		})
		anaTUI.In(t).Click("Message #general") // the composer again
	})
	step(t, "ana starts a topic (Ctrl+T), bob sees it among the topics", func(t *testing.T) {
		anaTUI.In(t).Key("ctrl+t")
		anaTUI.In(t).WaitFor("the dialog", "Topic", "Start")
		anaTUI.In(t).Type("Release")
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).Type("the release notes are in")
		anaTUI.In(t).Key("shift+enter")
		anaTUI.In(t).WaitFor("the topic open", "#general › Release", "the release notes are in")
		bobTUI.In(t).WaitFor("the topic", "Release")
		anaTUI.In(t).Key("escape")
		anaTUI.In(t).WaitUntil("back in the channel", func(screen string) bool { return !strings.Contains(screen, "#general › Release") })
	})
	step(t, "bob replies in a thread on ana's message, ana sees the reply count", func(t *testing.T) {
		bobTUI.In(t).Click("hello from ana")
		bobTUI.In(t).Key("enter")
		bobTUI.In(t).WaitFor("the new thread", "new thread")
		bobTUI.In(t).Type("a reply in the thread")
		bobTUI.In(t).Key("shift+enter")
		bobTUI.In(t).WaitFor("the thread", "› hello from ana", "a reply in the thread")
		anaTUI.In(t).WaitFor("the reply count", "↳ 1 reply")
		bobTUI.Save("thread")
		bobTUI.In(t).Key("escape")
		bobTUI.In(t).WaitFor("back in the channel", "Message #general")
		bobTUI.In(t).Click("Message #general") // the composer again
	})
	step(t, "ana reacts 👍 to bob's message, bob sees it", func(t *testing.T) {
		anaTUI.In(t).Click("hi ana, bob here")
		anaTUI.In(t).Key("ctrl+shift+y")
		bobTUI.In(t).WaitFor("the reaction", "👍 1")
		anaTUI.In(t).Click("Message #general")
		anaTUI.Save("general-reacted")
	})
	step(t, "ana sends bob a direct message (Ctrl+O), bob is told, opens it (Alt+Down) and goes back (Alt+Up)", func(t *testing.T) {
		anaTUI.In(t).Key("ctrl+o")
		anaTUI.In(t).WaitFor("the dialog", "New direct message")
		anaTUI.In(t).Type("@bob")
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitFor("the conversation", "Message bob")
		anaTUI.In(t).Type("are you around?")
		anaTUI.In(t).Key("shift+enter")
		bobTUI.In(t).WaitFor("told, the conversation listed", "@1", "are you around?")
		bobTUI.Save("direct-told")
		bobTUI.In(t).Key("alt+down") // Alt+Down: the next conversation
		bobTUI.In(t).WaitFor("the conversation", "Message ana", "@ana are you around?")
		bobTUI.In(t).Key("alt+up") // Alt+Up: back to #general
		bobTUI.In(t).WaitFor("#general", "Message #general")
	})
	step(t, "ana attaches a file (Ctrl+U) in #general, bob sees it", func(t *testing.T) {
		anaTUI.In(t).Key("alt+up") // Alt+Up: back to #general
		anaTUI.In(t).WaitFor("#general", "Message #general")
		notes := filepath.Join(ana.places.Home, "notes.txt")
		if err := os.WriteFile(notes, []byte("meeting notes\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		anaTUI.In(t).Key("ctrl+u")
		anaTUI.In(t).WaitFor("the dialog", "Attach a file")
		anaTUI.In(t).Type(notes)
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitFor("the file pending", "📎 notes.txt", "(Shift+Enter sends)")
		anaTUI.In(t).Key("shift+enter")
		bobTUI.In(t).WaitFor("the file", "📎 notes.txt (14 B)")
	})
	step(t, "bob searches (Ctrl+F) and finds the topic's message", func(t *testing.T) {
		bobTUI.In(t).Key("ctrl+f")
		bobTUI.In(t).WaitFor("the search", "Search")
		bobTUI.In(t).Type("release")
		bobTUI.In(t).Key("enter")
		bobTUI.In(t).WaitFor("the hit", "1 found.", "the release notes are in")
		bobTUI.Save("search")
		bobTUI.In(t).Key("escape")
	})
	step(t, "bob mentions ana while she reads another conversation: ana is notified", func(t *testing.T) {
		anaTUI.In(t).Key("alt+down") // Alt+Down: to the direct conversation
		anaTUI.In(t).WaitFor("the direct conversation", "Message bob")
		bobTUI.In(t).WaitFor("#general", "Message #general")
		bobTUI.In(t).Type("@ana the build is green")
		bobTUI.In(t).Key("shift+enter")
		anaTUI.In(t).WaitFor("the notification", "Bob in #general: @ana the build is") // the toast wraps the rest
		anaTUI.Save("notified")
	})
	step(t, "ana turns do-not-disturb on (Ctrl+,), bob sees her busy", func(t *testing.T) {
		anaTUI.In(t).Key("ctrl+,")
		anaTUI.In(t).WaitFor("the account dialog", "Account", "@ana", "Do not disturb…")
		anaTUI.In(t).Click("Do not disturb…")
		anaTUI.In(t).WaitFor("the lengths", "No notifications while it lasts")
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitFor("the status bar", "do not disturb")
		// bob's rail on the direct messages (its @, the first row), where
		// ana's presence shows
		bobTUI.In(t).ClickAt(2, 0)
		bobTUI.In(t).WaitFor("ana busy", "DIRECT MESSAGES", "⊘")
		bobTUI.Save("ana-busy")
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
		anaTUI.In(t).Key("escape")
		anaTUI.In(t).Key("ctrl+,")
		anaTUI.In(t).WaitFor("Settings, Admin's pages in it", "Settings", "Account", "Admin", "People…", "Server…")
		anaTUI.In(t).Click(section+"…")
	}
	var code string
	step(t, "ana's terminal UI: Settings (Ctrl+,) › Invites… makes an invite, its code shown once", func(t *testing.T) {
		adminTUI(t, "Invites")
		anaTUI.In(t).WaitFor("Invites", "Create invite…")
		anaTUI.In(t).Click("Create invite…")
		anaTUI.In(t).WaitFor("the form", "Create an invite", "Good for")
		column, row := 0, 0
		for y, line := range anaTUI.Screen() {
			if at := strings.LastIndex(line, "Create"); at >= 0 && !strings.Contains(line, "Create an invite") {
				column, row = len([]rune(line[:at])), y
			}
		}
		anaTUI.In(t).ClickAt(column+3, row)
		anaTUI.In(t).WaitUntil("the code", func(screen string) bool { code = inviteCode.FindString(screen); return code != "" })
		anaTUI.In(t).Key("escape")
	})
	dee := newPerson(t, "dee", server)
	step(t, "dee's terminal UI: I have an invite… makes her account and signs her in", func(t *testing.T) {
		apptest.Start(top, teamdBinary, apptest.Options{Env: dee.places.Environ(), Args: []string{"--config", dee.config, "serve"}})
		deeTUI := terminal.Start(top, "tui-dee", tuiBinary, terminal.Options{Env: dee.places.Environ(), Args: []string{"--config", dee.config}, Timeout: smokeWait, Redact: redacted})
		deeTUI.In(t).WaitFor("the sign-in screen", "Sign in to comms-chat-team", "I have an invite…")
		deeTUI.In(t).Click("I have an invite…") // the server's address is her settings'

		deeTUI.In(t).WaitFor("the invite's form", "Make my account")
		for _, typed := range []string{code, "dee", "Dee", "dee's own password", "dee's own password"} {
			deeTUI.In(t).Type(typed)
			deeTUI.In(t).Key("enter")
		}
		deeTUI.In(t).WaitFor("dee online", "Acme", "● online", "#general")
		deeTUI.Save("invited")
		if code := deeTUI.In(t).Quit("alt+x"); code != 0 { // Alt+X quits the TUI (the owner, 2026-11-18)
			t.Errorf("tui-dee: ended with %d", code)
		}
	})
	step(t, "ana's terminal UI: Settings › Bridges… adds a feed bridge to a new channel, edits it to another feed, removes it", func(t *testing.T) {
		adminTUI(t, "Bridges")
		anaTUI.In(t).WaitFor("Bridges", "New bridge…")
		anaTUI.In(t).Click("New bridge…")
		anaTUI.In(t).WaitFor("the platforms", "New bridge: the platform", "Web feed")
		anaTUI.In(t).Click("Web feed")
		anaTUI.In(t).Click("Next")
		anaTUI.In(t).WaitFor("the feed's form", "Feed address *", "Replies by default")
		anaTUI.In(t).Type(feeds+"/a.xml")
		anaTUI.In(t).Click("new channel's name")
		anaTUI.In(t).Type("feeds")
		anaTUI.In(t).Click("Save")
		anaTUI.In(t).WaitFor("the bridge listed, working", "#feeds ⇄ feed · working")
		waitOutput(t, "the first feed's entry in #feeds", func() string { return teamdCLI(t, ana, "", "history", "--channel", "feeds") }, "example.invalid/a1")
		anaTUI.Save("bridge-added")
		anaTUI.In(t).Click("Edit…")
		anaTUI.In(t).WaitFor("the editor", "Bridge of #feeds", "Remove…")
		anaTUI.In(t).Key("ctrl+u")
		anaTUI.In(t).Type(feeds+"/b.xml")
		anaTUI.In(t).Click("Save")
		waitOutput(t, "the second feed's entry in #feeds", func() string { return teamdCLI(t, ana, "", "history", "--channel", "feeds") }, "example.invalid/b1")
		anaTUI.In(t).WaitFor("the list again", "#feeds ⇄ feed", "Edit…")
		anaTUI.In(t).Click("Edit…")
		anaTUI.In(t).WaitFor("the editor", "Remove…")
		anaTUI.In(t).Click("Remove…")
		anaTUI.In(t).WaitFor("asked", "Remove the bridge?")
		anaTUI.In(t).Key("tab") // Cancel is the default (R211): Tab to Remove
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitFor("no bridge", "No bridges yet.")
		if list := serverCLI(t, "", "bridge", "list"); strings.Contains(list, "bridge-feed") {
			t.Fatalf("the bridges after remove:\n%s", list)
		}
	})
	step(t, "ana's terminal UI: Settings › Channels… deletes #feeds, its name typed back, her password asked", func(t *testing.T) {
		adminTUI(t, "Channels")
		anaTUI.In(t).WaitFor("Channels", "#feeds ·", "Delete…")
		_, row, _ := anaTUI.Where("#feeds ·")
		line := anaTUI.Screen()[row]
		at := strings.Index(line, "Delete…")
		x := len([]rune(line[:at])) + 3
		anaTUI.In(t).ClickAt(x-1, row)
		anaTUI.In(t).WaitFor("the name asked", "Delete #feeds?", "Type its name")
		anaTUI.In(t).Type("feeds")
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitFor("the password asked", "Confirm it's you")
		anaTUI.In(t).Type(anaPassword)
		anaTUI.In(t).Key("enter")
		anaTUI.In(t).WaitUntil("#feeds gone from the sidebar and Channels", func(screen string) bool {
			for _, line := range strings.Split(screen, "\n") {
				if strings.Contains(line, "#feeds") && !strings.Contains(line, "is deleted") {
					return false
				}
			}
			return strings.Contains(screen, "#news · 1 member") // Channels again, without it
		})
		anaTUI.In(t).Key("escape")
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
		bobTUI.In(t).Key("ctrl+k")
		bobTUI.In(t).WaitFor("the switcher", "Switch to")
		bobTUI.In(t).Type("general")
		bobTUI.In(t).Key("enter")
		bobTUI.In(t).WaitFor("#general", "Message #general")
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
		bobTUI.In(t).WaitUntil("not sent", says("✗ not sent: chatapi: invalid request"))
		bobTUI.In(t).WaitUntil("Escape twice discards", says("Escape twice discards"))
		bobTUI.In(t).Key("escape")
		bobTUI.In(t).WaitUntil("the hint", says("Press Escape again to discard"))
		bobTUI.Save("discard-hint")
		bobTUI.In(t).Key("escape")
		bobTUI.In(t).WaitUntil("discarded", func(screen string) bool { return !says("not sent")(screen) })
		bobTUI.Save("discarded")
	})
	step(t, "both terminal UIs: Ctrl+C and Ctrl+L are no keys (the GUI's keys only); Alt+X quits (the owner, 2026-11-18)", func(t *testing.T) {
		for _, tty := range []*terminal.Terminal{bobTUI, anaTUI} {
			tty.In(t).Key("ctrl+c", "ctrl+l")
		}
		time.Sleep(time.Second)
		for i, tty := range []*terminal.Terminal{bobTUI, anaTUI} {
			name := []string{"tui-bob", "tui-ana"}[i]
			select {
			case <-tty.Ended():
				t.Fatalf("%s: Ctrl+C or Ctrl+L ended the terminal UI", name)
			default:
			}
			if code := tty.In(t).Quit("alt+x"); code != 0 {
				t.Errorf("%s: ended with %d", name, code)
			}
		}
	})
}
