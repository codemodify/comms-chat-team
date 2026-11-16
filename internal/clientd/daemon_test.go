package clientd

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/server"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	disk "goframework.io/vfs-source-disk"
)

// testServer is a server daemon that can be stopped and started again on
// the same address, over the same org.
type testServer struct {
	t       *testing.T
	address string
	core    *core.Core
	wake    server.Wake
	clients *clienthost.Clients
	options server.Options // the server's (its bridges)
}

func newServer(t *testing.T) *testServer {
	t.Helper()
	return newServerWith(t, core.Options{})
}

// newServerWith is newServer with the core's options (providers, the
// passwords' policy).
func newServerWith(t *testing.T, options core.Options) *testServer {
	t.Helper()
	return newServerOf(t, options, nil)
}

// newServerOf is newServerWith with the server's options, made from its
// core (its bridges' host).
func newServerOf(t *testing.T, options core.Options, serverOptions func(*core.Core) server.Options) *testServer {
	t.Helper()
	blobs, err := disk.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	s := &testServer{t: t, address: "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "s.sock"))}
	options.Appended, options.Blobs = s.wake.Appended, blobs
	if s.core, err = core.Open(filepath.Join(t.TempDir(), "server.db"), options); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.stop()
		s.core.Close()
	})
	if serverOptions != nil {
		s.options = serverOptions(s.core)
	}
	s.start()
	return s
}

func (thisRef *testServer) start() {
	served := server.NewWith(thisRef.core, thisRef.options)
	live := served.Live()
	thisRef.clients = clienthost.NewClients(clienthost.ClientsConfig{Listen: []string{thisRef.address}, Admit: server.Admit(thisRef.core), Kept: server.Kept(thisRef.core),
		Connected: live.Connected, Disconnected: live.Disconnected},
		protocol.Implement[chatapi.Server](served, chatapi.Version))
	thisRef.wake.Follow(thisRef.clients)
	live.Follow(thisRef.clients)
	if err := thisRef.clients.Start(context.Background(), protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		thisRef.t.Fatal(err)
	}
}

func (thisRef *testServer) stop() {
	if thisRef.clients != nil {
		thisRef.clients.Stop(context.Background())
		thisRef.clients = nil
	}
}

func newDaemon(t *testing.T, s *testServer, token string) *Daemon {
	t.Helper()
	d, err := Open(Options{Cache: filepath.Join(t.TempDir(), "client.db"), Server: s.address, Token: token, Version: "test",
		Warnf: func(format string, args ...any) { t.Logf(format, args...) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	d.Start()
	return d
}

// waitFor polls until done reports true, or fails the test after a while.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func state(t *testing.T, d *Daemon) clientapi.State {
	t.Helper()
	s, err := d.State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func online(t *testing.T, d *Daemon) func() bool {
	return func() bool { return state(t, d).Connection.State == clientapi.Online }
}

// setup makes an org with ana (owner) and a #general channel, and returns
// a daemon for ana.
func setup(t *testing.T) (*testServer, *Daemon, chatapi.Channel, core.Actor) {
	t.Helper()
	return setupWith(t, core.Options{})
}

// setupWith is setup with the core's options.
func setupWith(t *testing.T, options core.Options) (*testServer, *Daemon, chatapi.Channel, core.Actor) {
	t.Helper()
	s := newServerWith(t, options)
	ctx := context.Background()
	_, token, err := s.core.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	ana, err := s.core.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	general, err := s.core.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	d := newDaemon(t, s, token)
	waitFor(t, "the daemon to come online", online(t, d))
	return s, d, general, ana
}

func TestSyncAndSend(t *testing.T) {
	s, d, general, _ := setup(t)
	ctx := context.Background()
	got := state(t, d)
	if !got.Known || got.Me.Handle != "ana" || len(got.Channels) != 1 || !got.Channels[0].Member {
		t.Fatalf("the state: %+v", got)
	}

	// A UI follows the updates.
	told, _ := followUI(t, serveUIs(t, d))

	item, err := d.Send(ctx, clientapi.Outgoing{ChannelID: general.ID, Text: "hello"})
	if err != nil || item.State != clientapi.Pending {
		t.Fatalf("sending: %+v %v", item, err)
	}
	sawSent, sawPosted := false, false
	for !sawSent || !sawPosted {
		select {
		case update := <-told:
			if update.Kind == clientapi.OutboxChanged && update.Outbox.State == clientapi.Sent && update.Outbox.ClientMsgID == item.ClientMsgID {
				sawSent = true
			}
			if update.Kind == clientapi.ServerEvent && update.Event.Kind == chatapi.MessagePosted && update.Event.Message.ClientMsgID == item.ClientMsgID {
				sawPosted = true
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("told sent %v, posted %v", sawSent, sawPosted)
		}
	}
	page, err := d.History(ctx, chatapi.HistoryQuery{ChannelID: general.ID})
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "hello" {
		t.Fatalf("history: %+v %v", page, err)
	}
	if got := state(t, d); len(got.Outbox) != 0 || got.Channels[0].Unread != 0 {
		t.Fatalf("after sending: outbox %+v, unread %d", got.Outbox, got.Channels[0].Unread)
	}

	// The server has it once.
	history, err := s.core.History(ctx, core.Actor{UserID: got.Me.ID}, chatapi.HistoryQuery{ChannelID: general.ID})
	if err != nil || len(history.Messages) != 1 {
		t.Fatalf("the server's history: %+v %v", history, err)
	}
}

func TestOfflineAndResume(t *testing.T) {
	s, d, general, ana := setup(t)
	ctx := context.Background()
	// Someone else posts while ana's daemon is online: it is cached.
	_, bobToken, err := s.core.AddUser(ctx, core.NewUser{Handle: "bob"}, "phone")
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := s.core.Authenticate(ctx, bobToken)
	if err := s.core.JoinChannel(ctx, bob, general.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Send(ctx, bob, chatapi.Outgoing{ChannelID: general.ID, Text: "from bob", ClientMsgID: "b1"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "bob's message to be told", func() bool { return state(t, d).Channels[0].Unread == 1 })
	resyncs := countResyncs(t, d)

	s.stop()
	waitFor(t, "the daemon to see the server gone", func() bool { return state(t, d).Connection.State == clientapi.Connecting })

	// Offline: history reads from the cache, sends wait, server calls say so.
	page, err := d.History(ctx, chatapi.HistoryQuery{ChannelID: general.ID})
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "from bob" {
		t.Fatalf("offline history: %+v %v", page, err)
	}
	if _, err := d.Send(ctx, clientapi.Outgoing{ChannelID: general.ID, Text: "written offline"}); err != nil {
		t.Fatal(err)
	}
	if err := d.JoinChannel(ctx, general.ID); !errors.Is(err, clientapi.ErrOffline) {
		t.Fatalf("a server call offline: %v", err)
	}
	if got := state(t, d); len(got.Outbox) != 1 || got.Outbox[0].State != clientapi.Pending {
		t.Fatalf("the outbox offline: %+v", got.Outbox)
	}

	// While away, bob posts again.
	if _, err := s.core.Send(ctx, bob, chatapi.Outgoing{ChannelID: general.ID, Text: "while you were away", ClientMsgID: "b2"}); err != nil {
		t.Fatal(err)
	}

	s.start()
	waitFor(t, "the daemon to come back online", online(t, d))
	waitFor(t, "the outbox to empty", func() bool { return len(state(t, d).Outbox) == 0 })

	history, err := s.core.History(ctx, ana, chatapi.HistoryQuery{ChannelID: general.ID})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, message := range history.Messages {
		texts = append(texts, message.Text)
	}
	if len(texts) != 3 || texts[1] != "while you were away" || texts[2] != "written offline" {
		t.Fatalf("the server's history: %q", texts)
	}
	page, err = d.History(ctx, chatapi.HistoryQuery{ChannelID: general.ID})
	if err != nil || len(page.Messages) != 3 {
		t.Fatalf("the cache's history after resuming: %+v %v", page.Messages, err)
	}
	if got := countResyncs(t, d); got != resyncs {
		t.Fatalf("resumed with a snapshot (%d resyncs, was %d), not from the last event", got, resyncs)
	}
}

func TestRefusedSendHoldsItsChannel(t *testing.T) {
	s, d, general, ana := setup(t)
	ctx := context.Background()
	support, err := s.core.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "#support to be told", func() bool { return len(state(t, d).Channels) == 2 })

	s.stop()
	waitFor(t, "offline", func() bool { return state(t, d).Connection.State == clientapi.Connecting })
	bad, _ := d.Send(ctx, clientapi.Outgoing{ChannelID: support.ID, Text: "no topic"})
	held, _ := d.Send(ctx, clientapi.Outgoing{ChannelID: support.ID, TopicTitle: "Login", Text: "after the refused one"})
	other, _ := d.Send(ctx, clientapi.Outgoing{ChannelID: general.ID, Text: "another channel"})
	s.start()

	outboxOf := func() map[string]clientapi.SendState {
		states := map[string]clientapi.SendState{}
		for _, item := range state(t, d).Outbox {
			states[item.ClientMsgID] = item.State
		}
		return states
	}
	waitFor(t, "the refused message to fail and #general's to go", func() bool {
		states := outboxOf()
		_, otherLeft := states[other.ClientMsgID]
		return states[bad.ClientMsgID] == clientapi.Failed && !otherLeft
	})
	if got := outboxOf(); got[held.ClientMsgID] != clientapi.Pending {
		t.Fatalf("the message after the refused one: %v", got)
	}
	failed := state(t, d).Outbox[0]
	if failed.Error != chatapi.ErrTopicRequired.Error() {
		t.Fatalf("no reason given: %+v", failed)
	}
	if err := d.Discard(ctx, bad.ClientMsgID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the held message to go", func() bool { return len(outboxOf()) == 0 })
}

func TestResyncAfterPruning(t *testing.T) {
	s, d, general, ana := setup(t)
	ctx := context.Background()
	resyncs := countResyncs(t, d)
	s.stop()
	waitFor(t, "offline", func() bool { return state(t, d).Connection.State == clientapi.Connecting })
	if _, err := s.core.Send(ctx, ana, chatapi.Outgoing{ChannelID: general.ID, Text: "missed", ClientMsgID: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.PruneEvents(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.start()
	// Online only once caught up: after the org was read again.
	waitFor(t, "online again", online(t, d))
	if got := countResyncs(t, d); got != resyncs+1 {
		t.Fatalf("resyncs once online: %d, want %d", got, resyncs+1)
	}
	if got := state(t, d); got.Channels[0].LastSeq != 1 {
		t.Fatalf("after resyncing, #general's newest: %d", got.Channels[0].LastSeq)
	}
}

// An event the cache cannot take is refused and had again after a wait, on
// the same connection, once it can: none is skipped.
func TestEventTakenAgain(t *testing.T) {
	s, d, general, ana := setup(t)
	ctx := context.Background()
	if _, err := d.cache.db.ExecContext(ctx, `ALTER TABLE messages RENAME TO messages_away`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Send(ctx, ana, chatapi.Outgoing{ChannelID: general.ID, Text: "first", ClientMsgID: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Send(ctx, ana, chatapi.Outgoing{ChannelID: general.ID, Text: "second", ClientMsgID: "2"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // refused, and waiting to be had again
	if _, err := d.cache.db.ExecContext(ctx, `ALTER TABLE messages_away RENAME TO messages`); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both messages", func() bool {
		page, err := d.History(ctx, chatapi.HistoryQuery{ChannelID: general.ID, Limit: 10})
		return err == nil && len(page.Messages) == 2
	})
	waitFor(t, "online again", online(t, d))
}

// serveUIs serves the daemon to UIs over a Unix socket, as comms-chat-teamd
// does; it returns the address and the host, to stop and start.
func serveUIs(t *testing.T, d *Daemon) string {
	t.Helper()
	address := "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "ui.sock"))
	startUIs(t, d, address)
	return address
}

func startUIs(t *testing.T, d *Daemon, address string) *clienthost.Clients {
	t.Helper()
	uis := d.Clients(clienthost.ClientsConfig{Listen: []string{address}, Local: true})
	if err := uis.Start(context.Background(), protocol.Info{Name: "comms-chat-teamd", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { uis.Stop(context.Background()) })
	return uis
}

// ui is a UI's side of a connection: the updates told it, and how many
// times it read the state again.
type ui struct {
	told     chan clientapi.Update
	refreshs atomic.Int32
}

func (thisRef *ui) Take(_ context.Context, update clientapi.Update) { thisRef.told <- update }
func (thisRef *ui) Refresh()                                        { thisRef.refreshs.Add(1) }
func (thisRef *ui) Lost()                                           {}

// followUI connects a UI to the daemon at address, following its updates.
func followUI(t *testing.T, address string) (chan clientapi.Update, *ui) {
	t.Helper()
	following := &clientapi.Following{}
	u := &ui{told: make(chan clientapi.Update, 256)}
	following.Set(u)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "ui", Version: "test", Reconnect: true,
		Reload: following.Reload, Connected: following.Connected}, following.Parts()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	return u.told, u
}

// A UI away from the daemon while its host restarts follows on from the
// last update it had: told what it missed, not reading the state again.
func TestUIFollowsOn(t *testing.T) {
	_, d, general, _ := setup(t)
	ctx := context.Background()
	address := "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "ui.sock"))
	uis := startUIs(t, d, address)
	told, u := followUI(t, address)
	waitFor(t, "the first read", func() bool { return u.refreshs.Load() == 1 })
	uis.Stop(ctx)
	if err := d.SetDraft(ctx, clientapi.Draft{ChannelID: general.ID, Text: "while the UI was away"}); err != nil {
		t.Fatal(err)
	}
	startUIs(t, d, address)
	for {
		select {
		case update := <-told:
			if update.Kind != clientapi.DraftChanged {
				continue
			}
			if update.Draft.Text != "while the UI was away" || update.ID == 0 {
				t.Fatalf("the draft told: %+v", update)
			}
			if got := u.refreshs.Load(); got != 1 {
				t.Fatalf("the state read %d times", got)
			}
			return
		case <-time.After(20 * time.Second):
			t.Fatal("the draft was not told")
		}
	}
}

func TestUpdatesLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.db")
	ctx := context.Background()
	c, err := openCache(path, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	log := updatesLog{c}
	for range 3 {
		if err := c.tellConnection(ctx, clientapi.Connection{State: clientapi.Offline}); err != nil {
			t.Fatal(err)
		}
	}
	newest, err := log.Newest(ctx)
	if err != nil || newest.Log == "" || newest.ID != 3 {
		t.Fatalf("the newest: %+v %v", newest, err)
	}
	events, through, err := log.Read(ctx, 1, 1, "")
	if err != nil || len(events) != 1 || events[0].ID != 2 || events[0].Event != string(clientapi.ConnectionChanged) || through != 2 {
		t.Fatalf("one after the first: %+v through %d: %v", events, through, err)
	}
	if _, _, err := log.Read(ctx, 4, 10, ""); !errors.Is(err, protocol.ErrNotKept) {
		t.Fatalf("after one newer than any: %v", err)
	}
	c.close()
	if c, err = openCache(path, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if again, _ := (updatesLog{c}).Newest(ctx); again != newest {
		t.Fatalf("opened again: %+v, was %+v", again, newest)
	}
}

func countResyncs(t *testing.T, d *Daemon) int {
	t.Helper()
	updates, err := d.cache.updates(context.Background(), 0, 100000)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, update := range updates {
		if update.Kind == clientapi.Resynced {
			count++
		}
	}
	return count
}

func TestMentionsAndNotifications(t *testing.T) {
	s, d, general, _ := setup(t)
	ctx := context.Background()
	_, bobToken, _ := s.core.AddUser(ctx, core.NewUser{Handle: "bob", Name: "Bob"}, "phone")
	bob, _ := s.core.Authenticate(ctx, bobToken)
	s.core.JoinChannel(ctx, bob, general.ID)
	from := state(t, d).LastUpdateID
	if _, err := s.core.Send(ctx, bob, chatapi.Outgoing{ChannelID: general.ID, Text: "@ana have a look", ClientMsgID: "m"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the mention counted", func() bool { return state(t, d).Channels[0].Mentions == 1 })
	updates, err := d.cache.updates(ctx, from, 100)
	if err != nil {
		t.Fatal(err)
	}
	var told *clientapi.Notification
	for _, update := range updates {
		if update.Kind == clientapi.Notify {
			told = update.Notify
		}
	}
	if told == nil || told.Title != "Bob in #general" || told.Body != "@ana have a look" {
		t.Fatalf("the notification: %+v", told)
	}
	if err := d.MarkRead(ctx, chatapi.ReadMark{ChannelID: general.ID, Seq: state(t, d).Channels[0].LastSeq}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the mention read", func() bool { return state(t, d).Channels[0].Mentions == 0 })
}

// A file, up to the server and back, through the client daemon and over
// the protocol's streams.
func TestFilesThrough(t *testing.T) {
	s, d, general, _ := setup(t)
	ctx := context.Background()
	content := strings.Repeat("the quick brown fox ", 20000) // 400 KB: many frames
	file, err := d.Upload(ctx, chatapi.NewFile{ChannelID: general.ID, Name: "fox.txt"}, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if file.Size != int64(len(content)) {
		t.Fatalf("the file: %+v", file)
	}
	if _, err := d.Send(ctx, clientapi.Outgoing{ChannelID: general.ID, Text: "the fox", Files: []string{file.ID}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message with its file", func() bool {
		page, _ := d.History(ctx, chatapi.HistoryQuery{ChannelID: general.ID})
		return len(page.Messages) == 1 && len(page.Messages[0].Files) == 1
	})
	reader, err := d.Download(ctx, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	reader.Close()
	if err != nil || string(data) != content {
		t.Fatalf("read back %d bytes, %v", len(data), err)
	}
	_ = s
}
