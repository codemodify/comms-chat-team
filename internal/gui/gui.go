// Package gui is the desktop UI: the client daemon's state (clientapi) in
// a window of goframework.io's desktop-ui. No menu bar and no status bar
// (the owner, 2026-11-15): the title bar holds the org, the search field,
// Admin (admins only) and Settings; the sidebar the channels, groups and
// direct messages, each section with its own + (and explore for the
// channels), the user's own card at its foot; the conversation its header's
// buttons, its messages and the composer; a details panel on the right,
// closed until a header button or a reply opens it. A problem shows in a
// strip under the title bar while it lasts. It talks to the client daemon
// only.
package gui

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui-widgets/owntheme"
	"goframework.io/desktop-ui/widget"
)

const historyLimit = 200

// GUI is the desktop UI over a client. Its widgets belong to the UI
// thread: background work hands its results back through post.
type GUI struct {
	client clientapi.Client
	post   func(func())
	ctx    context.Context
	stop   context.CancelFunc

	// What the window shows, owned by the UI thread.
	state    clientapi.State
	handles  map[string]chatapi.User
	channel  string
	topic    string // the topic open in the conversation, "" for the channel (or its topic list)
	newTopic string // a topic just started: its first message on its way makes it
	starting bool   // a topic being started in a channel whose topics are optional: its title asked
	topics   []chatapi.Topic
	messages []chatapi.Message
	receipts []chatapi.Receipt // how far the channel's other members read
	more     bool
	loading  bool // an older page is being read
	marked   map[string]int64
	public   map[string]bool  // bridged channels' composer: public replies, switched with Ctrl+P
	pending  []chatapi.File   // files uploaded for the next message
	opener   func(url string) // opens links, when set (tests); else the desktop's opener
	seen     map[string]chatapi.Message
	shown    bool // a conversation was read and shown

	// A first Escape on messages the server refused (escapeDiscard): the
	// second discards them; discardTurn ends the wait of an older one.
	discardArmed   bool
	discardChannel string
	discardTurn    int

	// The thread in the details panel: its first message, its topic once
	// it has one, its messages.
	threadOf       string
	threadTopic    string
	threadMessages []chatapi.Message

	presence    map[string]chatapi.PresenceState // who is there (clientapi.LiveUI)
	recentEmoji []string                         // the emoji picked lately, for the picker
	typing      []chatapi.Typing                 // who is typing
	lastTyping  time.Time                        // when the user's typing was last said
	signIn      *signInScreen
	signingIn   bool // the sign-in screen shows

	shell
	conversation
	detailsState
	exploreState
	searchState
	settingsState
	adminState

	dirty chan struct{}
	// notify shows a desktop notification; open, run on the UI thread
	// when it is clicked, opens the conversation. nil shows none.
	notify func(title, body string, open func())

	// The window's own theme (Settings › Appearance, theme.go): the
	// application, the file the pick is kept in, the page while it shows.
	app       *ui.Application
	themeFile string
	statePath string // what the window remembers (SetStateFile)
	look      *owntheme.Page
}

// SetNotifier gives the window a way to show desktop notifications; it is
// called on the UI thread.
func (thisRef *GUI) SetNotifier(notify func(title, body string, open func())) {
	thisRef.notify = notify
}

// New builds the window's content over client; post runs work on the UI
// thread (the application's Post).
func New(client clientapi.Client, post func(func())) *GUI {
	ctx, stop := context.WithCancel(context.Background())
	thisRef := &GUI{client: client, post: post, ctx: ctx, stop: stop, handles: map[string]chatapi.User{},
		marked: map[string]int64{}, public: map[string]bool{}, seen: map[string]chatapi.Message{}, presence: map[string]chatapi.PresenceState{},
		dirty: make(chan struct{}, 1)}
	thisRef.buildShell()
	return thisRef
}

// Root is the window's content.
func (thisRef *GUI) Root() widget.Component { return thisRef.root }

// Ready reports whether the window shows the org and a conversation read
// from the client daemon: for a picture of it.
func (thisRef *GUI) Ready() bool { return thisRef.shown }

// Start shows the state and refreshes it after updates, which come
// through Take (a clientapi.Following set on the GUI); Close stops.
func (thisRef *GUI) Start() {
	go thisRef.refreshLoop()
	thisRef.composer.RequestFocus()
	thisRef.requestReload()
}

func (thisRef *GUI) Close() { thisRef.stop() }

// --- reading

var _ clientapi.UI = (*GUI)(nil)

// Take is told each update: the window refreshes after a burst of them,
// and tells a notification as it comes (not one kept while it was away).
func (thisRef *GUI) Take(_ context.Context, update clientapi.Update) {
	if update.Kind == clientapi.Notify && update.Notify != nil && thisRef.notify != nil && time.Since(update.At) < time.Minute {
		note := *update.Notify
		// On the UI thread, as everything the window does; not for what the
		// window shows.
		thisRef.post(func() {
			m := note.Message
			if m.ChannelID == thisRef.channel && thisRef.view == viewChat && (thisRef.topic == "" || thisRef.topic == m.TopicID) ||
				thisRef.threadTopic != "" && m.TopicID == thisRef.threadTopic {
				return
			}
			thisRef.notify(note.Title, note.Body, func() { thisRef.openMessage(m) })
		})
	}
	if update.Kind == clientapi.ServerEvent && update.Event != nil &&
		(update.Event.Kind == chatapi.BridgeChanged || update.Event.Kind == chatapi.BridgeRemoved) {
		thisRef.post(func() {
			if thisRef.adminOpen && adminSections[max(0, thisRef.adminList.Selected)].key == "bridges" {
				thisRef.drawAdmin()
			}
		})
	}
	thisRef.requestReload()
}

// Refresh reads the state again, soon.
func (thisRef *GUI) Refresh() { thisRef.requestReload() }

// Lost is told the connection to the client daemon ended.
func (thisRef *GUI) Lost() {
	thisRef.post(func() {
		thisRef.daemonLost = true
		thisRef.drawProblem()
	})
}

func (thisRef *GUI) refreshLoop() {
	for {
		select {
		case <-thisRef.dirty:
		case <-thisRef.ctx.Done():
			return
		}
		sleep(thisRef.ctx, 30*time.Millisecond)
		select {
		case <-thisRef.dirty:
		default:
		}
		thisRef.reload()
	}
}

func (thisRef *GUI) requestReload() {
	select {
	case thisRef.dirty <- struct{}{}:
	default:
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// onUI runs read on the UI thread and waits for it.
func (thisRef *GUI) onUI(read func()) bool {
	done := make(chan struct{})
	thisRef.post(func() { read(); close(done) })
	select {
	case <-done:
		return true
	case <-thisRef.ctx.Done():
		return false
	}
}

// reading is what a reload reads besides the state: the conversation open,
// the thread in the details panel.
type reading struct {
	channel, topic, threadTopic string
	topics                      []chatapi.Topic
	page, thread                chatapi.HistoryPage
	receipts                    []chatapi.Receipt
}

// reload reads the state and the conversation open, and shows them.
func (thisRef *GUI) reload() {
	ctx := thisRef.ctx
	state, err := thisRef.client.State(ctx)
	if err != nil {
		return
	}
	var r reading
	if !thisRef.onUI(func() { r.channel, r.topic, r.threadTopic = thisRef.channel, thisRef.topic, thisRef.threadTopic }) {
		return
	}
	if r.channel == "" || channelIn(state, r.channel) == nil {
		// none open yet, or the one open was deleted: #general
		r.channel, r.topic, r.threadTopic = generalOr(state), "", ""
	}
	if c := channelIn(state, r.channel); c != nil && (c.Member || !c.Private) {
		r.topics, _ = thisRef.client.Topics(ctx, chatapi.TopicQuery{ChannelID: r.channel})
		if r.topic != "" || c.Topics != chatapi.TopicsRequired {
			r.page, _ = thisRef.client.History(ctx, chatapi.HistoryQuery{ChannelID: r.channel, TopicID: r.topic, Limit: historyLimit})
		}
		if r.threadTopic != "" {
			r.thread, _ = thisRef.client.History(ctx, chatapi.HistoryQuery{ChannelID: r.channel, TopicID: r.threadTopic, Limit: historyLimit})
		}
		r.receipts, _ = thisRef.client.Receipts(ctx, r.channel)
	}
	thisRef.post(func() { thisRef.apply(state, r) })
}

// showSignIn shows the sign-in screen in place of the chat, or the chat
// back, as the daemon's connection wants.
func (thisRef *GUI) showSignIn(connection clientapi.Connection) {
	wanted := connection.SignInWanted()
	if wanted {
		thisRef.signIn.show(connection)
	}
	if wanted == thisRef.signingIn {
		return
	}
	thisRef.signingIn = wanted
	thisRef.frame.ClearChildren()
	if wanted {
		thisRef.close()
		widget.DismissPopup(thisRef.root)
		thisRef.frame.AddFlex(thisRef.signIn.root, 1)
		thisRef.frame.RequestLayout()
		thisRef.focus(thisRef.signIn.first())
		return
	}
	thisRef.frame.AddFlex(thisRef.chat, 1)
	thisRef.frame.RequestLayout()
	thisRef.composer.RequestFocus()
}

func (thisRef *GUI) apply(state clientapi.State, r reading) {
	thisRef.daemonLost = false
	thisRef.showSignIn(state.Connection)
	if !state.Known && thisRef.state.Known {
		// Signed out, or another user signed in: nothing of the one before
		// stays in the window.
		thisRef.channel, thisRef.topic, thisRef.newTopic = "", "", ""
		thisRef.closeThread()
		thisRef.messages, thisRef.topics, thisRef.receipts = nil, nil, nil
		clear(thisRef.seen)
		clear(thisRef.marked)
	}
	thisRef.state = state
	clear(thisRef.handles)
	for _, user := range state.Users {
		thisRef.handles[user.ID] = user
	}
	if (thisRef.channel == "" || channelIn(state, thisRef.channel) == nil) && r.channel != "" {
		thisRef.channel, thisRef.topic, thisRef.newTopic = r.channel, "", ""
		thisRef.loadDraft()
	}
	if r.channel == thisRef.channel && r.topic == thisRef.topic {
		page := clientapi.KeepOlder(thisRef.messages, thisRef.more, r.page) // the older messages scrolled up to stay
		thisRef.topics, thisRef.messages, thisRef.more, thisRef.receipts = r.topics, page.Messages, page.More, r.receipts
		thisRef.shown = state.Known
	}
	if r.channel == thisRef.channel && r.threadTopic != "" && r.threadTopic == thisRef.threadTopic {
		thisRef.threadMessages = r.thread.Messages
	}
	for _, message := range append(slices.Clone(r.page.Messages), r.thread.Messages...) {
		thisRef.seen[message.ID] = message
	}
	for _, t := range thisRef.topics {
		if thisRef.threadOf != "" && thisRef.threadTopic == "" && t.RootID == thisRef.threadOf {
			// The thread now exists: its replies once read.
			thisRef.threadTopic = t.ID
			thisRef.requestReload()
		}
		if thisRef.newTopic != "" && t.RootID == "" && strings.EqualFold(t.Title, thisRef.newTopic) {
			// The topic now exists: the panel shows it, its messages once read.
			thisRef.threadOf, thisRef.threadTopic, thisRef.newTopic = "", t.ID, ""
			thisRef.requestReload()
		}
	}
	thisRef.draw()
	thisRef.markRead()
}

// --- drawing

func (thisRef *GUI) draw() {
	thisRef.drawTitle()
	thisRef.drawSidebar()
	thisRef.drawConversation()
	thisRef.drawDetails()
	thisRef.drawProblem()
	thisRef.drawMe()
}

// whole reports whether the conversation shows the whole channel: it always
// does since topics and threads open in the details panel (the owner,
// 2026-11-16); kept for what still asks.
func (thisRef *GUI) whole() bool { return thisRef.topic == "" }

// --- opening

func (thisRef *GUI) current() *clientapi.Channel { return channelIn(thisRef.state, thisRef.channel) }

func (thisRef *GUI) topicByID(id string) *chatapi.Topic {
	for i := range thisRef.topics {
		if thisRef.topics[i].ID == id {
			return &thisRef.topics[i]
		}
	}
	return nil
}

// openChannel shows a channel's conversation (its topic list when it
// keeps every message in a topic).
func (thisRef *GUI) openChannel(id string) {
	if id == thisRef.channel && thisRef.whole() && thisRef.view == viewChat {
		return
	}
	thisRef.saveDraft()
	if id != thisRef.channel {
		thisRef.closeThread()
		if thisRef.panel == panelThread {
			thisRef.panel = panelNone
		}
	}
	thisRef.view = viewChat
	thisRef.showView(viewChat)
	thisRef.channel, thisRef.topic, thisRef.newTopic, thisRef.starting = id, "", "", false
	thisRef.topics, thisRef.messages = nil, nil
	thisRef.pending = nil
	thisRef.loadDraft()
	thisRef.draw()
	thisRef.transcript.End()
	thisRef.requestReload()
}

// openTopic shows a topic of the channel open in the details panel, to the
// right of the conversation (the owner, 2026-11-16); "" closes it.
func (thisRef *GUI) openTopic(id string) {
	if id == "" {
		if thisRef.panel == panelThread {
			thisRef.showPanel(panelNone)
		}
		return
	}
	t := thisRef.topicByID(id)
	if t == nil {
		return
	}
	thisRef.showView(viewChat)
	thisRef.threadOf, thisRef.threadTopic, thisRef.threadMessages = t.RootID, id, nil
	thisRef.showPanel(panelThread)
	thisRef.focus(thisRef.threadComposer)
	thisRef.requestReload()
}

// openMessage opens the conversation a message is in: its channel, its
// topic, or its thread in the details panel.
func (thisRef *GUI) openMessage(m chatapi.Message) {
	thisRef.openChannel(m.ChannelID)
	if m.TopicID != "" {
		thisRef.reloadUntil(func() bool { return thisRef.channel == m.ChannelID && thisRef.topicByID(m.TopicID) != nil },
			func() { thisRef.openTopic(m.TopicID) })
	}
}

// openThread opens a message's thread: its topic in the conversation for a
// named topic's message, else the thread in the details panel.
func (thisRef *GUI) openThread(messageID string) {
	m, ok := thisRef.seen[messageID]
	if !ok {
		return
	}
	if t := thisRef.topicByID(m.TopicID); t != nil && t.RootID == "" {
		thisRef.openTopic(t.ID)
		thisRef.composer.RequestFocus()
		return
	}
	thisRef.openThreadPanel(messageID)
}

// openThreadPanel shows the thread of a message in the details panel, with
// its own composer.
func (thisRef *GUI) openThreadPanel(rootID string) {
	thisRef.threadOf, thisRef.threadTopic, thisRef.threadMessages = rootID, "", nil
	if i := slices.IndexFunc(thisRef.topics, func(t chatapi.Topic) bool { return t.RootID == rootID }); i >= 0 {
		thisRef.threadTopic = thisRef.topics[i].ID
	}
	thisRef.showPanel(panelThread)
	thisRef.focus(thisRef.threadComposer)
	thisRef.requestReload()
}

func (thisRef *GUI) closeThread() {
	thisRef.threadOf, thisRef.threadTopic, thisRef.threadMessages = "", "", nil
}

// step opens the next or previous conversation of the sidebar, or the next
// with unread messages.
func (thisRef *GUI) step(direction int, unreadOnly bool) {
	var channels []*clientapi.Channel
	at := -1
	for _, row := range thisRef.rows {
		if row.channel == nil {
			continue
		}
		if row.channel.ID == thisRef.channel {
			at = len(channels)
		}
		channels = append(channels, row.channel)
	}
	for i := 1; i <= len(channels); i++ {
		next := channels[((at+direction*i)%len(channels)+len(channels))%len(channels)]
		if !unreadOnly || next.Unread > 0 {
			thisRef.openChannel(next.ID)
			return
		}
	}
}

// loadOlder reads the page of messages before those shown, once the
// oldest comes into sight.
func (thisRef *GUI) loadOlder() {
	if !thisRef.more || len(thisRef.messages) == 0 || thisRef.loading {
		return
	}
	thisRef.loading = true
	channel, topic, before := thisRef.channel, thisRef.topic, thisRef.messages[0].Seq
	go func() {
		page, err := thisRef.client.History(thisRef.ctx, chatapi.HistoryQuery{ChannelID: channel, TopicID: topic, BeforeSeq: before, Limit: historyLimit})
		thisRef.post(func() {
			thisRef.loading = false
			if err != nil || channel != thisRef.channel || topic != thisRef.topic || len(thisRef.messages) == 0 || thisRef.messages[0].Seq != before {
				return
			}
			thisRef.messages, thisRef.more = append(page.Messages, thisRef.messages...), page.More
			for _, message := range page.Messages {
				thisRef.seen[message.ID] = message
			}
			thisRef.drawMessages()
		})
	}()
}

// --- reading state

func (thisRef *GUI) markRead() {
	c := thisRef.current()
	if c == nil || !c.Member || c.Unread == 0 || thisRef.view != viewChat || !thisRef.transcript.Following() || thisRef.marked[c.ID] >= c.LastSeq {
		return
	}
	thisRef.marked[c.ID] = c.LastSeq
	id, seq := c.ID, c.LastSeq
	go thisRef.client.MarkRead(thisRef.ctx, chatapi.ReadMark{ChannelID: id, Seq: seq})
}

// --- drafts

func (thisRef *GUI) saveDraft() {
	if thisRef.channel == "" || thisRef.newTopic != "" {
		return
	}
	draft := clientapi.Draft{ChannelID: thisRef.channel, TopicID: thisRef.topic, Text: thisRef.composer.Text}
	saved := ""
	for _, d := range thisRef.state.Drafts {
		if d.ChannelID == draft.ChannelID && d.TopicID == draft.TopicID {
			saved = d.Text
		}
	}
	if draft.Text != saved {
		go thisRef.client.SetDraft(thisRef.ctx, draft)
	}
}

func (thisRef *GUI) loadDraft() {
	text := ""
	if thisRef.newTopic == "" {
		for _, d := range thisRef.state.Drafts {
			if d.ChannelID == thisRef.channel && d.TopicID == thisRef.topic {
				text = d.Text
			}
		}
	}
	thisRef.composer.SetText(text)
}

// reloadThen reads the state again, then runs then on the UI thread: a
// conversation just made is in the state when then opens it.
func (thisRef *GUI) reloadThen(then func()) {
	go func() {
		thisRef.reload()
		thisRef.post(then)
	}()
}

// reloadUntil reads the state again until ready holds (asked on the UI
// thread, once the state read is shown), then runs then there: a channel
// or a topic just made, joined or moved reaches the client daemon by the
// server's event, a moment after the call that made it returned. It gives
// up waiting after ten seconds and runs then anyway.
func (thisRef *GUI) reloadUntil(ready func() bool, then func()) {
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		for {
			thisRef.reload()
			ok := false
			if !thisRef.onUI(func() { ok = ready() }) {
				return
			}
			if ok || time.Now().After(deadline) {
				thisRef.post(then)
				return
			}
			sleep(thisRef.ctx, 40*time.Millisecond)
		}
	}()
}

// known reports whether the client daemon's state has a channel (and the
// user in it, when member says so).
func (thisRef *GUI) known(id string, member bool) func() bool {
	return func() bool {
		c := channelIn(thisRef.state, id)
		return c != nil && (!member || c.Member)
	}
}

// --- helpers

func reason(err error) string {
	text := err.Error()
	if strings.Contains(text, "clientapi: the server is not reachable") {
		return "the server is not reachable now"
	}
	if at := strings.LastIndex(text, "chatapi: "); at >= 0 {
		text = text[at+len("chatapi: "):]
	}
	return text
}

func channelIn(state clientapi.State, id string) *clientapi.Channel {
	for i := range state.Channels {
		if state.Channels[i].ID == id {
			return &state.Channels[i]
		}
	}
	return nil
}

func channelName(state clientapi.State, id string) string {
	if c := channelIn(state, id); c != nil {
		return c.Name
	}
	return ""
}

// generalOr is #general, where the window goes when the channel open is
// deleted (and first), else the first channel of the sidebar.
func generalOr(state clientapi.State) string {
	for _, c := range state.Channels {
		if c.Name == "general" && !c.Direct && c.Member {
			return c.ID
		}
	}
	return firstChannel(state)
}

// firstChannel is the channel opened first: the first the user is in, in
// the sidebar's order (the top level before the groups, by name).
func firstChannel(state clientapi.State) string {
	best := -1
	for i, c := range state.Channels {
		if !c.Member {
			continue
		}
		if best < 0 || sidebarLess(c, state.Channels[best]) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return state.Channels[best].ID
}

func sidebarLess(a, b clientapi.Channel) bool {
	if a.Direct != b.Direct {
		return !a.Direct
	}
	if (a.GroupID == "") != (b.GroupID == "") {
		return a.GroupID == ""
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}

func nameOf(user chatapi.User) string {
	if user.Name != "" {
		return user.Name
	}
	if user.Handle != "" {
		return user.Handle
	}
	return "someone"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func excerptOf(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return text
}

// focus puts the keyboard focus on c.
func (thisRef *GUI) focus(c widget.Component) {
	if f, ok := c.(interface{ RequestFocus() }); ok {
		f.RequestFocus()
	}
}

// focused is the component with the keyboard, or nil.
func (thisRef *GUI) focused() widget.Component {
	if h := thisRef.root.Host(); h != nil {
		return h.Focus()
	}
	return nil
}

func (thisRef *GUI) toast(text string) {
	widgets.ShowToast(thisRef.root, text, widgets.ToastWarning, 4*time.Second)
}

func (thisRef *GUI) told(text string) {
	widgets.ShowToast(thisRef.root, text, widgets.ToastSuccess, 4*time.Second)
}

// background runs a change in the background, and says how it went.
func (thisRef *GUI) background(change func(ctx context.Context) error, failed, succeeded string) {
	go func() {
		err := change(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast(failed + ": " + reason(err))
				return
			}
			if succeeded != "" {
				thisRef.told(succeeded)
			}
		})
	}()
}
