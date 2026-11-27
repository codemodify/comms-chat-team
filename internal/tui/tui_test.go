package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/bridges"
	"github.com/codemodify/comms-chat-team/internal/bridges/fake"
	"github.com/codemodify/comms-chat-team/internal/clientd"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/server"
	client "goframework.io/app-plugin/client"
	spec "goframework.io/app-spec"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/kit/pluginhost"
	"goframework.io/app-spec/protocol"
	password "goframework.io/auth-password"
	"goframework.io/terminal-ui/uitest"
	disk "goframework.io/vfs-source-disk"
)

// stack is a server with an org, and ana's client daemon connected to it.
type stack struct {
	core          *core.Core
	ana, bob      core.Actor
	general, help chatapi.Channel
	daemon        *clientd.Daemon
	address       string // the server's
	bobToken      string
}

func newStack(t *testing.T) *stack {
	t.Helper()
	return newStackWith(t, false)
}

// newStackWith is newStack, ana's daemon signed out when signedOut says so
// (ana's password then "correct horse").
func newStackWith(t *testing.T, signedOut bool) *stack {
	t.Helper()
	ctx := context.Background()
	wake := &server.Wake{}
	blobs, err := disk.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	c, err := core.Open(filepath.Join(t.TempDir(), "server.db"), core.Options{Appended: wake.Appended, Blobs: blobs,
		Passwords: password.Policy{Memory: 1024, Passes: 1, Lanes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	s := &stack{core: c}
	_, anaToken, err := c.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, bobToken, _ := c.AddUser(ctx, core.NewUser{Handle: "bob"}, "phone")
	s.ana, _ = c.Authenticate(ctx, anaToken)
	s.bob, _ = c.Authenticate(ctx, bobToken)
	s.general, _ = c.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "general", Purpose: "everything"})
	s.help, _ = c.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired})
	c.JoinChannel(ctx, s.bob, s.general.ID)
	if _, err := c.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, Text: "hello from bob", ClientMsgID: "b1"}); err != nil {
		t.Fatal(err)
	}

	address := "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "s.sock"))
	// The bridges: the fake connector, compiled in (Admin › Bridges).
	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{{Name: fake.Name, InProcess: fake.Definition(), Required: true}}})
	if err := plugins.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { plugins.Stop(context.Background()) })
	host := bridges.New(c, bridges.PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }, List: plugins.Names,
		Caller: func(name string) protocol.Caller { return plugins.Named(name) }}, nil)
	served := server.NewWith(c, server.Options{Bridges: host, Info: chatapi.ServerInfo{Version: "test", MCP: "http://127.0.0.1:7483/mcp"}})
	live := served.Live()
	clients := clienthost.NewClients(clienthost.ClientsConfig{Listen: []string{address}, Admit: server.Admit(c), Kept: server.Kept(c),
		Connected: live.Connected, Disconnected: live.Disconnected},
		protocol.Implement[chatapi.Server](served, chatapi.Version))
	wake.Follow(clients)
	live.Follow(clients)
	s.address = address
	if err := clients.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clients.Stop(context.Background()) })

	token := anaToken
	if signedOut {
		token = ""
		if err := c.ResetPassword(ctx, "ana", "correct horse"); err != nil {
			t.Fatal(err)
		}
	}
	s.daemon, err = clientd.Open(clientd.Options{Cache: filepath.Join(t.TempDir(), "client.db"), Server: address, Token: token, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.daemon.Close() })
	s.daemon.Start()
	s.bobToken = bobToken
	if signedOut {
		return s
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		state, _ := s.daemon.State(ctx)
		if state.Connection.State == clientapi.Online {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the client daemon did not come online")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return s
}

// connect serves the client daemon to the UIs over a Unix socket, as
// comms-chat-teamd does, and connects a UI to it: its client, and the
// Following to set the UI on.
func (thisRef *stack) connect(t *testing.T) (clientapi.Client, *clientapi.Following) {
	t.Helper()
	address := "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "ui.sock"))
	uis := thisRef.daemon.Clients(clienthost.ClientsConfig{Listen: []string{address}, Local: true})
	if err := uis.Start(context.Background(), protocol.Info{Name: "comms-chat-teamd", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { uis.Stop(context.Background()) })
	following := &clientapi.Following{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "ui", Version: "test", Reconnect: true,
		Reload: following.Reload, Connected: following.Connected}, following.Parts()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	return clientapi.NewClient(connection), following
}

func (thisRef *stack) texts(t *testing.T, channel string) []string {
	t.Helper()
	page, err := thisRef.core.History(context.Background(), thisRef.ana, chatapi.HistoryQuery{ChannelID: channel})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, message := range page.Messages {
		texts = append(texts, message.Text)
	}
	return texts
}

func shows(driver *uitest.Driver, texts ...string) func() bool {
	return func() bool {
		screen := driver.Screen()
		for _, text := range texts {
			if !strings.Contains(screen, text) {
				return false
			}
		}
		return true
	}
}

func TestTUI(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	driver := uitest.NewDriver(t, uitest.Size(120, 30))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", driver.Screen())
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()

	// The first screen: the org, the channels, #general open with bob's
	// message, the connection.
	driver.Wait(shows(driver, "Acme", "#general", "#support", "hello from bob", "@bob", "● online", "everything"))
	t.Logf("the first screen:\n%s", driver.Screen())

	// Sending.
	driver.Type("hi team")
	driver.Press("shift+enter")
	driver.Wait(func() bool { texts := s.texts(t, s.general.ID); return len(texts) == 2 && texts[1] == "hi team" })
	driver.Wait(shows(driver, "@ana", "hi team"))

	// bob reads it: a read receipt.
	if err := s.core.MarkRead(ctx, s.bob, chatapi.ReadMark{ChannelID: s.general.ID, Seq: 2}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "✓ seen by @bob"))

	// bob's next message comes in live.
	if _, err := s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, Text: "live from bob", ClientMsgID: "b2"}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "live from bob"))

	// #support asks for a topic.
	driver.Press("alt+down")
	driver.Wait(shows(driver, "asks for a topic"))
	driver.Type("the invoice is wrong")
	driver.Press("shift+enter")
	driver.Wait(shows(driver, "Topic"))
	driver.Type("Billing")
	driver.Press("enter")
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 1 && topics[0].Title == "Billing" && topics[0].Replies == 1
	})
	driver.Wait(shows(driver, "#support › Billing", "the invoice is wrong"))
	t.Logf("#support's topic:\n%s", driver.Screen())

	// Back to #general, and a thread from bob's live message.
	driver.Press("escape")
	driver.Press("alt+up")
	driver.Wait(shows(driver, "live from bob"))
	view.pane.Focus()
	driver.Press("up", "enter")
	driver.Wait(shows(driver, "new thread"))
	driver.Type("replying in a thread")
	driver.Press("shift+enter")
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.general.ID})
		return len(topics) == 1 && topics[0].RootID != "" && topics[0].Replies == 1
	})
	driver.Wait(shows(driver, "› live from bob", "replying in a thread", "the thread"))
	driver.Press("escape")
	driver.Wait(shows(driver, "↳ 1 reply"))
	t.Logf("#general with a thread:\n%s", driver.Screen())

	// A reaction (the GUI's Ctrl+Shift+Y on a selected message), an edit
	// (Up in the empty composer), a delete (Ctrl+Shift+D, confirmed).
	view.pane.Focus()
	driver.Press("up", "ctrl+shift+y")
	driver.Wait(func() bool {
		page, _ := s.core.History(ctx, s.ana, chatapi.HistoryQuery{ChannelID: s.general.ID})
		for _, m := range page.Messages {
			if m.Text == "live from bob" {
				return len(m.Reactions) == 1 && m.Reactions[0].Emoji == "👍"
			}
		}
		return false
	})
	driver.Wait(shows(driver, "👍"))
	view.composer.Focus()
	driver.Press("up")
	driver.Wait(shows(driver, "Edit"))
	driver.Press("ctrl+u")
	driver.Type("hi team, edited")
	driver.Press("enter")
	driver.Wait(shows(driver, "(edited) hi team, edited"))
	view.pane.Focus()
	for _, m := range view.messages {
		if m.Text == "hi team, edited" {
			view.pane.SetSelected(m.ID)
		}
	}
	driver.Press("ctrl+shift+d")
	driver.Wait(shows(driver, "Delete for everyone?"))
	driver.Press("enter") // Cancel is the default (R211): nothing goes
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "Delete for everyone?") })
	if texts := s.texts(t, s.general.ID); !slices.Contains(texts, "hi team, edited") {
		t.Fatalf("Enter on Delete for everyone? deleted it: %q", texts)
	}
	driver.Press("ctrl+shift+d")
	driver.Wait(shows(driver, "Delete for everyone?"))
	driver.Press("tab", "enter")
	// a deleted message leaves nothing behind (the GUI's rule)
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "hi team, edited") })
	t.Logf("reacted, edited, deleted:\n%s", driver.Screen())
	view.composer.Focus()

	// A mention, while another channel is open: a toast.
	driver.Press("alt+down")
	driver.Wait(shows(driver, "asks for a topic"))
	if _, err := s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, Text: "@ana can you check the build?", ClientMsgID: "b3"}); err != nil {
		t.Fatal(err)
	}
	// bob has no name: the title is his handle (goframework-gaps.md #9,
	// once thought the toast's: it is drawn whole).
	driver.Wait(shows(driver, "@bob in #general: @ana can you"))
	t.Logf("a mention's toast:\n%s", driver.Screen())
	driver.Press("alt+up")

	// A direct message: Ctrl+D, a handle; bob's reply comes in it.
	driver.Press("ctrl+o")
	driver.Wait(shows(driver, "New direct message"))
	driver.Type("@bob")
	driver.Press("enter")
	driver.Wait(shows(driver, "Message bob"))
	driver.Type("are you around?")
	driver.Press("shift+enter")
	var dm chatapi.Channel
	driver.Wait(func() bool {
		var err error
		dm, err = s.core.OpenDirect(ctx, s.bob, []string{s.ana.UserID})
		texts := s.texts(t, dm.ID)
		return err == nil && len(texts) == 1 && texts[0] == "are you around?"
	})
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: dm.ID, Text: "yes, what's up?", ClientMsgID: "d1"})
	driver.Wait(shows(driver, "@bob yes, what's up?"))
	t.Logf("a direct message:\n%s", driver.Screen())
	driver.Press("alt+up") // back among the channels

	// Search: Ctrl+F puts the keyboard in the rail's search pane; words,
	// Enter; the results in the conversation's place, Enter opens one.
	driver.Press("ctrl+f")
	driver.Wait(shows(driver, "Search"))
	driver.Type("invoice")
	driver.Press("enter")
	driver.Wait(shows(driver, "1 found.", "#support · @ana", "the invoice is wrong"))
	t.Logf("search:\n%s", driver.Screen())
	driver.Press("down", "enter")
	driver.Wait(shows(driver, "#support › Billing"))
	clickRail(driver, view, paneChannels)
	// A file: Ctrl+U, its path; Shift+Enter sends it; Ctrl+Shift+S on the
	// message saves it.
	view.openChannel(s.general.ID)
	driver.Wait(shows(driver, "#general  —  everything"))
	notes := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notes, []byte("meeting notes\n"), 0o600)
	driver.Press("ctrl+u")
	driver.Wait(shows(driver, "Attach a file"))
	driver.Type(notes)
	driver.Press("enter")
	driver.Wait(shows(driver, "📎 notes.txt", "(Shift+Enter sends)"))
	driver.Press("shift+enter")
	driver.Wait(shows(driver, "📎 notes.txt (14 B)"))
	downloads := t.TempDir()
	t.Setenv(attach.EnvDownloads, downloads)
	view.pane.Focus()
	for _, m := range view.messages {
		if len(m.Files) == 1 {
			view.pane.SetSelected(m.ID)
		}
	}
	driver.Press("ctrl+shift+s")
	driver.Wait(func() bool {
		data, _ := os.ReadFile(filepath.Join(downloads, "notes.txt"))
		return string(data) == "meeting notes\n"
	})
	view.composer.Focus()

	// A bridged channel: marked, internal notes by default, Ctrl+P for
	// public replies, which go to the platform's queue.
	social, _ := s.core.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "social"})
	account, err := s.core.AddBridge(ctx, s.ana, core.NewBridge{ChannelID: social.ID, Connector: "bridge-fake"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.core.ApplyInbound(ctx, account.ID, bridgeapi.Batch{Cursor: "2", Events: []bridgeapi.Inbound{
		{Kind: bridgeapi.KindPost, ID: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "v2 is out"},
		{Kind: bridgeapi.KindComment, ID: "c1", Parent: "p1", Author: bridgeapi.Author{ID: "u1", Handle: "alice", Name: "Alice"}, Text: "Does it import from v1?"},
	}}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "#social ⇄"))
	view.openChannel(social.ID)
	driver.Wait(shows(driver, "internal notes (Ctrl+P: public replies)", "Does it import from"))
	view.openTopic(view.topics[0].ID)
	driver.Press("ctrl+p")
	driver.Wait(shows(driver, "REPLIES ARE PUBLIC"))
	driver.Type("Yes, it does.")
	driver.Press("shift+enter")
	driver.Wait(func() bool {
		job, found, _ := s.core.NextOutbound(ctx, account.ID)
		return found && job.Parent == "p1" && job.Text == "Yes, it does."
	})
	driver.Wait(shows(driver, "‹⇄ public› Yes, it does."))
	t.Logf("a bridged channel:\n%s", driver.Screen())

	if texts := s.texts(t, s.general.ID); len(texts) != 6 {
		t.Fatalf("#general on the server: %q", texts)
	}
}
