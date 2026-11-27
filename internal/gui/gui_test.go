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
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/clientd"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/server"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	password "goframework.io/auth-password"
	_ "goframework.io/desktop-ui-text-complex" // emoji and fallback faces in the pictures, as the program has them
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui-widgets/uitest"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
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
	w.session = uitest.Mount(g.Root(), paint2d.XYWH(0, 0, 1200, 700))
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
		thisRef.t.Fatalf("waited too long for %s: title %q, entries %q, channels %d, connection %s, panel %d, view %d",
			what, thisRef.gui.title.Text, thisRef.texts(), len(thisRef.gui.state.Channels), thisRef.gui.state.Connection.State, thisRef.gui.panel, thisRef.gui.view)
	}
}

// texts are the transcript's entries' texts.
func (thisRef *window) texts() []string {
	var texts []string
	for _, e := range thisRef.gui.transcript.entries {
		text := e.text
		if e.edited {
			text += " (edited)"
		}
		texts = append(texts, text)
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

// key presses a key as the window does: the widget with the keyboard and
// its parents first, then the window's shortcuts.
func (thisRef *window) key(e widget.KeyEvent) {
	thisRef.t.Helper()
	for c := thisRef.session.Host.Focus(); c != nil; c = c.Parent() {
		if c.KeyPress(e) {
			return
		}
	}
	thisRef.gui.root.(*root).HandleAcceleratorKey(e)
}

func (thisRef *window) shortcut(binding string) {
	thisRef.t.Helper()
	b, err := widget.ParseKey(binding)
	if err != nil {
		thisRef.t.Fatal(err)
	}
	thisRef.key(widget.KeyEvent{Key: b.Key, Mods: b.Mods, Rune: platform.KeyChar(b.Key)})
}

// typeAndSend writes text in the composer and sends it: Shift+Enter.
func (thisRef *window) typeAndSend(text string) {
	thisRef.session.Focus(thisRef.gui.composer)
	thisRef.session.Type(text)
	thisRef.key(widget.KeyEvent{Key: platform.KeyReturn, Mods: platform.ModShift})
}

func (thisRef *window) noted(text string) func() bool {
	return func() bool {
		return slices.ContainsFunc(thisRef.gui.transcript.entries, func(e entry) bool { return strings.Contains(e.note(), text) })
	}
}

func (thisRef *window) messageID(text string) string {
	for _, m := range thisRef.gui.messages {
		if strings.Contains(m.Text, text) {
			return m.ID
		}
	}
	thisRef.t.Fatalf("no message %q", text)
	return ""
}

func TestGUI(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	w := open(t, s)

	w.waitFor("#general and bob's messages", func() bool {
		return w.gui.title.Text == "# general" && w.shows("switch in the cupboard")()
	})
	if w.gui.rowText(0) != "Channels" || !strings.HasPrefix(w.gui.rowText(1), "# general") {
		t.Fatalf("the sidebar's first rows: %q, %q", w.gui.rowText(0), w.gui.rowText(1))
	}
	if !w.gui.adminButton.Visible() || w.gui.windowTitle != "Acme · comms-chat-team" {
		t.Fatalf("the title bar: admin %v, title %q", w.gui.adminButton.Visible(), w.gui.windowTitle)
	}
	if w.gui.details.Visible() || w.gui.problemBar.Visible() {
		t.Fatal("the details panel or the problem strip shows at the start")
	}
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
	// the pointer over a message: its hover bar
	if acts := w.gui.barActions(transcript, transcript.hover); transcript.hover == "" || len(acts) < 5 || acts[0].Text != "👍" {
		t.Fatalf("no hover bar for the message under the pointer (hover %q)", transcript.hover)
	}
	w.shot("1-general.png")
	transcript.MouseExit()

	// Enter is a new line, Shift+Enter sends.
	w.session.Focus(w.gui.composer)
	w.session.Type("hi from")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.session.Type("the desktop")
	if w.gui.composer.Text != "hi from\nthe desktop" {
		t.Fatalf("Enter in the composer: %q", w.gui.composer.Text)
	}
	w.key(widget.KeyEvent{Key: platform.KeyReturn, Mods: platform.ModShift})
	w.waitFor("the message posted", func() bool {
		page, _ := s.core.History(ctx, s.ana, chatapi.HistoryQuery{ChannelID: s.general.ID})
		return len(page.Messages) == 3 && page.Messages[2].Text == "hi from\nthe desktop"
	})
	w.waitFor("the message shown", w.shows("the desktop"))
	if w.gui.composer.Text != "" {
		t.Fatalf("the composer kept %q", w.gui.composer.Text)
	}

	// bob reads it: a read receipt under it.
	s.core.MarkRead(ctx, s.bob, chatapi.ReadMark{ChannelID: s.general.ID, Seq: 3})
	w.waitFor("seen by bob", w.noted("✓ Seen by Bob Smith"))

	// A message from bob comes in live.
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, Text: "Lunch at noon?", ClientMsgID: "b9"})
	w.waitFor("bob's live message", w.shows("Lunch at noon?"))

	// A thread, in the details panel: Up selects the newest message (a frame
	// is drawn first), Return opens its thread; its own composer replies.
	w.session.Layout()
	w.session.Paint()
	w.session.Focus(w.gui.transcript)
	w.session.Key(platform.KeyUp)
	if id := w.gui.transcript.selectedID(); id == "" {
		t.Fatal("Up selected nothing")
	}
	w.session.Key(platform.KeyReturn)
	w.waitFor("the thread panel", func() bool { return w.gui.panel == panelThread && w.gui.details.Visible() })
	if w.session.Host.Focus() != w.gui.threadComposer {
		t.Fatal("the thread's composer has not the keyboard")
	}
	w.session.Type("Count me in")
	w.key(widget.KeyEvent{Key: platform.KeyReturn, Mods: platform.ModShift})
	w.waitFor("the thread made", func() bool {
		return w.gui.threadTopic != "" && slices.ContainsFunc(w.gui.threadView.entries, func(e entry) bool { return e.text == "Count me in" })
	})
	if !w.gui.threadView.entries[0].root || w.gui.threadView.entries[0].text != "Lunch at noon?" {
		t.Fatalf("the thread's first message is not first: %+v", w.gui.threadView.entries)
	}
	w.shot("2-thread.png")
	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	w.waitFor("the panel closed, the reply counted", func() bool { return w.gui.panel == panelNone && w.noted("1 reply")() })
	if w.shows("Count me in")() {
		t.Fatal("the thread's reply shows in the channel")
	}

	// #support keeps every message in a topic: it opens on its topic list,
	// the composer asks the topic first.
	w.gui.step(1, false)
	w.waitFor("#support's topic list", func() bool {
		return w.gui.title.Text == "# support" && w.gui.topicListShown() && w.gui.topicField.Visible()
	})
	w.shot("3-topics-empty.png")
	w.session.Focus(w.gui.topicField)
	w.session.Type("Billing")
	w.typeAndSend("The invoice total is wrong")
	w.waitFor("the topic made and opened on the right, the topic list kept", func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 1 && topics[0].Title == "Billing" && w.gui.panel == panelThread && w.gui.detailsTitle.Text == "Billing" &&
			w.gui.topicListShown() && slices.ContainsFunc(w.gui.threadView.entries, func(e entry) bool { return e.text == "The invoice total is wrong" })
	})
	w.shot("3-topic.png")
	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	w.waitFor("the panel closed, the topic listed", func() bool { return w.gui.panel == panelNone && w.gui.topicListShown() && w.gui.topicList.Count == 1 })
	w.shot("3-topic-list.png")

	// A reaction, an edit in place (Up in the empty composer), a delete
	// asked beside the message.
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" && w.shows("Lunch at noon?")() })
	w.session.Layout()
	w.session.Paint()
	w.gui.transcript.SetSelected(w.messageID("Lunch at noon?"))
	w.shortcut("ctrl+shift+y")
	w.waitFor("the reaction shown", func() bool {
		return slices.ContainsFunc(w.gui.transcript.entries, func(e entry) bool {
			return len(e.reactions) == 1 && e.reactions[0].emoji == "👍" && e.reactions[0].mine
		})
	})
	w.session.Focus(w.gui.composer)
	w.key(widget.KeyEvent{Key: platform.KeyUp})
	w.waitFor("the editor over the message", func() bool { return w.session.Host.Popup() != nil })
	editor, ok := w.session.Host.Focus().(*composerArea)
	if !ok || editor.Text != "hi from\nthe desktop" {
		t.Fatalf("the editor: %T", w.session.Host.Focus())
	}
	editor.SetText("hi from the desktop, edited")
	w.shot("4-editing.png")
	w.key(widget.KeyEvent{Key: platform.KeyReturn, Mods: platform.ModShift})
	w.waitFor("the edit shown", func() bool { return slices.Contains(w.texts(), "hi from the desktop, edited (edited)") })
	w.session.Layout()
	w.session.Paint()
	w.gui.transcript.SetSelected(w.messageID("edited"))
	w.shortcut("ctrl+shift+d")
	w.waitFor("the delete asked", func() bool { return w.session.Host.Popup() != nil })
	w.shot("4-delete.png")
	// Cancel is the default (R211): the keyboard to Delete, then Return
	widget.Walk(w.gui.pop.Popover, func(c widget.Component) {
		if b, ok := c.(*widgets.Button); ok && b.Text == "Delete" {
			w.session.Focus(b)
		}
	})
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the message gone, no trace left", func() bool { return !w.shows("hi from the desktop")() && !w.shows("deleted")() })
	w.shot("4-reacted.png")

	// A click on a message opens its thread on the right, a new one when it
	// has none, the panel at half the width; the divider's place is kept.
	w.session.Layout()
	w.session.Paint()
	morning := w.messageID("Morning all")
	box, drawn := w.gui.transcript.boxes[morning]
	if !drawn {
		t.Fatal("the first message is not drawn")
	}
	at := widget.MouseEvent{Pos: paint2d.Pt(box.Min.X+style.Dip(w.gui.transcript.Look(), float32(w.gui.transcript.Gutter))+60, box.Min.Y+box.Dy()/2), Button: platform.ButtonLeft}
	w.gui.transcript.MouseMove(at)
	w.gui.transcript.MousePress(at)
	w.gui.transcript.MouseRelease(at)
	w.waitFor("its thread on the right, at half the width", func() bool {
		return w.gui.panel == panelThread && w.gui.threadOf == morning && w.gui.panelSplit.Ratio == 0.5 &&
			len(w.gui.threadView.entries) == 1 && w.gui.threadView.entries[0].root
	})
	w.shot("4-clicked-thread.png")
	w.gui.panelSplit.SetRatio(0.6)
	if w.gui.ui.PanelRatio != 0.6 {
		t.Fatalf("the divider's place not kept: %v", w.gui.ui.PanelRatio)
	}
	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	w.waitFor("closed", func() bool { return w.gui.panel == panelNone })

	// The rail: the channels pane holds no direct messages; Direct messages
	// and Search are their own panes; Ctrl+F opens Search.
	for i := 0; i < w.gui.dmStart; i++ {
		if w.gui.rows[i].section == sectionDirect || w.gui.rows[i].channel != nil && w.gui.rows[i].channel.Direct {
			t.Fatal("a direct message in the channels pane")
		}
	}
	w.gui.showPane(paneDirect)
	w.shot("rail-direct.png")
	w.shortcut("ctrl+f")
	if w.gui.pane != paneSearch || w.session.Host.Focus() != w.gui.search {
		t.Fatal("Ctrl+F did not open the search pane with the keyboard in its field")
	}
	w.gui.showPane(paneChannels)

	// A mention, while another channel is open: a desktop notification.
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.help.ID, TopicTitle: "Billing", Text: "@ana it was the tax rate", ClientMsgID: "b10"})
	w.waitFor("the notification", func() bool { return slices.Contains(w.notified, "Bob Smith in #support: @ana it was the tax rate") })
	w.waitFor("the mention in the sidebar", func() bool {
		return slices.ContainsFunc(w.gui.rows, func(r sideRow) bool {
			return r.channel != nil && r.channel.Name == "support" && r.channel.Mentions == 1
		})
	})

	// A direct message: + on its section (Ctrl+O), a handle; bob's reply.
	w.shortcut("ctrl+o")
	w.waitFor("the people picker", func() bool { return w.session.Host.Overlay() != nil })
	w.session.Type("@bob")
	w.key(widget.KeyEvent{Key: platform.KeyReturn}) // the handle a token
	w.shot("5-new-message.png")
	w.key(widget.KeyEvent{Key: platform.KeyReturn}) // nothing pending: Open
	w.waitFor("the conversation open", func() bool { return w.gui.title.Text == "Bob Smith" })
	w.typeAndSend("are you around?")
	dm, err := s.core.OpenDirect(ctx, s.bob, []string{s.ana.UserID})
	if err != nil {
		t.Fatal(err)
	}
	w.waitFor("ana's message", w.shows("are you around?"))
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: dm.ID, Text: "yes, what's up?", ClientMsgID: "d1"})
	w.waitFor("bob's reply", w.shows("yes, what's up?"))
	if !slices.ContainsFunc(w.gui.rows, func(r sideRow) bool { return r.section == sectionDirect }) {
		t.Fatal("no Direct messages section")
	}
	if slices.ContainsFunc(w.notified, func(n string) bool { return strings.Contains(n, "what's up") }) {
		t.Fatal("notified of a message in the conversation open")
	}
	w.shot("5-direct.png")

	// Search: the title bar's field (Ctrl+F), Return, the results in the
	// conversation's place; one opens where it is.
	w.gui.openChannel(s.general.ID)
	w.shortcut("ctrl+f")
	if w.session.Host.Focus() != w.gui.search {
		t.Fatal("Ctrl+F did not put the keyboard in the search field")
	}
	w.session.Type("invoice")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("a result", func() bool { return w.gui.view == viewSearch && w.gui.searchList.Count == 1 })
	if got := w.gui.hitText(0); !strings.Contains(got, "#support") || !strings.Contains(got, "The invoice total is wrong") {
		t.Fatalf("the result: %q", got)
	}
	w.shot("6-search.png")
	w.gui.searchList.OnActivate(0)
	w.waitFor("the topic opened from the result, on the right", func() bool {
		return w.gui.view == viewChat && w.gui.title.Text == "# support" && w.gui.panel == panelThread && w.gui.detailsTitle.Text == "Billing"
	})

	// A file: attached (a chip), sent with Shift+Enter, shown, saved.
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	notes := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notes, []byte("meeting notes\n"), 0o600)
	w.gui.attachPath(notes)
	w.waitFor("the file attached", func() bool { return len(w.gui.pending) == 1 && w.gui.chips.Len() == 1 })
	w.session.Focus(w.gui.composer)
	w.key(widget.KeyEvent{Key: platform.KeyReturn, Mods: platform.ModShift})
	w.waitFor("the file shown", w.noted("📎 notes.txt (14 B)"))
	downloads := t.TempDir()
	t.Setenv(attach.EnvDownloads, downloads)
	for _, m := range w.gui.messages {
		if len(m.Files) == 1 {
			w.gui.followLink("file:" + m.ID + ":" + m.Files[0].ID)
		}
	}
	w.waitFor("the file saved", func() bool {
		data, _ := os.ReadFile(filepath.Join(downloads, "notes.txt"))
		return string(data) == "meeting notes\n"
	})
	w.shortcut("ctrl+i")
	w.waitFor("About", func() bool { return w.gui.panel == panelAbout && w.gui.details.Visible() })
	w.shot("7-about.png")
	w.gui.togglePanel(panelFiles)
	w.waitFor("the files", func() bool { return w.gui.panel == panelFiles && w.gui.fileList.Count == 1 })
	w.shot("7-files.png")
	w.gui.togglePanel(panelMembers)
	w.waitFor("the members", func() bool { return w.gui.memberList.Count == 2 })
	w.shot("7-members.png")
	w.shortcut("ctrl+i")
	w.shortcut("ctrl+i")
	w.waitFor("closed", func() bool { return w.gui.panel == panelNone })

	// Browse: a channel ana is not in, previewed, joined.
	design, _ := s.core.CreateChannel(ctx, s.bob, chatapi.NewChannel{Name: "design", Purpose: "Reviews and assets"})
	s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: design.ID, Text: "The new logo is up", ClientMsgID: "x1"})
	w.waitFor("#design known", func() bool { return channelIn(w.gui.state, design.ID) != nil })
	w.shortcut("ctrl+shift+j")
	w.waitFor("Browse", func() bool {
		return w.gui.view == viewExplore && slices.ContainsFunc(w.gui.exploreRows, func(c *clientapi.Channel) bool { return c.Name == "design" })
	})
	w.session.Type("des")
	w.waitFor("filtered", func() bool { return len(w.gui.exploreRows) == 1 })
	w.shot("8-browse.png")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the preview", func() bool {
		return w.gui.view == viewChat && w.gui.title.Text == "# design" && w.gui.preview.Visible() && !w.gui.composing.Visible() && w.shows("The new logo is up")()
	})
	if slices.ContainsFunc(w.gui.rows, func(r sideRow) bool { return r.channel != nil && r.channel.Name == "design" }) == false {
		t.Fatal("the channel previewed is not in the sidebar")
	}
	w.shot("8-preview.png")
	w.shortcut("ctrl+j")
	w.waitFor("joined", func() bool { return !w.gui.preview.Visible() && w.gui.composing.Visible() })

	// New channel: its name made a slug as typed.
	w.shortcut("ctrl+n")
	w.waitFor("the dialog, the keyboard in its name field", func() bool {
		f, ok := w.session.Host.Focus().(interface{ AccessibleName() string })
		return w.session.Host.Overlay() != nil && ok && f.AccessibleName() == "Channel name"
	})
	w.session.Type("Customer Feedback")
	w.shot("9-new-channel.png")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("#customer-feedback made and open", func() bool { return w.gui.title.Text == "# customer-feedback" })

	// Ctrl+K: the palette.
	w.shortcut("ctrl+k")
	w.waitFor("the palette", func() bool { return w.session.Host.Popup() != nil || w.session.Host.Overlay() != nil })
	w.shot("10-palette.png")

	// Move to topic: the dialog proposes the topics channel and a title
	// from the message.
	widget.DismissPopup(w.gui.root)
	widget.DismissOverlay(w.gui.root)
	w.gui.openChannel(s.general.ID)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" && w.shows("Lunch at noon?")() })
	w.gui.moveToTopic(w.messageID("Lunch at noon?"))
	w.waitFor("the move dialog, the title proposed", func() bool {
		f, ok := w.session.Host.Focus().(*widgets.TextField)
		return w.session.Host.Overlay() != nil && ok && f.Text == "Lunch at noon?"
	})
	w.shot("12-move.png")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("moved: the topic open on the right in #support, with its reply", func() bool {
		return w.gui.title.Text == "# support" && w.gui.panel == panelThread && w.gui.detailsTitle.Text == "Lunch at noon?" &&
			slices.ContainsFunc(w.gui.threadView.entries, func(e entry) bool { return e.text == "Count me in" })
	})
	w.shot("12-moved.png")
	general, _ := s.core.History(ctx, s.ana, chatapi.HistoryQuery{ChannelID: s.general.ID})
	if slices.ContainsFunc(general.Messages, func(m chatapi.Message) bool { return m.Text == "Lunch at noon?" }) {
		t.Fatal("the message stayed in #general")
	}

	// A bridged channel: internal notes by default, Ctrl+P for public
	// replies, which go to the platform's queue.
	widget.DismissPopup(w.gui.root)
	widget.DismissOverlay(w.gui.root)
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
	w.waitFor("the bridged channel", func() bool { return strings.Contains(w.gui.publicLine.Text, "Internal note") && len(w.gui.topics) == 1 })
	w.gui.openTopic(w.gui.topics[0].ID)
	w.shortcut("ctrl+p")
	if !strings.Contains(w.gui.publicLine.Text, "publicly") {
		t.Fatalf("after Ctrl+P: %q", w.gui.publicLine.Text)
	}
	if w.gui.panel != panelThread {
		t.Fatal("the bridged topic is not in the panel")
	}
	w.session.Focus(w.gui.threadComposer)
	w.session.Type("Yes, it does.")
	w.key(widget.KeyEvent{Key: platform.KeyReturn, Mods: platform.ModShift})
	w.waitFor("the public reply queued", func() bool {
		job, found, _ := s.core.NextOutbound(ctx, account.ID)
		return found && job.Parent == "p1" && job.Text == "Yes, it does."
	})
	w.waitFor("the reply shown", func() bool {
		return slices.ContainsFunc(w.gui.threadView.entries, func(e entry) bool { return e.text == "Yes, it does." })
	})
	w.shot("11-bridged.png")
}
