// Package clientd is the client daemon: it keeps one user's connection to
// the server daemon, follows the server's events into a local cache,
// sends what the UIs write through an outbox, and offers the UIs
// clientapi.Client, answered from the cache when it can be.
package clientd

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	qrcode "goframework.io/codecs-image-qrcode"
	logspec "goframework.io/logging-spec"
	"goframework.io/trycatch"
)

// Options configure a Daemon.
type Options struct {
	// Cache is the cache's SQLite file; ":memory:" for tests.
	Cache string
	// Server is the server's address ("wss://chat.example.com/clients",
	// "unix:///run/.../server.sock"), Token the device's token, TLS the
	// files of the server's authorities. No Server: the daemon stays
	// offline, the cache answering.
	Server string
	Token  string
	TLS    protocol.TLSFiles
	// Version is the daemon's, given to the server.
	Version string
	// Log is the log pipe the connection to the server writes to (a lost
	// connection, a dropped event); Warnf takes the daemon's own warnings.
	// nil discards them.
	Log   logspec.Logger
	Warnf func(format string, args ...any)
	// Now is the clock; time.Now by default.
	Now func() time.Time
	// Save keeps the server's address and this device's token (empty:
	// signed out) where the daemon reads them at its next start: the
	// settings file. nil keeps them in memory only (tests).
	Save func(server, token string) error
	// OpenBrowser opens a provider's page in the person's browser when one
	// could show it, and reports whether it did. nil opens none.
	OpenBrowser func(address string) bool
	// Device names this device at sign-ins that give it no name; the
	// machine's name by default.
	Device string
}

// Daemon is the client daemon: clientapi.Client, offered to the UIs.
type Daemon struct {
	options Options
	cache   *cache
	log     logspec.Logger

	lock       sync.Mutex
	connection clientapi.Connection
	server     chatapi.Server // while online
	sendWake   chan struct{}
	// The server's address and this device's token now (Options' at the
	// start; a sign-in or a sign-out changes them), the connection's
	// generation (one more at each), and how to end it.
	address, token string
	generation     uint64
	endConnection  context.CancelFunc

	woken   []*clienthost.Clients // the UIs' clients, woken by each change
	closing atomic.Bool

	root    context.Context // the daemon's, until Close
	stop    context.CancelFunc
	stopped sync.WaitGroup
	client  *client.Connection

	live        live          // presence and typing, passed on to the UIs
	flows       providerFlows // a provider's flow begun from a UI
	bridgeFlows bridgeFlows   // a bridge's OAuth begun from a UI
}

var _ clientapi.Client = (*Daemon)(nil)

// Open opens the cache and returns the daemon, not yet connected: Start
// connects it.
func Open(options Options) (*Daemon, error) {
	if options.Now == nil {
		options.Now = time.Now
	}
	d := &Daemon{options: options, log: options.Log, sendWake: make(chan struct{}, 1), address: options.Server, token: options.Token}
	d.live.init()
	c, err := openCache(options.Cache, func(int64) { d.appended() }, options.Now)
	if err != nil {
		return nil, err
	}
	d.cache = c
	d.connection = clientapi.Connection{State: initialState(options.Server, options.Token), Server: options.Server, Since: options.Now().UTC()}
	return d, nil
}

// initialState is the connection's state before connecting: offline with
// no server, signed out with no token, else connecting.
func initialState(server, token string) clientapi.ConnectionState {
	switch {
	case server == "":
		return clientapi.Offline
	case token == "":
		return clientapi.SignedOut
	}
	return clientapi.Connecting
}

// Start connects to the server, again whenever the connection is lost,
// and starts sending the outbox. It returns at once: the connection is
// made in the background.
func (thisRef *Daemon) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	thisRef.root, thisRef.stop = ctx, cancel
	thisRef.go_(func() { thisRef.sendLoop(ctx) })
	thisRef.go_(func() { thisRef.pruneLoop(ctx) })
	thisRef.startConnection()
}

// startConnection connects to the server set up with the token held, in
// the background: a connection of a generation of its own, whose news
// counts only while it is the current one.
func (thisRef *Daemon) startConnection() {
	thisRef.lock.Lock()
	thisRef.generation++
	generation, address, token := thisRef.generation, thisRef.address, thisRef.token
	thisRef.connection.Server = address
	var ctx context.Context
	if address != "" && token != "" {
		ctx, thisRef.endConnection = context.WithCancel(thisRef.root)
	}
	thisRef.lock.Unlock()
	if ctx == nil {
		thisRef.setConnectionOf(generation, initialState(address, token), nil)
		return
	}
	thisRef.setConnectionOf(generation, clientapi.Connecting, nil)
	thisRef.go_(func() { thisRef.connect(ctx, generation, address, token) })
}

// endCurrent ends the connection to the server, if any, and waits until
// it has.
func (thisRef *Daemon) endCurrent() {
	thisRef.lock.Lock()
	thisRef.generation++ // what the ending connection says counts no more
	end, connection := thisRef.endConnection, thisRef.client
	thisRef.endConnection, thisRef.client, thisRef.server = nil, nil, nil
	thisRef.lock.Unlock()
	if end != nil {
		end()
	}
	if connection != nil {
		connection.Close()
	}
	thisRef.live.setPresence(nil)
	thisRef.live.clearTyping()
	thisRef.publishLive()
}

// connect keeps the connection to the server, following its kept events
// into the cache from where the cache is. An event the cache cannot take is
// refused, and had again after a wait: none is skipped. A token the server
// refuses signs the daemon out.
func (thisRef *Daemon) connect(ctx context.Context, generation uint64, address, token string) {
	from, err := thisRef.cache.cursor(ctx)
	if err != nil {
		thisRef.setConnectionOf(generation, clientapi.Connecting, err)
		return
	}
	parts := make([]client.Part, 0, len(chatapi.EventKinds)+2)
	for _, kind := range chatapi.EventKinds {
		parts = append(parts, client.OnKept(string(kind), thisRef.take))
	}
	parts = append(parts, client.OnState(chatapi.PresenceStateName, thisRef.takePresence),
		client.OnEvent(chatapi.TypingEvent, thisRef.takeTyping))
	connection, err := client.Connect(ctx, client.Options{
		Address: address, Name: "comms-chat-teamd", Version: thisRef.options.Version,
		Token: token, TLS: thisRef.options.TLS, Reconnect: true, Log: thisRef.log,
		Connected: func(ctx context.Context, connection *client.Connection) { thisRef.connected(ctx, connection, generation) },
		From:      from, Reload: thisRef.reload,
		CaughtUp: func(context.Context, *client.Connection) { thisRef.setConnectionOf(generation, clientapi.Online, nil) },
		Status: func(status client.Status) {
			if errors.Is(status.Err, protocol.ErrRefused) {
				// Not in the connection's own goroutine: ending it waits
				// for that.
				trycatch.Go(func() { thisRef.refused(generation, status.Err) })
			}
		},
	}, parts...)
	if err != nil {
		if errors.Is(err, protocol.ErrRefused) {
			thisRef.refused(generation, err)
		} else if ctx.Err() == nil {
			thisRef.setConnectionOf(generation, clientapi.Connecting, err)
		}
		return
	}
	thisRef.lock.Lock()
	current := thisRef.generation == generation
	if current {
		thisRef.client = connection
	}
	thisRef.lock.Unlock()
	if !current {
		connection.Close() // signed in or out meanwhile
	}
}

// refused signs the daemon out: the server refused this device's token
// (revoked, from another device or by an admin).
func (thisRef *Daemon) refused(generation uint64, cause error) {
	thisRef.lock.Lock()
	current := thisRef.generation == generation
	thisRef.lock.Unlock()
	if !current {
		return
	}
	thisRef.endCurrent()
	thisRef.lock.Lock()
	generation = thisRef.generation
	thisRef.lock.Unlock()
	thisRef.setConnectionOf(generation, clientapi.SignedOut, fmt.Errorf("the server refused this device's token (signed out from elsewhere?): %w", cause))
}

// take applies a server event to the cache; one it cannot apply is
// refused, the server's events followed again from it after a wait.
func (thisRef *Daemon) take(ctx context.Context, event chatapi.Event) error {
	cursor, _ := protocol.KeptOf(ctx)
	event.ID = int64(cursor.ID)
	if err := thisRef.cache.applyEvent(ctx, cursor, event); err != nil {
		thisRef.logf("%v: had again after a wait", err)
		return err
	}
	return nil
}

// Close stops the daemon and closes the cache.
func (thisRef *Daemon) Close() error {
	thisRef.closing.Store(true)
	if thisRef.stop != nil {
		thisRef.stop()
	}
	thisRef.lock.Lock()
	connection := thisRef.client
	thisRef.lock.Unlock()
	if connection != nil {
		connection.Close()
	}
	thisRef.stopped.Wait()
	return thisRef.cache.close()
}

// Clients returns a host of UIs as config says, offering them the daemon
// (clientapi.Client) and its updates, kept in the cache: each UI follows
// on from where it was across its reconnections, and the daemon's
// restarts.
func (thisRef *Daemon) Clients(config clienthost.ClientsConfig) *clienthost.Clients {
	config.Kept = clienthost.Kept{Log: updatesLog{thisRef.cache}}
	// A UI connected means someone looks at this device: the daemon is
	// away while none is (the command line's calls do not count).
	connected, disconnected := config.Connected, config.Disconnected
	config.Connected = func(client *clienthost.Client) {
		if client.Name() != "cli" {
			thisRef.uiCame(1)
		}
		if connected != nil {
			connected(client)
		}
	}
	config.Disconnected = func(client *clienthost.Client, err error) {
		if client.Name() != "cli" {
			thisRef.uiCame(-1)
		}
		if disconnected != nil {
			disconnected(client, err)
		}
	}
	clients := clienthost.NewClients(config, protocol.Implement[clientapi.Client](thisRef, clientapi.Version))
	thisRef.lock.Lock()
	thisRef.woken = append(thisRef.woken, clients)
	thisRef.lock.Unlock()
	thisRef.publishLiveTo(clients)
	return clients
}

func (thisRef *Daemon) appended() {
	thisRef.lock.Lock()
	woken := thisRef.woken
	thisRef.lock.Unlock()
	for _, clients := range woken {
		clients.Appended()
	}
}

func (thisRef *Daemon) go_(run func()) {
	thisRef.stopped.Add(1)
	trycatch.Go(func() {
		defer thisRef.stopped.Done()
		run()
	})
}

func (thisRef *Daemon) logf(format string, args ...any) {
	if thisRef.options.Warnf != nil {
		thisRef.options.Warnf(format, args...)
	}
}

// connected runs for each connection to the server, until it ends: the
// daemon is online once it has caught up (CaughtUp), syncing while it
// reads the org again (reload). The server is told whether this device is
// away.
func (thisRef *Daemon) connected(ctx context.Context, connection *client.Connection, generation uint64) {
	server := chatapi.NewServer(connection)
	thisRef.lock.Lock()
	current := thisRef.generation == generation
	if current {
		thisRef.server = server
	}
	thisRef.lock.Unlock()
	if !current {
		return
	}
	thisRef.wakeSender()
	if thisRef.live.isAway() {
		server.SetAway(ctx, true)
	}
	<-ctx.Done()
	thisRef.lock.Lock()
	current = thisRef.generation == generation
	if current {
		thisRef.server = nil
	}
	thisRef.lock.Unlock()
	if current {
		thisRef.live.setPresence(nil)
		thisRef.live.clearTyping()
		thisRef.publishLive()
		thisRef.setConnectionOf(generation, clientapi.Connecting, errors.New("the connection to the server ended"))
	}
}

// reload reads the org again from a snapshot, when the cache holds none or
// the events after it are kept no longer, and returns its place in the
// server's events.
func (thisRef *Daemon) reload(ctx context.Context, connection *client.Connection) (protocol.Cursor, error) {
	thisRef.setConnection(clientapi.Syncing, nil)
	// The log's identity, which does not change while it is used: the
	// snapshot is of it.
	var newest protocol.Cursor
	if err := connection.Invoke(ctx, protocol.KeptAPI+".Newest", nil, &newest); err != nil {
		return protocol.Cursor{}, err
	}
	snapshot, err := chatapi.NewServer(connection).Snapshot(ctx)
	if err != nil {
		return protocol.Cursor{}, err
	}
	if err := thisRef.cache.applySnapshot(ctx, snapshot, newest.Log); err != nil {
		return protocol.Cursor{}, err
	}
	return protocol.Cursor{Log: newest.Log, ID: uint64(snapshot.LastEventID)}, nil
}

// setConnection records the current connection's state.
func (thisRef *Daemon) setConnection(state clientapi.ConnectionState, cause error) {
	thisRef.lock.Lock()
	generation := thisRef.generation
	thisRef.lock.Unlock()
	thisRef.setConnectionOf(generation, state, cause)
}

// setConnectionOf records the connection's state, when generation is the
// current connection's.
func (thisRef *Daemon) setConnectionOf(generation uint64, state clientapi.ConnectionState, cause error) {
	if thisRef.closing.Load() {
		return // the connection ends with the daemon: nobody to tell
	}
	thisRef.lock.Lock()
	if thisRef.generation != generation {
		thisRef.lock.Unlock()
		return
	}
	if thisRef.connection.State == state && cause == nil {
		thisRef.lock.Unlock()
		return
	}
	thisRef.connection.State, thisRef.connection.Since, thisRef.connection.Error = state, thisRef.options.Now().UTC(), ""
	if cause != nil {
		thisRef.connection.Error = cause.Error()
	}
	connection := thisRef.connection
	thisRef.lock.Unlock()
	if err := thisRef.cache.tellConnection(context.Background(), connection); err != nil {
		thisRef.logf("clientd: recording the connection's state: %v", err)
	}
}

// online returns the server while the daemon is online.
func (thisRef *Daemon) online() (chatapi.Server, bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.server, thisRef.server != nil
}

func (thisRef *Daemon) wakeSender() {
	select {
	case thisRef.sendWake <- struct{}{}:
	default:
	}
}

// sendLoop sends the outbox, oldest first, while online.
func (thisRef *Daemon) sendLoop(ctx context.Context) {
	for {
		if !thisRef.sendNext(ctx) {
			select {
			case <-thisRef.sendWake:
			case <-ctx.Done():
				return
			}
		}
	}
}

// sendNext sends one message; false when there is nothing it can send
// now (the outbox is empty or held back, or the daemon is offline).
func (thisRef *Daemon) sendNext(ctx context.Context) bool {
	server, ok := thisRef.online()
	if !ok {
		return false
	}
	item, found, err := thisRef.cache.nextToSend(ctx)
	if err != nil {
		thisRef.logf("clientd: reading the outbox: %v", err)
		return false
	}
	if !found {
		return false
	}
	out := item.Message
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	message, err := server.Send(sendCtx, chatapi.Outgoing{ChannelID: out.ChannelID, TopicID: out.TopicID, TopicTitle: out.TopicTitle,
		ThreadOf: out.ThreadOf, Text: out.Text, ClientMsgID: item.ClientMsgID, Public: out.Public, Files: out.Files})
	cancel()
	switch {
	case err == nil:
		if err := thisRef.cache.sent(ctx, item, message); err != nil {
			thisRef.logf("clientd: recording a message sent: %v", err)
		}
		return true
	case refused(err):
		if err := thisRef.cache.failed(ctx, item, err); err != nil {
			thisRef.logf("clientd: recording a message refused: %v", err)
		}
		return true
	default:
		// Not delivered, or not known to be: sent again later, which the
		// server takes once (its client message ID).
		if err := thisRef.cache.attempted(ctx, item); err != nil {
			thisRef.logf("clientd: recording a send attempt: %v", err)
		}
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
		}
		return false
	}
}

func (thisRef *Daemon) pruneLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := thisRef.cache.pruneUpdates(ctx); err != nil && ctx.Err() == nil {
			thisRef.logf("clientd: pruning updates: %v", err)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// --- clientapi.Client

func (thisRef *Daemon) State(ctx context.Context) (clientapi.State, error) {
	thisRef.lock.Lock()
	connection := thisRef.connection
	thisRef.lock.Unlock()
	return thisRef.cache.state(ctx, connection)
}

func (thisRef *Daemon) History(ctx context.Context, query chatapi.HistoryQuery) (chatapi.HistoryPage, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	if page, whole, err := thisRef.cache.cachedPage(ctx, query, limit, true); err != nil || whole {
		return rendered(page), err
	}
	server, ok := thisRef.online()
	if ok {
		query.Limit = limit
		page, err := server.History(ctx, query)
		if err == nil {
			if err := thisRef.cache.storePage(ctx, query, page); err != nil {
				thisRef.logf("clientd: keeping a page of history: %v", err)
			}
			return rendered(page), nil
		}
		if refused(err) {
			return page, err
		}
	}
	// Offline: what the cache holds.
	page, _, err := thisRef.cache.cachedPage(ctx, query, limit, false)
	return rendered(page), err
}

func (thisRef *Daemon) Topics(ctx context.Context, query chatapi.TopicQuery) ([]chatapi.Topic, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 100
	}
	if server, ok := thisRef.online(); ok {
		topics, err := server.Topics(ctx, query)
		if err == nil {
			if err := thisRef.cache.storeTopics(ctx, topics); err != nil {
				thisRef.logf("clientd: keeping topics: %v", err)
			}
			return topics, nil
		}
		if refused(err) {
			return nil, err
		}
	}
	return thisRef.cache.cachedTopics(ctx, query, limit)
}

func (thisRef *Daemon) Send(ctx context.Context, draft clientapi.Outgoing) (clientapi.OutboxItem, error) {
	if draft.ChannelID == "" || draft.Text == "" && len(draft.Files) == 0 {
		return clientapi.OutboxItem{}, fmt.Errorf("%w: a message needs a channel, and a text or files", chatapi.ErrInvalid)
	}
	item, err := thisRef.cache.queue(ctx, draft)
	if err == nil {
		thisRef.wakeSender()
	}
	return item, err
}

func (thisRef *Daemon) Retry(ctx context.Context, clientMsgID string) error {
	err := thisRef.cache.retry(ctx, clientMsgID)
	if err == nil {
		thisRef.wakeSender()
	}
	return err
}

func (thisRef *Daemon) Discard(ctx context.Context, clientMsgID string) error {
	err := thisRef.cache.discard(ctx, clientMsgID)
	if err == nil {
		thisRef.wakeSender() // a channel it held back may go on
	}
	return err
}

func (thisRef *Daemon) SetDraft(ctx context.Context, draft clientapi.Draft) error {
	return thisRef.cache.setDraft(ctx, draft)
}

// call runs a call that needs the server: ErrOffline while it is away.
func call[T any](thisRef *Daemon, do func(chatapi.Server) (T, error)) (T, error) {
	server, ok := thisRef.online()
	if !ok {
		var zero T
		return zero, clientapi.ErrOffline
	}
	value, err := do(server)
	if errors.Is(err, protocol.ErrUnavailable) {
		return value, clientapi.ErrOffline
	}
	return value, err
}

func callErr(thisRef *Daemon, do func(chatapi.Server) error) error {
	_, err := call(thisRef, func(server chatapi.Server) (struct{}, error) { return struct{}{}, do(server) })
	return err
}

func (thisRef *Daemon) Edit(ctx context.Context, edit chatapi.MessageEdit) (chatapi.Message, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Message, error) { return s.Edit(ctx, edit) })
}

func (thisRef *Daemon) Delete(ctx context.Context, messageID string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.Delete(ctx, messageID) })
}

func (thisRef *Daemon) Receipts(ctx context.Context, channelID string) ([]chatapi.Receipt, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Receipt, error) { return s.Receipts(ctx, channelID) })
}

func (thisRef *Daemon) SendReceipts(ctx context.Context, send bool) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.SendReceipts(ctx, send) })
}

func (thisRef *Daemon) MarkRead(ctx context.Context, mark chatapi.ReadMark) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.MarkRead(ctx, mark) })
}

func (thisRef *Daemon) CreateGroup(ctx context.Context, group chatapi.NewGroup) (chatapi.Group, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Group, error) { return s.CreateGroup(ctx, group) })
}

func (thisRef *Daemon) UpdateGroup(ctx context.Context, update chatapi.GroupUpdate) (chatapi.Group, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Group, error) { return s.UpdateGroup(ctx, update) })
}

func (thisRef *Daemon) CreateChannel(ctx context.Context, channel chatapi.NewChannel) (chatapi.Channel, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Channel, error) { return s.CreateChannel(ctx, channel) })
}

func (thisRef *Daemon) UpdateChannel(ctx context.Context, update chatapi.ChannelUpdate) (chatapi.Channel, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Channel, error) { return s.UpdateChannel(ctx, update) })
}

func (thisRef *Daemon) JoinChannel(ctx context.Context, channelID string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.JoinChannel(ctx, channelID) })
}

func (thisRef *Daemon) LeaveChannel(ctx context.Context, channelID string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.LeaveChannel(ctx, channelID) })
}

func (thisRef *Daemon) AddMembers(ctx context.Context, members chatapi.Members) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.AddMembers(ctx, members) })
}

func (thisRef *Daemon) UpdateTopic(ctx context.Context, update chatapi.TopicUpdate) (chatapi.Topic, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Topic, error) { return s.UpdateTopic(ctx, update) })
}

func (thisRef *Daemon) EditHistory(ctx context.Context, messageID string) ([]chatapi.Revision, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Revision, error) { return s.EditHistory(ctx, messageID) })
}

func (thisRef *Daemon) Search(ctx context.Context, query chatapi.SearchQuery) (chatapi.SearchResults, error) {
	results, err := call(thisRef, func(s chatapi.Server) (chatapi.SearchResults, error) { return s.Search(ctx, query) })
	for i := range results.Hits {
		render(&results.Hits[i].Message)
	}
	return results, err
}

func (thisRef *Daemon) RemovePassword(ctx context.Context, password string) error {
	_, err := call(thisRef, func(s chatapi.Server) (struct{}, error) { return struct{}{}, s.RemovePassword(ctx, password) })
	return err
}

func (thisRef *Daemon) SetPassword(ctx context.Context, change chatapi.PasswordChange) error {
	_, err := call(thisRef, func(s chatapi.Server) (struct{}, error) { return struct{}{}, s.SetPassword(ctx, change) })
	return err
}

func (thisRef *Daemon) StartTwoStep(ctx context.Context) (chatapi.TwoStepKey, error) {
	key, err := call(thisRef, func(s chatapi.Server) (chatapi.TwoStepKey, error) { return s.StartTwoStep(ctx) })
	if err == nil {
		key.QR = qrPNG(key.URI)
	}
	return key, err
}

// qrPNG is text as a QR code, a PNG data: URI; "" when it does not encode.
func qrPNG(text string) string {
	code, err := qrcode.Encode(text, qrcode.Medium)
	if err != nil {
		return ""
	}
	var data bytes.Buffer
	if err := png.Encode(&data, code.Image(6)); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
}

func (thisRef *Daemon) ConfirmTwoStep(ctx context.Context, code string) ([]string, error) {
	return call(thisRef, func(s chatapi.Server) ([]string, error) { return s.ConfirmTwoStep(ctx, code) })
}

func (thisRef *Daemon) StopTwoStep(ctx context.Context, password string) error {
	_, err := call(thisRef, func(s chatapi.Server) (struct{}, error) { return struct{}{}, s.StopTwoStep(ctx, password) })
	return err
}

func (thisRef *Daemon) SignInMethods(ctx context.Context) (chatapi.SignInMethods, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.SignInMethods, error) { return s.SignInMethods(ctx) })
}

func (thisRef *Daemon) BeginSignInWith(ctx context.Context, begin chatapi.SignInWithBegin) (chatapi.SignInWithStart, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.SignInWithStart, error) { return s.BeginSignInWith(ctx, begin) })
}

func (thisRef *Daemon) LinkSignInWith(ctx context.Context, answer chatapi.SignInWithAnswer) error {
	_, err := call(thisRef, func(s chatapi.Server) (struct{}, error) { return struct{}{}, s.LinkSignInWith(ctx, answer) })
	return err
}

func (thisRef *Daemon) UnlinkSignInWith(ctx context.Context, provider string) error {
	_, err := call(thisRef, func(s chatapi.Server) (struct{}, error) { return struct{}{}, s.UnlinkSignInWith(ctx, provider) })
	return err
}

func (thisRef *Daemon) BeginPasskey(ctx context.Context, reauth chatapi.Reauth) (chatapi.PasskeyStart, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.PasskeyStart, error) { return s.BeginPasskey(ctx, reauth) })
}

func (thisRef *Daemon) BeginPasskeyCheck(ctx context.Context) (chatapi.PasskeyStart, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.PasskeyStart, error) { return s.BeginPasskeyCheck(ctx) })
}

func (thisRef *Daemon) FinishPasskey(ctx context.Context, answer chatapi.PasskeyAnswer) (chatapi.Passkey, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Passkey, error) { return s.FinishPasskey(ctx, answer) })
}

func (thisRef *Daemon) RemovePasskey(ctx context.Context, id string) error {
	_, err := call(thisRef, func(s chatapi.Server) (struct{}, error) { return struct{}{}, s.RemovePasskey(ctx, id) })
	return err
}

func (thisRef *Daemon) OpenDirect(ctx context.Context, userIDs []string) (chatapi.Channel, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Channel, error) { return s.OpenDirect(ctx, userIDs) })
}

func (thisRef *Daemon) Approve(ctx context.Context, messageID string) (chatapi.Message, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Message, error) { return s.Approve(ctx, messageID) })
}

func (thisRef *Daemon) React(ctx context.Context, reaction chatapi.Reaction) (chatapi.Message, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Message, error) { return s.React(ctx, reaction) })
}

func (thisRef *Daemon) Upload(ctx context.Context, file chatapi.NewFile, data io.Reader) (chatapi.File, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.File, error) { return s.Upload(ctx, file, data) })
}

func (thisRef *Daemon) Download(ctx context.Context, fileID string) (io.ReadCloser, error) {
	return call(thisRef, func(s chatapi.Server) (io.ReadCloser, error) { return s.Download(ctx, fileID) })
}
