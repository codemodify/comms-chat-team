package gui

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
	"github.com/codemodify/comms-chat-team/internal/clientd"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/server"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	password "goframework.io/auth-password"
	"goframework.io/desktop-ui-widgets/uitest"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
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
	_, anaToken, _ := c.Init(ctx, "Acme", core.NewUser{Handle: "ana", Name: "Ana Ionescu"}, "laptop")
	_, bobToken, _ := c.AddUser(ctx, core.NewUser{Handle: "bob", Name: "Bob Smith"}, "phone")
	s.ana, _ = c.Authenticate(ctx, anaToken)
	s.bob, _ = c.Authenticate(ctx, bobToken)
	s.general, _ = c.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "general", Purpose: "Company-wide news and chat"})
	s.help, _ = c.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired})
	group, _ := c.CreateGroup(ctx, s.ana, chatapi.NewGroup{Name: "Acme Corp"})
	c.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "acme-onboarding", GroupID: group.ID})
	c.JoinChannel(ctx, s.bob, s.general.ID)
	c.JoinChannel(ctx, s.bob, s.help.ID)
	for i, text := range []string{"Morning all. The build machine is back up.", "It was the switch in the cupboard, again.\n**Fixed** with `make power`, _for now_ ~~forever~~: [the notes](https://acme.example/notes)\n> hold the door\n\n- one\n- two"} {
		c.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, Text: text, ClientMsgID: "b" + string(rune('0'+i))})
	}

	address := "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "s.sock"))
	served := server.New(c)
	live := served.Live()
	clients := clienthost.NewClients(clienthost.ClientsConfig{Listen: []string{address}, Admit: server.Admit(c), Kept: server.Kept(c),
		Connected: live.Connected, Disconnected: live.Disconnected},
		protocol.Implement[chatapi.Server](served, chatapi.Version))
	wake.Follow(clients)
	live.Follow(clients)
	s.address, s.bobToken = address, bobToken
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
	if signedOut {
		return s
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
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

type window struct {
	t        *testing.T
	notified []string
	gui      *GUI
	session  *uitest.Session
}

func open(t *testing.T, s *stack) *window {
	c, following := s.connect(t)
	w := &window{t: t}
	// The session runs what the GUI posts, as the application's UI thread
	// would: it is mounted before anything is posted.
	g := New(c, func(work func()) { w.session.Post(work) })
	w.gui = g
	w.session = uitest.Mount(g.Root(), paint2d.XYWH(0, 0, 1280, 760))
	following.Set(g)
	g.SetNotifier(func(title, body string, open func()) { w.notified = append(w.notified, title+": "+body) })
	t.Cleanup(g.Close)
	g.Start()
	return w
}

// waitFor runs posted work until done holds.
func (thisRef *window) waitFor(what string, done func() bool) {
	thisRef.t.Helper()
	if !thisRef.session.Wait(done) {
		thisRef.t.Fatalf("waited too long for %s: title %q, entries %q, channels %d, connection %s",
			what, thisRef.gui.title.Text, thisRef.texts(), len(thisRef.gui.state.Channels), thisRef.gui.state.Connection.State)
	}
}

// texts are the transcript's entries' texts.
func (thisRef *window) texts() []string {
	var texts []string
	for _, e := range thisRef.gui.transcript.entries {
		texts = append(texts, e.text+e.suffix)
	}
	return texts
}

func (thisRef *window) shows(text string) func() bool {
	return func() bool {
		return slices.ContainsFunc(thisRef.texts(), func(t string) bool { return strings.Contains(t, text) })
	}
}

// shot paints the window to a PNG in the test's output folder, when
// COMMS_CHAT_TEAM_SHOTS names one.
func (thisRef *window) shot(name string) {
	folder := os.Getenv("COMMS_CHAT_TEAM_SHOTS")
	if folder == "" {
		return
	}
	thisRef.session.Layout()
	if err := thisRef.session.Paint().WritePNGFile(filepath.Join(folder, name)); err != nil {
		thisRef.t.Fatal(err)
	}
}

func (thisRef *window) typeAndSend(text string) {
	thisRef.session.Focus(thisRef.gui.composer)
	thisRef.session.Type(text)
	thisRef.session.Key(platform.KeyReturn)
}

func TestGUI(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	w := open(t, s)

	w.waitFor("#general and bob's messages", func() bool {
		return w.gui.title.Text == "# general" && w.shows("switch in the cupboard")()
	})
	// A click on a link opens it: found by its tooltip, the address.
	var opened []string
	w.gui.opener = func(url string) { opened = append(opened, url) }
	w.session.Layout()
	w.session.Paint() // the entries laid out, as drawn
	found := false
	transcript := w.gui.transcript
	bounds := transcript.LocalBounds()
	for y := bounds.Min.Y; y < bounds.Max.Y && !found; y += 2 {
		for x := bounds.Min.X; x < bounds.Max.X && !found; x += 4 {
			at := widget.MouseEvent{Pos: paint2d.Pt(x, y), Button: platform.ButtonLeft}
			transcript.MouseMove(at)
			if transcript.Tooltip() == "https://acme.example/notes" {
				transcript.MousePress(at)
				transcript.MouseRelease(at)
				found = true
			}
		}
	}
	if !found || !slices.Equal(opened, []string{"https://acme.example/notes"}) {
		t.Fatalf("the link: found %v, opened %v", found, opened)
	}
	if transcript.Selected() != "" {
		t.Fatalf("the link's message selected: %q", transcript.Selected())
	}
	if got := w.gui.rowText(0); got != "# general" {
		t.Fatalf("the first channel: %q", got)
	}
	w.shot("1-general.png")

	// Sending with Return.
	w.typeAndSend("hi from the desktop")
	w.waitFor("the message posted", func() bool {
		page, _ := s.core.History(ctx, s.ana, chatapi.HistoryQuery{ChannelID: s.general.ID})
		return len(page.Messages) == 3 && page.Messages[2].Text == "hi from the desktop"
	})
	w.waitFor("the message shown", w.shows("hi from the desktop"))
	if w.gui.composer.Text != "" {
		t.Fatalf("the composer kept %q", w.gui.composer.Text)
	}

	// bob reads it: a read receipt under it.
	s.core.MarkRead(ctx, s.bob, chatapi.ReadMark{ChannelID: s.general.ID, Seq: 3})
	w.waitFor("seen by bob", func() bool {
		return slices.ContainsFunc(w.gui.transcript.entries, func(e entry) bool { return strings.Contains(e.note, "✓ Seen by Bob Smith") })
	})

	// A message from bob comes in live.
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, Text: "Lunch at noon?", ClientMsgID: "b9"})
	w.waitFor("bob's live message", w.shows("Lunch at noon?"))

	// A thread: select bob's last message (Up selects the newest in sight:
	// a frame is drawn first), Return opens its thread.
	w.session.Layout()
	w.session.Paint()
	w.session.Focus(w.gui.transcript)
	w.session.Key(platform.KeyUp)
	if id := w.gui.transcript.selectedID(); id == "" {
		t.Fatal("Up selected nothing")
	}
	w.session.Key(platform.KeyReturn)
	w.waitFor("a new thread", func() bool { return strings.Contains(w.gui.title.Text, "new thread") })
	w.typeAndSend("Count me in")
	w.waitFor("the thread made and opened", func() bool {
		return strings.Contains(w.gui.title.Text, "Lunch at noon?") && w.shows("Count me in")()
	})
	if !w.gui.transcript.entries[0].root || w.gui.transcript.entries[0].text != "Lunch at noon?" {
		t.Fatalf("the thread's root is not first: %+v", w.gui.transcript.entries)
	}
	w.shot("2-thread.png")
	w.gui.openTopic("")
	w.waitFor("the reply count under the root", func() bool {
		return slices.ContainsFunc(w.gui.transcript.entries, func(e entry) bool { return e.note == "↳ 1 reply" })
	})

	// #support asks for a topic.
	w.gui.step(1, false) // the next channel: #support
	w.waitFor("#support", func() bool { return w.gui.title.Text == "# support" })
	w.typeAndSend("The invoice total is wrong")
	w.waitFor("the topic dialog", func() bool { return w.session.Host.Overlay() != nil })
	w.session.Type("Billing")
	w.session.Key(platform.KeyReturn)
	w.waitFor("the topic made", func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 1 && topics[0].Title == "Billing" && strings.Contains(w.gui.title.Text, "Billing")
	})
	w.waitFor("the message in the topic", w.shows("The invoice total is wrong"))
	w.shot("3-topic.png")

	// A reaction, an edit (Up in the empty composer), a delete.
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" && w.shows("Lunch at noon?")() })
	w.session.Focus(w.gui.transcript)
	w.session.Key(platform.KeyUp)
	w.gui.act("thumbsup", w.gui.transcript.selectedID())
	w.waitFor("the reaction shown", func() bool {
		return slices.ContainsFunc(w.gui.transcript.entries, func(e entry) bool { return strings.Contains(e.note, "👍 1") })
	})
	w.session.Focus(w.gui.composer)
	w.session.Key(platform.KeyUp)
	w.waitFor("the edit dialog", func() bool { return w.session.Host.Overlay() != nil })
	for range len("hi from the desktop") {
		w.session.Key(platform.KeyBackspace)
	}
	w.session.Type("hi from the desktop, edited")
	w.session.Key(platform.KeyReturn)
	w.waitFor("the edit shown", func() bool { return slices.Contains(w.texts(), "hi from the desktop, edited  (edited)") })
	w.shot("6-reacted-edited.png")

	// A mention, while another channel is open: a desktop notification.
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.help.ID, TopicTitle: "Billing", Text: "@ana it was the tax rate", ClientMsgID: "b10"})
	w.waitFor("the notification", func() bool { return slices.Contains(w.notified, "Bob Smith in #support: @ana it was the tax rate") })

	// A direct message: the dialog, a handle; bob's reply in it.
	w.gui.newDirect()
	w.session.Type("@bob")
	w.session.Key(platform.KeyReturn)
	w.waitFor("the conversation open", func() bool { return w.gui.title.Text == "@ Bob Smith" })
	w.typeAndSend("are you around?")
	dm, err := s.core.OpenDirect(ctx, s.bob, []string{s.ana.UserID})
	if err != nil {
		t.Fatal(err)
	}
	w.waitFor("ana's message", w.shows("are you around?"))
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: dm.ID, Text: "yes, what's up?", ClientMsgID: "d1"})
	w.waitFor("bob's reply", w.shows("yes, what's up?"))
	if !slices.ContainsFunc(w.gui.rows, func(r sideRow) bool { return r.group == "Direct messages" }) {
		t.Fatal("no Direct messages section")
	}
	if slices.ContainsFunc(w.notified, func(n string) bool { return strings.Contains(n, "what's up") }) {
		t.Fatal("notified of a message in the conversation open")
	}
	w.shot("5-direct.png")

	// Search: the dialog, Return, the results; Return on one opens it.
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general again", func() bool { return w.gui.title.Text == "# general" })
	w.gui.search()
	w.session.Type("invoice")
	w.session.Key(platform.KeyReturn)
	w.waitFor("a result", func() bool { return w.gui.searchList != nil && w.gui.searchList.Count == 1 })
	if got := w.gui.searchList.ItemText(0); !strings.Contains(got, "#support") || !strings.Contains(got, "The invoice total is wrong") {
		t.Fatalf("the result: %q", got)
	}
	w.shot("4-search.png")
	w.gui.searchList.OnActivate(0)
	w.waitFor("the topic opened from the result", func() bool {
		return strings.Contains(w.gui.title.Text, "# support") && strings.Contains(w.gui.title.Text, "Billing")
	})

	// A file: attached, sent with Return, shown, saved.
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	notes := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notes, []byte("meeting notes\n"), 0o600)
	w.gui.attachPath(notes)
	w.waitFor("the file attached", func() bool { return len(w.gui.pending) == 1 })
	w.session.Focus(w.gui.composer)
	w.session.Key(platform.KeyReturn)
	w.waitFor("the file shown", func() bool {
		return slices.ContainsFunc(w.gui.transcript.entries, func(e entry) bool { return strings.Contains(e.note, "📎 notes.txt (14 B)") })
	})
	downloads := t.TempDir()
	t.Setenv("XDG_DOWNLOAD_DIR", downloads)
	for _, m := range w.gui.messages {
		if len(m.Files) == 1 {
			w.gui.act("save", m.ID)
		}
	}
	w.waitFor("the file saved", func() bool {
		data, _ := os.ReadFile(filepath.Join(downloads, "notes.txt"))
		return string(data) == "meeting notes\n"
	})
	w.shot("8-file.png")

	// A bridged channel: internal notes by default, Ctrl+P for public
	// replies, which go to the platform's queue.
	social, _ := s.core.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "social"})
	account, err := s.core.AddBridge(ctx, s.ana, core.NewBridge{ChannelID: social.ID, Connector: "bridge-fake"})
	if err != nil {
		t.Fatal(err)
	}
	s.core.ApplyInbound(ctx, account.ID, bridgeapi.Batch{Cursor: "2", Events: []bridgeapi.Inbound{
		{Kind: bridgeapi.KindPost, ID: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "v2 is out"},
		{Kind: bridgeapi.KindComment, ID: "c1", Parent: "p1", Author: bridgeapi.Author{ID: "u1", Handle: "alice", Name: "Alice"}, Text: "Does it import from v1?"},
	}})
	w.waitFor("#social in the list", func() bool { return channelIn(w.gui.state, social.ID) != nil })
	w.gui.openChannel(social.ID)
	w.waitFor("the bridged channel", func() bool { return strings.Contains(w.gui.subtitle.Text, "Internal notes") && len(w.gui.topics) == 1 })
	w.gui.openTopic(w.gui.topics[0].ID)
	w.gui.togglePublic()
	if !strings.Contains(w.gui.subtitle.Text, "PUBLIC") {
		t.Fatalf("after Ctrl+P: %q", w.gui.subtitle.Text)
	}
	w.typeAndSend("Yes, it does.")
	w.waitFor("the public reply queued", func() bool {
		job, found, _ := s.core.NextOutbound(ctx, account.ID)
		return found && job.Parent == "p1" && job.Text == "Yes, it does."
	})
	w.waitFor("the reply shown", w.shows("Yes, it does."))
	w.shot("7-bridged.png")
}
