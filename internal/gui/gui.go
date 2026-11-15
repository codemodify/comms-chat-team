// Package gui is the desktop UI: the client daemon's state (clientapi) in
// a window of goframework.io's desktop-ui. Channels and groups on the
// left, the messages of the channel, topic or thread open in the middle,
// its topics and threads on the right, a composer, the connection's state;
// the commands in a menu bar whose shortcuts work anywhere in the window.
// It talks to the client daemon only.
package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/live"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui-widgets/owntheme"
	"goframework.io/desktop-ui/platform"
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
	topic    string
	threadOf string
	newTopic string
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
	rows     []sideRow
	topicIDs []string // the topic list's rows: "" for the whole channel

	presence   map[string]chatapi.PresenceState // who is there (clientapi.LiveUI)
	typing     []chatapi.Typing                 // who is typing
	lastTyping time.Time                        // when the user's typing was last said
	signIn     *signInScreen
	signingIn  bool             // the sign-in screen shows
	frame      *widgets.FlexBox // the chat, or the sign-in screen
	chat       widget.Component // the menu bar, the panes, the status bar
	typingLine *widgets.Label

	root        widget.Component
	org         *widgets.Label
	channelList *widgets.ListView
	title       *widgets.Label
	subtitle    *widgets.Label
	transcript  *transcript
	topicTitle  *widgets.Label
	topicList   *widgets.ListView
	composer    *widgets.TextField
	status      *widgets.StatusBar
	searchList  *widgets.ListView // the search's results, while it shows

	dirty chan struct{}
	// notify shows a desktop notification; open, run on the UI thread
	// when it is clicked, opens the conversation. nil shows none.
	notify func(title, body string, open func())

	// The window's own theme (Account › Appearance, theme.go): the
	// application, the file the pick is kept in, the page while it shows.
	app       *ui.Application
	themeFile string
	look      *owntheme.Page
}

// SetNotifier gives the window a way to show desktop notifications; it is
// called on the UI thread.
func (thisRef *GUI) SetNotifier(notify func(title, body string, open func())) {
	thisRef.notify = notify
}

// sideRow is a row of the channel list: a group's title, or a channel.
type sideRow struct {
	group   string
	channel *clientapi.Channel
}

// New builds the window's content over client; post runs work on the UI
// thread (the application's Post).
func New(client clientapi.Client, post func(func())) *GUI {
	ctx, stop := context.WithCancel(context.Background())
	thisRef := &GUI{client: client, post: post, ctx: ctx, stop: stop, handles: map[string]chatapi.User{},
		marked: map[string]int64{}, public: map[string]bool{}, seen: map[string]chatapi.Message{}, presence: map[string]chatapi.PresenceState{},
		dirty: make(chan struct{}, 1)}

	thisRef.org = widgets.NewTitle("comms-chat-team")
	thisRef.channelList = widgets.NewListView(0, func(i int) string { return thisRef.rowText(i) }, func(i int) { thisRef.openRow(i) })
	thisRef.channelList.Sidebar = true
	thisRef.channelList.ItemDetail = func(i int) string { return thisRef.rowDetail(i) }
	thisRef.channelList.Selectable = func(i int) bool { return i < len(thisRef.rows) && thisRef.rows[i].channel != nil }
	thisRef.channelList.SetAccessibleName("Channels")
	left := widgets.NewColumn().WithGap(6).WithPadding(10, 10, 6, 10)
	left.Add(thisRef.org)
	left.AddFlex(thisRef.channelList, 1)
	left.Add(widgets.NewButton("New channel…", thisRef.newChannel))

	thisRef.title = widgets.NewTitle("")
	thisRef.subtitle = widgets.NewLabel("")
	thisRef.transcript = newTranscript()
	thisRef.transcript.OnActivate = func(key string) {
		if e, ok := thisRef.transcript.byKey[key]; ok && e.id != "" {
			thisRef.openThread(e.id)
		}
	}
	thisRef.transcript.OnLink = thisRef.openLink
	thisRef.transcript.OnTop = thisRef.loadOlder
	thisRef.composer = widgets.NewTextField("", "Message", nil)
	thisRef.composer.SetAccessibleName("Message")
	thisRef.composer.OnSubmit = func(string) { thisRef.send() }
	thisRef.composer.OnInput = thisRef.typed
	thisRef.typingLine = widgets.NewLabel("")
	thisRef.typingLine.SetAccessibleName("Who is typing")
	composerRow := widgets.NewRow().WithGap(8).WithPadding(14, 8, 14, 12)
	composerRow.AddFlex(thisRef.composer, 1)
	composerRow.Add(widgets.NewButton("Send", thisRef.send))
	header := widgets.NewColumn(thisRef.title, thisRef.subtitle).WithGap(2).WithPadding(14, 10, 14, 8)
	center := widgets.NewColumn(header, widgets.NewSeparator()).WithGap(0)
	center.AddFlex(thisRef.transcript, 1)
	center.Add(widgets.NewSeparator())
	center.Add(widgets.NewRow(thisRef.typingLine).WithPadding(14, 4, 14, 0))
	center.Add(composerRow)

	thisRef.topicTitle = widgets.NewTitle("Threads")
	thisRef.topicList = widgets.NewListView(0, func(i int) string { return thisRef.topicText(i) }, func(i int) { thisRef.openTopicRow(i) })
	thisRef.topicList.ItemDetail = func(i int) string { return thisRef.topicDetail(i) }
	thisRef.topicList.SetAccessibleName("Topics and threads")
	right := widgets.NewColumn(thisRef.topicTitle).WithGap(6).WithPadding(10, 10, 10, 10)
	right.AddFlex(thisRef.topicList, 1)
	right.Add(widgets.NewButton("New topic…", thisRef.newTopicDialog))

	inner := widgets.NewSplitter(widgets.SplitColumns, center, right)
	inner.Ratio, inner.MinA, inner.MinB = 0.74, 320, 180
	outer := widgets.NewSplitter(widgets.SplitColumns, left, inner)
	outer.Ratio, outer.MinA, outer.MinB = 0.2, 180, 480

	thisRef.status = widgets.NewStatusBar("connecting to the client daemon…", "")
	body := widgets.NewColumn(thisRef.menuBar()).WithGap(0)
	body.AddFlex(outer, 1)
	body.Add(thisRef.status)
	thisRef.chat = body
	thisRef.signIn = newSignInScreen(thisRef)
	thisRef.frame = widgets.NewColumn().WithGap(0)
	thisRef.frame.AddFlex(body, 1)
	thisRef.root = newRoot(thisRef.frame, thisRef.handleKey)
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

func (thisRef *GUI) menuBar() *widgets.MenuBar {
	item := func(text, shortcut string, on func()) *widgets.MenuItem {
		it := widgets.Item(text, on)
		it.Shortcut = shortcut
		return it
	}
	return widgets.NewMenuBar(
		widgets.NewMenu("&Chat",
			item("&Switch to…", "Ctrl+K", thisRef.switcher),
			item("Searc&h…", "Ctrl+F", thisRef.search),
			item("&Next channel", "Alt+Down", func() { thisRef.step(1, false) }),
			item("&Previous channel", "Alt+Up", func() { thisRef.step(-1, false) }),
			item("Next &unread", "Alt+A", func() { thisRef.step(1, true) }),
			&widgets.MenuItem{Separator: true},
			item("New &direct message…", "Ctrl+O", thisRef.newDirect),
			item("New &channel…", "Ctrl+N", thisRef.newChannel),
			item("&Join channel", "Ctrl+J", thisRef.join),
			item("Channel se&ttings…", "", thisRef.channelSettings),
		),
		widgets.NewMenu("&Conversation",
			item("New &topic…", "Ctrl+T", thisRef.newTopicDialog),
			item("&Reply in thread", "Ctrl+R", func() {
				if id := thisRef.transcript.selectedID(); id != "" {
					thisRef.openThread(id)
				}
			}),
			item("&Back to the channel", "Escape", func() { thisRef.openTopic("") }),
			&widgets.MenuItem{Separator: true},
			item("React 👍", "Ctrl+Shift+Y", func() { thisRef.act("thumbsup", thisRef.transcript.selectedID()) }),
			item("Re&act…", "Ctrl+Shift+R", func() { thisRef.act("react", thisRef.transcript.selectedID()) }),
			item("&Edit message…", "Ctrl+Shift+E", func() { thisRef.act("edit", thisRef.transcript.selectedID()) }),
			item("De&lete message…", "Ctrl+Shift+D", func() { thisRef.act("delete", thisRef.transcript.selectedID()) }),
			item("Res&olve topic", "", thisRef.toggleResolved),
			&widgets.MenuItem{Separator: true},
			item("Send &publicly (bridged channels)", "Ctrl+P", thisRef.togglePublic),
			item("Appro&ve an agent's message…", "Ctrl+Shift+A", func() { thisRef.act("approve", thisRef.transcript.selectedID()) }),
			item("Attach a &file…", "Ctrl+U", thisRef.attachFile),
			item("Read &receipts on or off", "", thisRef.toggleReceipts),
			item("&Save the message's files", "Ctrl+Shift+S", func() { thisRef.act("save", thisRef.transcript.selectedID()) }),
			&widgets.MenuItem{Separator: true},
			item("Retry &unsent", "Alt+R", func() { thisRef.outbox(true) }),
			item("&Discard unsent", "Alt+X", func() { thisRef.outbox(false) }),
		),
		widgets.NewMenu("&Account",
			item("&Account and sign-in…", "", thisRef.account),
			item("&Devices…", "", thisRef.devices),
			item("Do &not disturb…", "", thisRef.doNotDisturb),
			item("Appearance…", "", thisRef.appearance), // no mnemonic: keys await the owner's review
			&widgets.MenuItem{Separator: true},
			item("Sign &out…", "", thisRef.confirmSignOut),
		),
	)
}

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
			if note.Message.ChannelID == thisRef.channel && (thisRef.topic == "" || thisRef.topic == note.Message.TopicID) {
				return
			}
			thisRef.notify(note.Title, note.Body, func() {
				thisRef.openChannel(note.Message.ChannelID)
				if note.Message.TopicID != "" {
					thisRef.openTopic(note.Message.TopicID)
				}
			})
		})
	}
	thisRef.requestReload()
}

// Refresh reads the state again, soon.
func (thisRef *GUI) Refresh() { thisRef.requestReload() }

// Lost is told the connection to the client daemon ended.
func (thisRef *GUI) Lost() {
	thisRef.post(func() { thisRef.status.Set(0, "The client daemon is not reachable; connecting again…") })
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

// reload reads the state and the conversation open, and shows them.
func (thisRef *GUI) reload() {
	ctx := thisRef.ctx
	state, err := thisRef.client.State(ctx)
	if err != nil {
		return
	}
	var channel, topic string
	if !thisRef.onUI(func() { channel, topic = thisRef.channel, thisRef.topic }) {
		return
	}
	if channel == "" {
		channel = firstChannel(state)
	}
	var topics []chatapi.Topic
	var page chatapi.HistoryPage
	var receipts []chatapi.Receipt
	if c := channelIn(state, channel); c != nil && (c.Member || !c.Private) {
		topics, _ = thisRef.client.Topics(ctx, chatapi.TopicQuery{ChannelID: channel})
		page, _ = thisRef.client.History(ctx, chatapi.HistoryQuery{ChannelID: channel, TopicID: topic, Limit: historyLimit})
		receipts, _ = thisRef.client.Receipts(ctx, channel)
	}
	thisRef.post(func() { thisRef.apply(state, channel, topic, topics, page, receipts) })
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
		thisRef.frame.AddFlex(thisRef.signIn.root, 1)
		thisRef.frame.RequestLayout()
		thisRef.focus(thisRef.signIn.first())
		return
	}
	thisRef.frame.AddFlex(thisRef.chat, 1)
	thisRef.frame.RequestLayout()
	thisRef.composer.RequestFocus()
}

func (thisRef *GUI) apply(state clientapi.State, channel, topic string, topics []chatapi.Topic, page chatapi.HistoryPage, receipts []chatapi.Receipt) {
	thisRef.showSignIn(state.Connection)
	if !state.Known && thisRef.state.Known {
		// Signed out, or another user signed in: nothing of the one before
		// stays in the window.
		thisRef.channel, thisRef.topic, thisRef.threadOf, thisRef.newTopic = "", "", "", ""
		thisRef.messages, thisRef.topics, thisRef.receipts = nil, nil, nil
		clear(thisRef.seen)
		clear(thisRef.marked)
		thisRef.org.SetText("comms-chat-team")
	}
	thisRef.state = state
	clear(thisRef.handles)
	for _, user := range state.Users {
		thisRef.handles[user.ID] = user
	}
	if thisRef.channel == "" && channel != "" {
		thisRef.channel = channel
		thisRef.loadDraft()
	}
	if channel == thisRef.channel && topic == thisRef.topic {
		page = clientapi.KeepOlder(thisRef.messages, thisRef.more, page) // the older messages scrolled up to stay
		thisRef.topics, thisRef.messages, thisRef.more, thisRef.receipts = topics, page.Messages, page.More, receipts
		thisRef.shown = state.Known
	}
	for _, message := range page.Messages {
		thisRef.seen[message.ID] = message
	}
	for _, t := range thisRef.topics {
		if thisRef.threadOf != "" && t.RootID == thisRef.threadOf || thisRef.newTopic != "" && t.RootID == "" && strings.EqualFold(t.Title, thisRef.newTopic) {
			// The topic now exists: show it, its messages once read (those
			// held are the channel's).
			thisRef.topic, thisRef.threadOf, thisRef.newTopic = t.ID, "", ""
			thisRef.messages = nil
			thisRef.requestReload()
		}
	}
	thisRef.draw()
	thisRef.markRead()
}

// --- drawing

func (thisRef *GUI) draw() {
	thisRef.drawSidebar()
	thisRef.drawHeader()
	thisRef.drawMessages()
	thisRef.drawTopics()
	thisRef.drawTyping()
	thisRef.drawStatus()
}

func (thisRef *GUI) drawSidebar() {
	if thisRef.state.Known {
		thisRef.org.SetText(thisRef.state.Org.Name)
	}
	thisRef.rows = thisRef.rows[:0]
	byName := func(a, b *clientapi.Channel) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	grouped := map[string][]*clientapi.Channel{}
	var direct []*clientapi.Channel
	for i := range thisRef.state.Channels {
		c := &thisRef.state.Channels[i]
		if c.Direct {
			direct = append(direct, c)
			continue
		}
		grouped[c.GroupID] = append(grouped[c.GroupID], c)
	}
	top := grouped[""]
	slices.SortFunc(top, byName)
	for _, c := range top {
		thisRef.rows = append(thisRef.rows, sideRow{channel: c})
	}
	groups := slices.Clone(thisRef.state.Groups)
	slices.SortFunc(groups, func(a, b chatapi.Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	for _, g := range groups {
		thisRef.rows = append(thisRef.rows, sideRow{group: g.Name})
		in := grouped[g.ID]
		slices.SortFunc(in, byName)
		for _, c := range in {
			thisRef.rows = append(thisRef.rows, sideRow{channel: c})
		}
	}
	if len(direct) > 0 {
		thisRef.rows = append(thisRef.rows, sideRow{group: "Direct messages"})
		slices.SortFunc(direct, func(a, b *clientapi.Channel) int {
			return strings.Compare(thisRef.directName(a), thisRef.directName(b))
		})
		for _, c := range direct {
			thisRef.rows = append(thisRef.rows, sideRow{channel: c})
		}
	}
	thisRef.channelList.Count = len(thisRef.rows)
	for i, row := range thisRef.rows {
		if row.channel != nil && row.channel.ID == thisRef.channel {
			thisRef.channelList.Selected = i
		}
	}
	thisRef.channelList.RequestLayout()
	thisRef.channelList.Invalidate()
}

func (thisRef *GUI) rowText(i int) string {
	if i >= len(thisRef.rows) {
		return ""
	}
	row := thisRef.rows[i]
	if row.channel == nil {
		return strings.ToUpper(row.group)
	}
	muted := ""
	if thisRef.state.Prefs.Level(row.channel.ID) == chatapi.NotifyNone {
		muted = "  (muted)"
	}
	if row.channel.Direct {
		mark := "@"
		var others []string
		for _, id := range row.channel.Members {
			if id != thisRef.state.Me.ID {
				others = append(others, id)
			}
		}
		if len(others) == 1 {
			mark = live.Mark(thisRef.presence[others[0]])
		}
		return "   " + mark + " " + thisRef.directName(row.channel) + muted
	}
	mark := "# "
	if row.channel.Private {
		mark = "🔒 "
	}
	indent := ""
	if row.channel.GroupID != "" {
		indent = "   "
	}
	name := indent + mark + row.channel.Name
	if row.channel.Bridge != "" {
		name += "  ⇄"
	}
	if !row.channel.Member {
		name += "  (not joined)"
	}
	return name + muted
}

func (thisRef *GUI) rowDetail(i int) string {
	if i >= len(thisRef.rows) || thisRef.rows[i].channel == nil || !thisRef.rows[i].channel.Member {
		return ""
	}
	c := thisRef.rows[i].channel
	switch {
	case c.Mentions > 0:
		return fmt.Sprintf("@%d", c.Mentions)
	case c.Unread > 0 && thisRef.state.Prefs.Level(c.ID) != chatapi.NotifyNone:
		return fmt.Sprint(c.Unread)
	}
	return ""
}

func (thisRef *GUI) drawHeader() {
	c := thisRef.current()
	if c == nil {
		title := "Waiting for the server…"
		if thisRef.state.Known {
			title = "No channel yet"
		}
		thisRef.title.SetText(title)
		thisRef.subtitle.SetText("")
		return
	}
	title := "# " + c.Name
	if c.Private {
		title = "🔒 " + c.Name
	}
	placeholder := "Message #" + c.Name
	if c.Direct {
		title, placeholder = "@ "+thisRef.directName(c), "Message "+thisRef.directName(c)
	}
	switch {
	case thisRef.topic != "":
		if t := thisRef.topicByID(thisRef.topic); t != nil {
			title += "  ›  " + t.Title
			if t.Resolved {
				title += "  ✔"
			}
			placeholder = "Reply in " + t.Title
		}
	case thisRef.threadOf != "":
		title += "  ›  new thread"
		placeholder = "Reply in a new thread"
	case thisRef.newTopic != "":
		title += "  ›  " + thisRef.newTopic + " (new)"
		placeholder = "First message of " + thisRef.newTopic
	case c.Topics == chatapi.TopicsRequired:
		placeholder = "Message #" + c.Name + " (asks for a topic)"
	}
	sub := c.Purpose
	if c.Bridge != "" {
		platform := strings.TrimPrefix(c.Bridge, "bridge-")
		if thisRef.isPublic(c) {
			title += "  ⇄ " + platform
			sub = "Replies are PUBLIC on " + platform + " (Conversation › Send publicly, Ctrl+P: internal notes)."
			placeholder = "PUBLIC on " + platform + ": " + placeholder
		} else {
			title += "  ⇄ " + platform
			sub = "Internal notes: the team sees them, " + platform + " does not (Ctrl+P: public replies)."
			placeholder = "Internal note: " + placeholder
		}
	}
	thisRef.title.SetText(title)
	if !c.Member && !c.Private {
		sub = "You are not in this channel: Chat › Join channel (Ctrl+J)."
	}
	thisRef.subtitle.SetText(sub)
	thisRef.composer.Placeholder = placeholder
	thisRef.composer.Invalidate()
}

func (thisRef *GUI) drawMessages() {
	c := thisRef.current()
	empty := "No messages yet."
	if c == nil {
		empty = ""
	} else if !c.Member && c.Private {
		empty = "This channel is private."
	}
	thisRef.transcript.setEntries(thisRef.entries(c), empty) // following the newest while it did
}

func (thisRef *GUI) whole() bool {
	return thisRef.topic == "" && thisRef.threadOf == "" && thisRef.newTopic == ""
}

// entries are the messages of the conversation open, and the outbox's for
// it, as the transcript shows them.
func (thisRef *GUI) entries(c *clientapi.Channel) []entry {
	if c == nil {
		return nil
	}
	var out []entry
	threads := map[string]chatapi.Topic{}
	for _, t := range thisRef.topics {
		if t.RootID != "" {
			threads[t.RootID] = t
		}
	}
	if t := thisRef.topicByID(thisRef.topic); t != nil && t.RootID != "" {
		if root, ok := thisRef.seen[t.RootID]; ok {
			e := thisRef.entryOf(root)
			e.root = true
			out = append(out, e)
		}
	}
	if thisRef.more && thisRef.whole() {
		out = append(out, entry{text: "Older messages are read as they come into sight…", muted: true, grouped: true})
	}
	var previous *chatapi.Message
	for i := range thisRef.messages {
		m := thisRef.messages[i]
		tag := ""
		if thisRef.whole() && m.TopicID != "" {
			t := thisRef.topicByID(m.TopicID)
			if t != nil && t.RootID != "" {
				continue
			}
			if t != nil {
				tag = t.Title
			}
		}
		if thisRef.threadOf != "" && m.ID != thisRef.threadOf {
			continue
		}
		e := thisRef.entryOf(m)
		e.tag = tag
		e.grouped = previous != nil && previous.AuthorID == m.AuthorID && tag == "" && m.Created.Sub(previous.Created) < 5*time.Minute
		var notes []string
		for _, f := range m.Files {
			notes = append(notes, attach.Label(f))
		}
		for _, r := range m.Reactions {
			notes = append(notes, fmt.Sprintf("%s %d", r.Emoji, len(r.Users)))
		}
		if t, ok := threads[m.ID]; ok && thisRef.whole() {
			notes = append(notes, fmt.Sprintf("↳ %d %s", t.Replies, plural(t.Replies, "reply", "replies")))
		}
		if i == len(thisRef.messages)-1 {
			var who []string
			for _, id := range seenBy(thisRef.receipts, m, thisRef.state.Me.ID) {
				who = append(who, nameOf(thisRef.handles[id]))
			}
			if len(who) > 0 {
				notes = append(notes, "✓ Seen by "+strings.Join(who, ", "))
			}
		}
		e.note = strings.Join(notes, "    ")
		out = append(out, e)
		previous = &thisRef.messages[i]
	}
	me := thisRef.state.Me
	for _, item := range thisRef.state.Outbox {
		if item.Message.ChannelID != c.ID || !thisRef.inView(item.Message) {
			continue
		}
		e := entry{key: "outbox:" + item.ClientMsgID, author: nameOf(me), color: avatarColor(me.ID), meta: "@" + me.Handle, text: item.Message.Text, markdown: true, muted: true, note: "sending…"}
		if item.State == clientapi.Failed {
			e.note, e.noteBad = "Not sent: "+item.Error+" (Conversation › Retry or Discard)", true
		}
		out = append(out, e)
	}
	return out
}

func (thisRef *GUI) entryOf(m chatapi.Message) entry {
	user := thisRef.handles[m.AuthorID]
	e := entry{id: m.ID, author: nameOf(user), color: avatarColor(m.AuthorID), meta: "@" + user.Handle + " · " + m.Created.Local().Format("15:04"), text: m.Text,
		markdown: true}
	if m.Deleted {
		e.text, e.muted, e.markdown = "(deleted)", true, false
	} else if m.Edited != nil {
		e.suffix = "  (edited)"
	}
	e.mention = slices.Contains(m.Mentions, thisRef.state.Me.ID)
	if m.Public {
		e.meta += " · ⇄ public"
	}
	if m.AwaitingApproval {
		e.meta += " · ⧗ awaiting approval"
	}
	return e
}

// seenBy returns who, besides its author and me, read as far as a
// message, as the receipts tell.
func seenBy(receipts []chatapi.Receipt, message chatapi.Message, me string) []string {
	var who []string
	for _, receipt := range receipts {
		if receipt.Seen(message) && receipt.UserID != message.AuthorID && receipt.UserID != me && !slices.Contains(who, receipt.UserID) {
			who = append(who, receipt.UserID)
		}
	}
	return who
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

func (thisRef *GUI) inView(out clientapi.Outgoing) bool {
	switch {
	case thisRef.topic != "":
		t := thisRef.topicByID(thisRef.topic)
		return out.TopicID == thisRef.topic || t != nil && (t.RootID != "" && out.ThreadOf == t.RootID || strings.EqualFold(out.TopicTitle, t.Title))
	case thisRef.threadOf != "":
		return out.ThreadOf == thisRef.threadOf
	case thisRef.newTopic != "":
		return strings.EqualFold(out.TopicTitle, thisRef.newTopic)
	}
	return out.ThreadOf == ""
}

func (thisRef *GUI) drawTopics() {
	c := thisRef.current()
	thisRef.topicIDs = thisRef.topicIDs[:0]
	if c != nil {
		thisRef.topicIDs = append(thisRef.topicIDs, "")
		for _, t := range thisRef.topics {
			thisRef.topicIDs = append(thisRef.topicIDs, t.ID)
		}
		if c.Topics == chatapi.TopicsRequired {
			thisRef.topicTitle.SetText("Topics")
		} else {
			thisRef.topicTitle.SetText("Threads")
		}
	}
	thisRef.topicList.Count = len(thisRef.topicIDs)
	thisRef.topicList.Selected = max(slices.Index(thisRef.topicIDs, thisRef.topic), 0)
	thisRef.topicList.RequestLayout()
	thisRef.topicList.Invalidate()
}

func (thisRef *GUI) topicText(i int) string {
	if i >= len(thisRef.topicIDs) {
		return ""
	}
	if thisRef.topicIDs[i] == "" {
		if c := thisRef.current(); c != nil && c.Direct {
			return "All messages"
		} else if c != nil {
			return "All of #" + c.Name
		}
		return ""
	}
	t := thisRef.topicByID(thisRef.topicIDs[i])
	if t == nil {
		return ""
	}
	mark := "• "
	if t.RootID != "" {
		mark = "↳ "
	}
	if t.Resolved {
		mark = "✔ "
	}
	if thisRef.state.Unread(*t) {
		mark = "● "
	}
	return mark + t.Title
}

func (thisRef *GUI) topicDetail(i int) string {
	if i >= len(thisRef.topicIDs) || thisRef.topicIDs[i] == "" {
		return ""
	}
	if t := thisRef.topicByID(thisRef.topicIDs[i]); t != nil {
		return fmt.Sprint(t.Replies)
	}
	return ""
}

func (thisRef *GUI) drawStatus() {
	c := thisRef.state.Connection
	words := map[clientapi.ConnectionState]string{clientapi.Online: "● online", clientapi.Syncing: "◐ catching up",
		clientapi.Offline: "○ offline: no server set up", clientapi.Connecting: "◌ connecting", clientapi.SignedOut: "○ signed out"}
	left := words[c.State]
	if c.State == clientapi.Connecting && c.Error != "" {
		left += " (" + c.Error + ")"
	}
	if c.State == clientapi.Online {
		if state, ok := thisRef.presence[thisRef.state.Me.ID]; ok && state != chatapi.PresenceOnline {
			left += " (" + live.Words(state) + ")"
		}
		if quiet := live.QuietWords(thisRef.state.Prefs, time.Now()); quiet != "" {
			left += " · " + quiet
		}
	}
	if thisRef.state.Known {
		left = thisRef.state.Org.Name + " · @" + thisRef.state.Me.Handle + " · " + left
	}
	pending, failed := 0, 0
	for _, item := range thisRef.state.Outbox {
		if item.State == clientapi.Failed {
			failed++
		} else {
			pending++
		}
	}
	right := ""
	for _, f := range thisRef.pending {
		right += attach.Label(f) + "  "
	}
	if len(thisRef.pending) > 0 {
		right += "(Return sends)  "
	}
	if pending > 0 {
		right += fmt.Sprintf("%d sending  ", pending)
	}
	if failed > 0 {
		right += fmt.Sprintf("%d not sent", failed)
	}
	thisRef.status.SetParts(left, right)
}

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

func (thisRef *GUI) openRow(i int) {
	if i >= 0 && i < len(thisRef.rows) && thisRef.rows[i].channel != nil {
		thisRef.openChannel(thisRef.rows[i].channel.ID)
	}
}

func (thisRef *GUI) openChannel(id string) {
	if id == thisRef.channel && thisRef.whole() {
		return
	}
	thisRef.saveDraft()
	thisRef.channel, thisRef.topic, thisRef.threadOf, thisRef.newTopic = id, "", "", ""
	thisRef.topics, thisRef.messages = nil, nil
	thisRef.loadDraft()
	thisRef.draw()
	thisRef.transcript.End()
	thisRef.requestReload()
}

func (thisRef *GUI) openTopicRow(i int) {
	if i >= 0 && i < len(thisRef.topicIDs) {
		thisRef.openTopic(thisRef.topicIDs[i])
	}
}

func (thisRef *GUI) openTopic(id string) {
	if id == thisRef.topic && thisRef.threadOf == "" && thisRef.newTopic == "" {
		return
	}
	thisRef.saveDraft()
	thisRef.topic, thisRef.threadOf, thisRef.newTopic = id, "", ""
	thisRef.messages = nil
	thisRef.loadDraft()
	thisRef.draw()
	thisRef.requestReload()
}

func (thisRef *GUI) openThread(messageID string) {
	for _, m := range thisRef.messages {
		if m.ID != messageID {
			continue
		}
		if m.TopicID != "" {
			thisRef.openTopic(m.TopicID)
		} else if i := slices.IndexFunc(thisRef.topics, func(t chatapi.Topic) bool { return t.RootID == messageID }); i >= 0 {
			thisRef.openTopic(thisRef.topics[i].ID)
		} else {
			thisRef.saveDraft()
			thisRef.topic, thisRef.threadOf, thisRef.newTopic = "", messageID, ""
			thisRef.loadDraft()
			thisRef.draw()
		}
		thisRef.composer.RequestFocus()
		return
	}
}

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
	if c == nil || !c.Member || c.Unread == 0 || !thisRef.transcript.Following() || thisRef.marked[c.ID] >= c.LastSeq {
		return
	}
	thisRef.marked[c.ID] = c.LastSeq
	id, seq := c.ID, c.LastSeq
	go thisRef.client.MarkRead(thisRef.ctx, chatapi.ReadMark{ChannelID: id, Seq: seq})
}

// --- sending

func (thisRef *GUI) send() {
	text := thisRef.composer.Text
	c := thisRef.current()
	if strings.TrimSpace(text) == "" && len(thisRef.pending) == 0 || c == nil {
		return
	}
	if !c.Member {
		thisRef.toast("Join #" + c.Name + " first: Chat › Join channel.")
		return
	}
	out := clientapi.Outgoing{ChannelID: c.ID, Text: text}
	for _, f := range thisRef.pending {
		out.Files = append(out.Files, f.ID)
	}
	if c.Bridge != "" {
		public := thisRef.isPublic(c)
		out.Public = &public
	}
	switch {
	case thisRef.topic != "":
		out.TopicID = thisRef.topic
	case thisRef.threadOf != "":
		out.ThreadOf = thisRef.threadOf
	case thisRef.newTopic != "":
		out.TopicTitle = thisRef.newTopic
	case c.Topics == chatapi.TopicsRequired:
		thisRef.ask("New topic", "This channel keeps every message in a topic. What is this one about?", "Start", func(title string) {
			thisRef.newTopic = title
			thisRef.drawHeader()
			thisRef.send()
		})
		return
	}
	thisRef.composer.SetText("")
	thisRef.pending = nil
	thisRef.drawStatus()
	draft := clientapi.Draft{ChannelID: c.ID, TopicID: thisRef.topic}
	thisRef.transcript.End()
	go func() {
		if _, err := thisRef.client.Send(thisRef.ctx, out); err != nil {
			thisRef.post(func() { thisRef.toast("Not sent: " + reason(err)) })
			return
		}
		thisRef.client.SetDraft(thisRef.ctx, draft)
	}()
}

func (thisRef *GUI) outbox(retry bool) {
	var ids []string
	for _, item := range thisRef.state.Outbox {
		if item.State == clientapi.Failed && item.Message.ChannelID == thisRef.channel {
			ids = append(ids, item.ClientMsgID)
		}
	}
	go func() {
		for _, id := range ids {
			if retry {
				thisRef.client.Retry(thisRef.ctx, id)
			} else {
				thisRef.client.Discard(thisRef.ctx, id)
			}
		}
	}()
}

// --- drafts

func (thisRef *GUI) saveDraft() {
	if thisRef.channel == "" || thisRef.threadOf != "" || thisRef.newTopic != "" {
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
	if thisRef.threadOf == "" && thisRef.newTopic == "" {
		for _, d := range thisRef.state.Drafts {
			if d.ChannelID == thisRef.channel && d.TopicID == thisRef.topic {
				text = d.Text
			}
		}
	}
	thisRef.composer.SetText(text)
}

// --- dialogs

// openLink opens a link of a message with the desktop's application for
// it (the OpenURI portal, or xdg-open), never something a command line
// reads as an option.
func (thisRef *GUI) openLink(url string) {
	if !platform.ValidOpenURI(url) {
		return
	}
	if thisRef.opener != nil {
		thisRef.opener(url)
		return
	}
	go func() {
		if err := platform.OpenURI(url, platform.OpenURIOptions{}); err != nil {
			thisRef.post(func() { thisRef.toast("Not opened: " + err.Error()) })
		}
	}()
}

func (thisRef *GUI) toast(text string) {
	widgets.ShowToast(thisRef.root, text, widgets.ToastWarning, 4*time.Second)
}

// dialog shows a modal card: its body (fields, a list) above its buttons,
// as desktop-ui lays a dialog out, focus on first.
func (thisRef *GUI) dialog(title string, body widget.Component, first widget.Component, actions ...widget.Component) {
	card := widgets.NewPanel(title, widgets.DialogContent(body, actions...))
	card.Window, card.Raised = true, true
	card.OnClose = func() { widget.DismissOverlay(thisRef.root) }
	overlay := widgets.NewOverlay(card)
	overlay.Modal = true
	overlay.InitialFocus = first
	widget.ShowOverlay(thisRef.root, overlay)
}

func (thisRef *GUI) close() { widget.DismissOverlay(thisRef.root) }

// ask asks for a line of text in a dialog, and gives it to then.
func (thisRef *GUI) ask(title, question, action string, then func(string)) {
	thisRef.askWith(title, question, action, "", then)
}

// askWith is ask with the field filled.
func (thisRef *GUI) askWith(title, question, action, text string, then func(string)) {
	field := widgets.NewTextField(text, "", nil)
	field.SetAccessibleName(title)
	done := func() {
		text := strings.TrimSpace(field.Text)
		thisRef.close()
		if text != "" {
			then(text)
		}
	}
	field.OnSubmit = func(string) { done() }
	label := widgets.NewLabel(question)
	label.Wrap = true
	thisRef.dialog(title, widgets.NewColumn(label, field).WithGap(10), field,
		widgets.NewButton("Cancel", thisRef.close), widgets.NewButton(action, done))
}

func (thisRef *GUI) newTopicDialog() {
	if thisRef.current() == nil {
		return
	}
	thisRef.ask("New topic", "The topic's title. Its first message starts it.", "Start", func(title string) {
		thisRef.saveDraft()
		thisRef.topic, thisRef.threadOf, thisRef.newTopic = "", "", title
		for _, t := range thisRef.topics {
			if t.RootID == "" && strings.EqualFold(t.Title, title) {
				thisRef.topic, thisRef.newTopic = t.ID, ""
			}
		}
		thisRef.loadDraft()
		thisRef.draw()
		thisRef.requestReload()
		thisRef.composer.RequestFocus()
	})
}

func (thisRef *GUI) newChannel() {
	name := widgets.NewTextField("", "name", nil)
	name.SetAccessibleName("Channel name")
	private := widgets.NewCheckbox("Private: members only", false, nil)
	required := widgets.NewCheckbox("Every message in a topic", false, nil)
	create := func() {
		channel := chatapi.NewChannel{Name: strings.TrimPrefix(strings.TrimSpace(name.Text), "#"), Private: private.Checked, Topics: chatapi.TopicsOptional}
		if required.Checked {
			channel.Topics = chatapi.TopicsRequired
		}
		if c := thisRef.current(); c != nil {
			channel.GroupID = c.GroupID
		}
		thisRef.close()
		if channel.Name == "" {
			return
		}
		go func() {
			made, err := thisRef.client.CreateChannel(thisRef.ctx, channel)
			thisRef.post(func() {
				if err != nil {
					thisRef.toast("Not made: " + reason(err))
					return
				}
				thisRef.channel = ""
				thisRef.openChannel(made.ID)
			})
		}()
	}
	name.OnSubmit = func(string) { create() }
	thisRef.dialog("New channel", widgets.NewColumn(widgets.NewLabel("Its name, and who may read it."), name, private, required).WithGap(10), name,
		widgets.NewButton("Cancel", thisRef.close), widgets.NewButton("Create", create))
}

func (thisRef *GUI) switcher() {
	field := widgets.NewTextField("", "Jump to a channel", nil)
	var shown []*clientapi.Channel
	list := widgets.NewListView(0, func(i int) string {
		if i < len(shown) && shown[i].Direct {
			return "@ " + thisRef.directName(shown[i])
		} else if i < len(shown) {
			return "# " + shown[i].Name
		}
		return ""
	}, nil)
	list.ItemDetail = func(i int) string {
		if i < len(shown) && shown[i].Unread > 0 {
			return fmt.Sprint(shown[i].Unread)
		}
		return ""
	}
	fill := func(typed string) {
		shown = shown[:0]
		for _, row := range thisRef.rows {
			if row.channel == nil {
				continue
			}
			name := row.channel.Name
			if row.channel.Direct {
				name = thisRef.directName(row.channel)
			}
			if strings.Contains(strings.ToLower(name), strings.ToLower(strings.TrimLeft(typed, "#@ "))) {
				shown = append(shown, row.channel)
			}
		}
		list.Count, list.Selected = len(shown), 0
		list.RequestLayout()
		list.Invalidate()
	}
	go_ := func(i int) {
		widget.DismissOverlay(thisRef.root)
		if i >= 0 && i < len(shown) {
			thisRef.openChannel(shown[i].ID)
		}
		thisRef.composer.RequestFocus()
	}
	field.OnChange = fill
	field.OnSubmit = func(string) { go_(list.Selected) }
	list.OnActivate = go_
	fill("")
	thisRef.dialog("Switch to", widgets.NewColumn(field, widgets.NewHeightBox(240, list)).WithGap(10), field,
		widgets.NewButton("Cancel", thisRef.close))
}

// search finds messages (on Return), and opens the conversation of the
// one chosen.
func (thisRef *GUI) search() {
	field := widgets.NewTextField("", "words, from:@handle, in:#channel, before:2026-11-03", nil)
	field.SetAccessibleName("Search")
	note := widgets.NewLabel("Return searches.")
	var hits []chatapi.SearchHit
	list := widgets.NewListView(0, func(i int) string {
		if i >= len(hits) {
			return ""
		}
		hit := hits[i]
		snippet := strings.NewReplacer("\x02", "", "\x03", "", "\n", " ").Replace(hit.Snippet)
		where := "#" + channelName(thisRef.state, hit.Message.ChannelID)
		return where + "  " + nameOf(thisRef.handles[hit.Message.AuthorID]) + ":  " + snippet
	}, nil)
	list.ItemDetail = func(i int) string {
		if i < len(hits) {
			return hits[i].Message.Created.Local().Format("Jan 2 15:04")
		}
		return ""
	}
	list.SetAccessibleName("Messages found")
	open := func(i int) {
		if i < 0 || i >= len(hits) {
			return
		}
		m := hits[i].Message
		widget.DismissOverlay(thisRef.root)
		thisRef.openChannel(m.ChannelID)
		if m.TopicID != "" {
			thisRef.openTopic(m.TopicID)
		}
		thisRef.composer.RequestFocus()
	}
	list.OnActivate = open
	field.OnSubmit = func(text string) {
		note.SetText("Searching…")
		go func() {
			results, err := thisRef.client.Search(thisRef.ctx, chatapi.SearchQuery{Query: text, Limit: 100})
			thisRef.post(func() {
				if err != nil {
					note.SetText(reason(err))
					return
				}
				hits = results.Hits
				list.Count, list.Selected = len(hits), 0
				list.RequestLayout()
				list.Invalidate()
				switch {
				case len(hits) == 0:
					note.SetText("Nothing found.")
				case results.More:
					note.SetText(fmt.Sprintf("The newest %d found; more with other words.", len(hits)))
				default:
					note.SetText(fmt.Sprintf("%d found. Down to the results, Return opens one.", len(hits)))
				}
			})
		}()
	}
	thisRef.dialog("Search", widgets.NewColumn(field, note, widgets.NewWidthBox(720, widgets.NewHeightBox(320, list))).WithGap(8), field,
		widgets.NewButton("Close", thisRef.close))
	thisRef.searchList = list
}

func channelName(state clientapi.State, id string) string {
	if c := channelIn(state, id); c != nil {
		return c.Name
	}
	return ""
}

func (thisRef *GUI) join() {
	c := thisRef.current()
	if c == nil || c.Member {
		return
	}
	id := c.ID
	go func() {
		if err := thisRef.client.JoinChannel(thisRef.ctx, id); err != nil {
			thisRef.post(func() { thisRef.toast("Not joined: " + reason(err)) })
		}
	}()
}

func (thisRef *GUI) toggleResolved() {
	t := thisRef.topicByID(thisRef.topic)
	if t == nil {
		return
	}
	resolved := !t.Resolved
	id := t.ID
	go thisRef.client.UpdateTopic(thisRef.ctx, chatapi.TopicUpdate{ID: id, Resolved: &resolved})
}

// act runs an action on a message: a reaction, an edit, a delete.
func (thisRef *GUI) act(action, id string) {
	var target *chatapi.Message
	for i := range thisRef.messages {
		if thisRef.messages[i].ID == id {
			target = &thisRef.messages[i]
		}
	}
	if target == nil {
		thisRef.toast("Select a message first: click it, or Up and Down in the messages.")
		return
	}
	me := thisRef.state.Me
	react := func(emoji string) {
		remove := false
		for _, r := range target.Reactions {
			if r.Emoji == emoji && slices.Contains(r.Users, me.ID) {
				remove = true
			}
		}
		go func() {
			if _, err := thisRef.client.React(thisRef.ctx, chatapi.Reaction{MessageID: id, Emoji: emoji, Remove: remove}); err != nil {
				thisRef.post(func() { thisRef.toast("No reaction: " + reason(err)) })
			}
		}()
	}
	switch action {
	case "save":
		if len(target.Files) == 0 {
			thisRef.toast("The message has no files.")
			return
		}
		files := target.Files
		go func() {
			for _, f := range files {
				path, err := attach.Save(thisRef.ctx, thisRef.client, f, attach.Downloads())
				thisRef.post(func() {
					if err != nil {
						thisRef.toast("Not saved: " + reason(err))
						return
					}
					thisRef.toast("Saved " + path)
				})
			}
		}()
	case "approve":
		if !target.AwaitingApproval {
			thisRef.toast("The message awaits no approval.")
			return
		}
		label := widgets.NewLabel("“" + excerptOf(target.Text) + "” goes to the platform, public.")
		label.Wrap = true
		approve := func() {
			thisRef.close()
			go func() {
				if _, err := thisRef.client.Approve(thisRef.ctx, id); err != nil {
					thisRef.post(func() { thisRef.toast("Not approved: " + reason(err)) })
				}
			}()
		}
		thisRef.dialog("Approve the agent's message?", label, nil, widgets.NewButton("Cancel", thisRef.close), widgets.NewButton("Approve", approve))
	case "thumbsup":
		react("👍")
	case "react":
		thisRef.ask("React", "An emoji: 👍 🎉 ✅ 👀 ❤️, or :name:.", "React", react)
	case "edit":
		if target.AuthorID != me.ID {
			thisRef.toast("Only your own messages can be edited.")
			return
		}
		thisRef.askWith("Edit message", "The message's new text.", "Save", target.Text, func(text string) {
			go func() {
				if _, err := thisRef.client.Edit(thisRef.ctx, chatapi.MessageEdit{ID: id, Text: text}); err != nil {
					thisRef.post(func() { thisRef.toast("Not edited: " + reason(err)) })
				}
			}()
		})
	case "delete":
		if target.AuthorID != me.ID && !me.Role.Admin() {
			thisRef.toast("Only your own messages can be deleted.")
			return
		}
		label := widgets.NewLabel("“" + excerptOf(target.Text) + "” goes for everyone, its reactions too.")
		label.Wrap = true
		remove := func() {
			thisRef.close()
			go func() {
				if err := thisRef.client.Delete(thisRef.ctx, id); err != nil {
					thisRef.post(func() { thisRef.toast("Not deleted: " + reason(err)) })
				}
			}()
		}
		thisRef.dialog("Delete the message?", label, nil, widgets.NewButton("Cancel", thisRef.close), widgets.NewButton("Delete", remove))
	}
}

// toggleReceipts switches the user's read receipts: off, they send none
// and are shown none.
func (thisRef *GUI) toggleReceipts() {
	send := thisRef.state.Me.NoReceipts
	go func() {
		err := thisRef.client.SendReceipts(thisRef.ctx, send)
		thisRef.post(func() {
			switch {
			case err != nil:
				thisRef.toast("Not switched: " + reason(err))
			case send:
				thisRef.toast("Read receipts on: people see what you read, you see what they read.")
			default:
				thisRef.toast("Read receipts off: you send none, and see none.")
			}
		})
	}()
}

// attachFile asks for a file with desktop-ui's file dialog, uploads it,
// and keeps it for the next message.
func (thisRef *GUI) attachFile() {
	c := thisRef.current()
	if c == nil || !c.Member {
		return
	}
	widgets.ShowFileDialog(thisRef.root, widgets.FileDialogOptions{Title: "Attach a file", OnPick: thisRef.attachPath})
}

// attachPath uploads the file at path for the next message.
func (thisRef *GUI) attachPath(path string) {
	c := thisRef.current()
	if c == nil {
		return
	}
	id := c.ID
	go func() {
		f, err := attach.Upload(thisRef.ctx, thisRef.client, id, path)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Not attached: " + reason(err))
				return
			}
			thisRef.pending = append(thisRef.pending, f)
			thisRef.drawStatus()
			thisRef.composer.RequestFocus()
		})
	}()
}

// editLast edits the user's last message on the screen.
func (thisRef *GUI) editLast() bool {
	for i := len(thisRef.messages) - 1; i >= 0; i-- {
		m := thisRef.messages[i]
		if t := thisRef.topicByID(m.TopicID); thisRef.whole() && t != nil && t.RootID != "" {
			continue
		}
		if m.AuthorID == thisRef.state.Me.ID && !m.Deleted {
			thisRef.act("edit", m.ID)
			return true
		}
	}
	return false
}

func excerptOf(text string) string {
	if runes := []rune(text); len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return text
}

// isPublic reports whether the composer of a bridged channel sends to the
// platform: the channel's default until switched, never by itself.
func (thisRef *GUI) isPublic(c *clientapi.Channel) bool {
	if public, switched := thisRef.public[c.ID]; switched {
		return public
	}
	return c.BridgePublic
}

func (thisRef *GUI) togglePublic() {
	c := thisRef.current()
	if c == nil || c.Bridge == "" {
		thisRef.toast("Only a bridged channel sends to another platform.")
		return
	}
	thisRef.public[c.ID] = !thisRef.isPublic(c)
	thisRef.drawHeader()
}

// directName is a direct conversation's name: its other people's names.
func (thisRef *GUI) directName(c *clientapi.Channel) string {
	var names []string
	for _, id := range c.Members {
		if id != thisRef.state.Me.ID {
			names = append(names, nameOf(thisRef.handles[id]))
		}
	}
	if len(names) == 0 {
		return nameOf(thisRef.state.Me) + " (you)"
	}
	return strings.Join(names, ", ")
}

// newDirect asks for people's handles, and opens the direct conversation
// with them.
func (thisRef *GUI) newDirect() {
	field := widgets.NewTextField("", "@handle, @handle", nil)
	field.SetAccessibleName("People")
	start := func() {
		var ids, unknown []string
		for _, handle := range strings.FieldsFunc(field.Text, func(r rune) bool { return r == ',' || r == ' ' }) {
			handle = strings.TrimPrefix(handle, "@")
			found := ""
			for id, user := range thisRef.handles {
				if strings.EqualFold(user.Handle, handle) {
					found = id
				}
			}
			if found == "" {
				unknown = append(unknown, "@"+handle)
			} else {
				ids = append(ids, found)
			}
		}
		if len(unknown) > 0 {
			thisRef.toast("No one is " + strings.Join(unknown, ", "))
			return
		}
		if len(ids) == 0 {
			return
		}
		thisRef.close()
		go func() {
			channel, err := thisRef.client.OpenDirect(thisRef.ctx, ids)
			thisRef.post(func() {
				if err != nil {
					thisRef.toast("Not opened: " + reason(err))
					return
				}
				thisRef.reloadThen(func() { thisRef.openChannel(channel.ID); thisRef.composer.RequestFocus() })
			})
		}()
	}
	field.OnSubmit = func(string) { start() }
	thisRef.dialog("New direct message", widgets.NewColumn(widgets.NewLabel("Who to write to: their handles."), field).WithGap(10), field,
		widgets.NewButton("Cancel", thisRef.close), widgets.NewButton("Open", start))
}

// reloadThen reads the state again, then runs then on the UI thread: a
// conversation just made is in the state when then opens it.
func (thisRef *GUI) reloadThen(then func()) {
	go func() {
		thisRef.reload()
		thisRef.post(then)
	}()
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
		if len(state.Channels) == 0 {
			return ""
		}
		best = 0
	}
	return state.Channels[best].ID
}

func sidebarLess(a, b clientapi.Channel) bool {
	if (a.GroupID == "") != (b.GroupID == "") {
		return a.GroupID == ""
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}
