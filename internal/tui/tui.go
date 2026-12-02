// Package tui is the terminal UI: the client daemon's state (clientapi)
// on goframework.io's terminal-ui. A sidebar of the groups and channels,
// the messages of the channel or topic open, its topics and threads, a
// composer, and the connection's state. It talks to the client daemon
// only.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/live"
	ui "goframework.io/terminal-ui"
	text "goframework.io/terminal-ui-text"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// historyLimit is how many messages a conversation shows at first; more
// are read as it is scrolled up.
const historyLimit = 200

// TUI is the terminal UI over a client.
type TUI struct {
	app    *ui.App
	client clientapi.Client

	// What the UI shows, owned by the UI goroutine.
	state    clientapi.State
	known    bool
	handles  map[string]string
	channel  string // the channel open
	topic    string // its topic open; "" the whole channel
	threadOf string // a thread being started from this message, before its topic exists
	newTopic string // a topic being started, before it exists
	topics   []chatapi.Topic
	messages []chatapi.Message
	receipts []chatapi.Receipt // how far the channel's other members read
	more     bool              // older messages than those shown
	marked   map[string]int64
	public   map[string]bool            // bridged channels' composer: public replies (else internal notes), switched with Ctrl+P
	pending  []chatapi.File             // files uploaded for the next message
	seen     map[string]chatapi.Message // messages read so far: a thread's root, shown above its replies
	grant    chatapi.ReauthGrant        // Admin's re-authentication, kept while it holds

	// A first Escape on messages the server refused (escapeDiscard): the
	// second, the very next input, discards them.
	inputs         int // inputs given so far (App.OnInput)
	discardArmed   bool
	discardChannel string
	discardAt      int // inputs when it was armed
	discardTimer   *ui.Timer

	entries      []entry
	topicEntries []topicEntry

	presence   map[string]chatapi.PresenceState // who is there (clientapi.LiveUI)
	typing     []chatapi.Typing                 // who is typing
	lastTyping time.Time                        // when the user's typing was last said

	root       *ui.Flex // the chat, or the sign-in screen
	chat       *ui.Flex // the rail, its panes, the middle, the status bar (and the key hints in an older terminal)
	signIn     *signInScreen
	signingIn  bool // the sign-in screen shows
	typingLine *widgets.Label
	header     *widgets.Label
	pane       *messagePane
	topicList  *widgets.List
	composer   *text.TextArea
	status     *widgets.StatusBar

	dirty   chan struct{}
	loading sync.Mutex // one older page at a time

	stateFile string   // what the terminal UI remembers of itself: the rail's pane, its recent searches
	themeFile string   // its look, a setting (SetThemeFile); "": kept in stateFile
	searches  []string // the recent searches, the newest first (12 kept, as the GUI's)

	keys  keyMap // the GUI's keys as this terminal sends them
	theme string // Settings › Appearance: "dark", or light
	railState
}

// Version is the terminal UI's version, for Settings' About; main sets it.
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

// tuiState is what the terminal UI remembers between runs. Theme is
// there only without a theme file (SetThemeFile), as versions before
// 2026-11-26 kept it.
type tuiState struct {
	Theme    string   `json:"theme,omitempty"` // "dark", or light
	Pane     string   `json:"pane,omitempty"`
	Searches []string `json:"searches,omitempty"`
}

// tuiTheme is the terminal UI's theme file: its look, a setting, in the
// settings folder (comms-chat-team-tui-theme.json).
type tuiTheme struct {
	Theme string `json:"theme,omitempty"` // "dark", or light
}

// SetThemeFile names the file the UI keeps its look in, apart from what
// it remembers (the owner, 2026-11-26: a setting in the settings folder,
// state in the data folder), and reads it; after SetStateFile, whose
// theme (an earlier version's) it overrides.
func (thisRef *TUI) SetThemeFile(path string) {
	thisRef.themeFile = path
	var kept tuiTheme
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &kept) == nil {
		thisRef.theme = kept.Theme
	}
}

// SetStateFile names the file the UI keeps the rail's pane and its recent
// searches in (beside the GUI's in the data folder,
// comms-chat-team-tui-state.json), and reads it.
func (thisRef *TUI) SetStateFile(path string) {
	thisRef.stateFile = path
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var kept tuiState
	if json.Unmarshal(data, &kept) == nil {
		thisRef.theme = kept.Theme
		thisRef.searches = kept.Searches
		thisRef.recentList.SetCount(len(thisRef.searches))
		if i := slices.Index(paneNames, kept.Pane); i >= 0 {
			thisRef.showPane(i)
		}
	}
}

// StartTheme is the theme the terminal UI starts with: the one its theme
// file keeps, else (an earlier version's) its state file's, Dark, else
// Light (the owner's light default, 2026-11-18).
func StartTheme(themeFile, stateFile string) *ui.Theme {
	var theme tuiTheme
	if data, err := os.ReadFile(themeFile); err == nil && json.Unmarshal(data, &theme) == nil && theme.Theme != "" {
		return themeOf(theme.Theme)
	}
	var kept tuiState
	if data, err := os.ReadFile(stateFile); err == nil {
		json.Unmarshal(data, &kept)
	}
	return themeOf(kept.Theme)
}

// themeOf is owntheme's theme of a name: Dark for "dark", else Light.
func themeOf(name string) *ui.Theme { return owntheme.Theme(name) }

// setTheme keeps Light or Dark (Settings › Appearance, owntheme's page,
// which applied it).
func (thisRef *TUI) setTheme(name string) {
	thisRef.theme = name
	thisRef.saveState()
}

// saveState writes what the UI remembers.
func (thisRef *TUI) saveState() {
	if thisRef.stateFile == "" {
		return
	}
	state := tuiState{Theme: thisRef.theme, Pane: paneNames[thisRef.shownPane], Searches: thisRef.searches}
	if thisRef.themeFile != "" {
		state.Theme = ""
		if data, err := json.MarshalIndent(tuiTheme{Theme: thisRef.theme}, "", "  "); err == nil {
			os.MkdirAll(filepath.Dir(thisRef.themeFile), 0o700)
			os.WriteFile(thisRef.themeFile, data, 0o600)
		}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(thisRef.stateFile), 0o700)
	os.WriteFile(thisRef.stateFile, data, 0o600)
}

// noteSearch keeps a query first among the recent searches.
func (thisRef *TUI) noteSearch(query string) {
	kept := []string{query}
	for _, q := range thisRef.searches {
		if q != query && len(kept) < 12 {
			kept = append(kept, q)
		}
	}
	thisRef.searches = kept
	thisRef.saveState()
}

// entry is a row of the sidebar: a group's title, or a channel.
type entry struct {
	title   string
	channel *clientapi.Channel
	indent  bool
	hint    string // a quiet line in place of an empty pane's rows
}

// topicEntry is a row of the topics' list: the whole channel, or a topic.
type topicEntry struct {
	title string
	topic *chatapi.Topic
}

// New builds the UI over client, in app.
func New(app *ui.App, client clientapi.Client) *TUI {
	thisRef := &TUI{app: app, client: client, handles: map[string]string{}, marked: map[string]int64{}, public: map[string]bool{}, seen: map[string]chatapi.Message{},
		presence: map[string]chatapi.PresenceState{}, dirty: make(chan struct{}, 1)}
	thisRef.header = widgets.NewLabel("")
	thisRef.header.SetTruncate(widgets.TruncateEnd)
	thisRef.pane = newMessagePane()
	thisRef.pane.OnTop(func() { thisRef.loadOlder() })
	thisRef.pane.OnActivate(func(id string) { thisRef.openThread(id) })
	// the message selected shows the GUI's hover bar under it
	thisRef.pane.selected = func(string) { thisRef.showMessages() }
	thisRef.pane.OnSelect(thisRef.pane.selected)
	thisRef.pane.OnLink(thisRef.followLink)

	thisRef.topicList = widgets.NewList(0, thisRef.paintTopic)
	thisRef.topicList.SetBorder(true, "Topics")
	thisRef.topicList.SetWidth(ui.Cells(30))
	thisRef.topicList.OnSelect(func(index int) { thisRef.openTopicEntry(index) })

	thisRef.composer = text.NewTextArea("Message")
	thisRef.composer.SetRows(1, 6)
	thisRef.composer.SetBorder(true, "")
	thisRef.composer.OnSubmit(func(text string) { thisRef.send(text) })
	thisRef.composer.OnChange(thisRef.typed)
	// Up in an empty composer edits the user's last message, as in other
	// chats (the text area gives Up on at its start).
	thisRef.composer.AddCommand(ui.Command{Name: "composer.editLast", Title: "Edit last", Keys: []string{"up"}, Handle: func() bool {
		if thisRef.composer.Text() != "" {
			return false
		}
		// The last on the screen: in the whole channel a thread's replies
		// are under their root, not shown.
		whole := thisRef.topic == "" && thisRef.threadOf == "" && thisRef.newTopic == ""
		for i := len(thisRef.messages) - 1; i >= 0; i-- {
			m := thisRef.messages[i]
			if t := thisRef.topicByID(m.TopicID); whole && t != nil && t.RootID != "" {
				continue
			}
			if m.AuthorID == thisRef.state.Me.ID && !m.Deleted {
				thisRef.editMessage(m.ID)
				return true
			}
		}
		return false
	}})

	thisRef.status = widgets.NewStatusBar()

	thisRef.typingLine = widgets.NewLabel("")
	thisRef.typingLine.SetTone(widgets.ToneMuted)
	thisRef.typingLine.SetHidden(true)
	center := ui.Column(thisRef.header, thisRef.pane, thisRef.typingLine, thisRef.composer)
	rail, side, middle := thisRef.buildRail(center)
	body := &panes{Flex: ui.Row(rail, side, middle, thisRef.topicList), sidebar: side, topics: thisRef.topicList}
	body.SetHeight(ui.Fill(1))
	thisRef.chat = ui.Column(body, thisRef.status)
	thisRef.chat.SetHeight(ui.Fill(1))
	thisRef.signIn = newSignInScreen(thisRef)
	thisRef.signIn.root.SetHeight(ui.Fill(1))
	thisRef.root = ui.Column(thisRef.chat)

	thisRef.status.SetLeft("connecting to the client daemon…")
	return thisRef
}

// bindKeys binds the GUI's keys as this terminal sends them, once the
// terminal has told whether it speaks the kitty keyboard protocol (Start).
func (thisRef *TUI) bindKeys() {
	TerminalKeys(thisRef.app)
	thisRef.keys = keyMap{kitty: thisRef.app.Terminal().Capabilities.KittyKeyboard}
	k := thisRef.keys.of
	if !thisRef.keys.kitty {
		// An older terminal: the keys it cannot send are on Alt+ that key;
		// the line says which (the owner, 2026-11-18: in help only where
		// the terminal needs it).
		hints := widgets.NewKeyHints()
		hints.SetCommands("textarea.submit", "chat.browse", "chat.about", "chat.settings", "message.thumbsup", "message.react", "message.edit",
			"message.delete", "message.save", "message.approve")
		thisRef.chat.Add(hints)
	}
	// The GUI's composer: Shift+Enter sends, Enter starts a line (Alt+Enter
	// sends in an older terminal, which cannot tell Shift+Enter).
	thisRef.app.Bind("textarea.submit", k("shift+enter")...)
	thisRef.app.Retitle("textarea.submit", "Send")
	thisRef.app.Bind("edit.newline", "enter")
	// The GUI's keys win over the text areas' own of the same keys: Ctrl+K
	// (Switch; Ctrl+Shift+K still deletes the line), Ctrl+U (attach),
	// Ctrl+Shift+A (approve) and Alt+A (the next unread).
	thisRef.app.Bind("edit.deleteToLineEnd")
	thisRef.app.Bind("edit.deleteToLineStart")
	thisRef.app.Bind("select.all")
	// The GUI's keys, exactly (the owner, 2026-11-18); in an older terminal
	// those it cannot send also on Alt+ that key (keyMap).
	commands := []ui.Command{
		{Name: "chat.switch", Title: "Switch", Keys: k("ctrl+k"), Run: thisRef.showSwitcher},
		{Name: "chat.next", Title: "Next", Keys: k("alt+down"), Run: func() { thisRef.step(1, false) }},
		{Name: "chat.previous", Title: "Previous", Keys: k("alt+up"), Run: func() { thisRef.step(-1, false) }},
		{Name: "chat.nextUnread", Title: "Unread", Keys: k("alt+a"), Run: func() { thisRef.step(1, true) }},
		{Name: "chat.search", Title: "Search", Keys: k("ctrl+f"), Run: thisRef.focusSearch},
		{Name: "chat.newChannel", Title: "New channel", Keys: k("ctrl+n"), Run: thisRef.showNewChannel},
		{Name: "chat.newDirect", Title: "Direct message", Keys: k("ctrl+o"), Run: thisRef.showNewDirect},
		{Name: "chat.newTopic", Title: "New topic", Keys: k("ctrl+t"), Run: thisRef.showNewTopic},
		{Name: "chat.join", Title: "Join", Keys: k("ctrl+j"), Run: thisRef.join},
		{Name: "chat.browse", Title: "Browse", Keys: k("ctrl+shift+j"), Run: thisRef.openBrowse},
		{Name: "chat.public", Title: "Public/internal", Keys: k("ctrl+p"), Run: thisRef.togglePublic},
		{Name: "chat.attach", Title: "Attach", Keys: k("ctrl+u"), Run: thisRef.attachFile},
		{Name: "chat.about", Title: "About", Keys: k("ctrl+i"), Run: thisRef.showChannel},
		{Name: "chat.settings", Title: "Settings", Keys: k("ctrl+,"), Run: thisRef.showAccount},
		{Name: "chat.back", Title: "Back", Keys: k("escape"), Handle: thisRef.back},
		{Name: "outbox.retry", Title: "Retry", Keys: k("alt+r"), Run: func() { thisRef.outbox(true) }},
	}
	// The message selected (Up and Down in the messages, or a click): the
	// GUI's Ctrl+R and Ctrl+Shift+Y/R/E/D/A/S.
	for _, action := range []struct{ name, title, key string }{
		{"reply", "Reply", "ctrl+r"}, {"thumbsup", "👍", "ctrl+shift+y"}, {"react", "React", "ctrl+shift+r"}, {"edit", "Edit", "ctrl+shift+e"},
		{"delete", "Delete", "ctrl+shift+d"}, {"approve", "Approve", "ctrl+shift+a"}, {"save", "Save files", "ctrl+shift+s"},
	} {
		commands = append(commands, ui.Command{Name: "message." + action.name, Title: action.title, Keys: k(action.key), Run: func() { thisRef.actOnSelected(action.name) }})
	}
	for _, command := range commands {
		thisRef.app.AddCommand(command)
	}
	// Escape twice discards (escapeDiscard): any other input between takes
	// the first back.
	thisRef.app.OnInput(func() {
		thisRef.inputs++
		if thisRef.discardArmed {
			thisRef.app.Do(func() {
				if thisRef.discardArmed && thisRef.inputs != thisRef.discardAt {
					thisRef.disarmDiscard()
				}
			})
		}
	})
}

// panes is the row of the sidebar, the conversation and the topics: the
// side panes take a share of the width, within their old widths (28 and
// 30 cells, from 140 and 180 columns), so the conversation keeps most of a
// terminal of 80 to 100 columns (the owner's pre-try gate, 2026-11-15:
// at 100 it had about 22).
type panes struct {
	*ui.Flex
	sidebar *ui.Flex
	topics  *widgets.List
	width   int // the width the side panes were sized for
}

// Arrange sizes the side panes for the width, then lays the row out.
func (thisRef *panes) Arrange(content ui.Rect) {
	if width := content.Width; width != thisRef.width {
		thisRef.width = width
		side, topics := sidePanes(width)
		thisRef.sidebar.SetWidth(ui.Cells(side))
		thisRef.topics.SetWidth(ui.Cells(topics))
	}
	thisRef.Flex.Arrange(content)
}

// sidePanes is the sidebar's and the topics' widths in a row of width
// cells: a fifth and a sixth of it, at least 16 and 14, at most 28 and 30.
func sidePanes(width int) (sidebar, topics int) {
	return min(max(width/5, 16), 28), min(max(width/6, 14), 30)
}

// Root is the UI's widget, to run in the app.
func (thisRef *TUI) Root() ui.Widget { return thisRef.root }

// Start shows the state and refreshes it after updates, until the app
// ends; it focuses the composer. The updates come through Take (a
// clientapi.Following set on the UI).
func (thisRef *TUI) Start() {
	thisRef.bindKeys()
	thisRef.composer.Focus()
	thisRef.app.Go(thisRef.refreshLoop)
	thisRef.Refresh()
}

var _ clientapi.UI = (*TUI)(nil)

// Take is told each update: the UI refreshes after a burst of them, and
// tells a notification as it comes (not one kept while it was away).
func (thisRef *TUI) Take(_ context.Context, update clientapi.Update) {
	if update.Kind == clientapi.Notify && update.Notify != nil && time.Since(update.At) < time.Minute {
		note := *update.Notify
		thisRef.app.Do(func() {
			// Not for what is on the screen.
			if note.Message.ChannelID == thisRef.channel && (thisRef.topic == "" || thisRef.topic == note.Message.TopicID) {
				return
			}
			widgets.Notify(thisRef.app, note.Title+": "+note.Body, widgets.Info)
		})
	}
	thisRef.Refresh()
}

// Refresh reads the state again, soon.
func (thisRef *TUI) Refresh() {
	select {
	case thisRef.dirty <- struct{}{}:
	default:
	}
}

// Lost is told the connection to the client daemon ended.
func (thisRef *TUI) Lost() {
	thisRef.app.Do(func() { thisRef.status.SetLeft("the client daemon is not reachable; connecting again…") })
}

// refreshLoop reloads what the UI shows after updates, a burst of them
// once.
func (thisRef *TUI) refreshLoop(ctx context.Context) {
	for {
		select {
		case <-thisRef.dirty:
		case <-ctx.Done():
			return
		}
		sleep(ctx, 30*time.Millisecond)
		select {
		case <-thisRef.dirty:
		default:
		}
		thisRef.reload(ctx)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// view is what the UI shows of the conversation open: read in the
// background, applied on the UI goroutine.
type view struct {
	channel, topic string
	topics         []chatapi.Topic
	messages       []chatapi.Message
	more           bool
	receipts       []chatapi.Receipt
}

// reload reads the state and the conversation open, and shows them.
func (thisRef *TUI) reload(ctx context.Context) {
	state, err := thisRef.client.State(ctx)
	if err != nil {
		return
	}
	var channel, topic string
	done := make(chan struct{})
	thisRef.app.Do(func() {
		channel, topic = thisRef.channel, thisRef.topic
		close(done)
	})
	select {
	case <-done:
	case <-ctx.Done():
		return
	}
	if channel == "" && len(state.Channels) > 0 {
		channel = firstChannel(state)
	}
	v := thisRef.read(ctx, state, channel, topic)
	thisRef.app.Do(func() { thisRef.apply(state, v) })
}

// read reads a conversation: its channel's topics and its messages.
func (thisRef *TUI) read(ctx context.Context, state clientapi.State, channel, topic string) view {
	v := view{channel: channel, topic: topic}
	if channel == "" {
		return v
	}
	if !isMember(state, channel) && isPrivate(state, channel) {
		return v
	}
	v.topics, _ = thisRef.client.Topics(ctx, chatapi.TopicQuery{ChannelID: channel})
	page, err := thisRef.client.History(ctx, chatapi.HistoryQuery{ChannelID: channel, TopicID: topic, Limit: historyLimit})
	if err == nil {
		v.messages, v.more = page.Messages, page.More
	}
	v.receipts, _ = thisRef.client.Receipts(ctx, channel)
	return v
}

// showSignIn shows the sign-in screen in place of the chat, or the chat
// back, as the daemon's connection wants.
func (thisRef *TUI) showSignIn(connection clientapi.Connection) {
	wanted := connection.SignInWanted()
	if wanted {
		thisRef.signIn.show(connection)
	}
	if wanted == thisRef.signingIn {
		return
	}
	thisRef.signingIn = wanted
	if wanted {
		thisRef.root.Remove(thisRef.chat)
		thisRef.root.Add(thisRef.signIn.root)
		thisRef.signIn.focus()
		return
	}
	thisRef.root.Remove(thisRef.signIn.root)
	thisRef.root.Add(thisRef.chat)
	thisRef.composer.Focus()
}

// apply shows a state and a conversation read for it.
func (thisRef *TUI) apply(state clientapi.State, v view) {
	thisRef.showSignIn(state.Connection)
	if !state.Known && thisRef.known {
		// Signed out, or another user signed in: nothing of the one before
		// stays on the screen.
		thisRef.channel, thisRef.topic, thisRef.threadOf, thisRef.newTopic = "", "", "", ""
		thisRef.messages, thisRef.topics, thisRef.receipts = nil, nil, nil
		clear(thisRef.seen)
		clear(thisRef.marked)
	}
	thisRef.state, thisRef.known = state, state.Known
	clear(thisRef.handles)
	for _, user := range state.Users {
		thisRef.handles[user.ID] = user.Handle
	}
	if thisRef.channel == "" && v.channel != "" {
		thisRef.channel = v.channel
		thisRef.loadDraft()
	}
	if v.channel == thisRef.channel && v.topic == thisRef.topic {
		// The older messages scrolled up to stay.
		page := clientapi.KeepOlder(thisRef.messages, thisRef.more, chatapi.HistoryPage{Messages: v.messages, More: v.more})
		thisRef.topics, thisRef.messages, thisRef.more, thisRef.receipts = v.topics, page.Messages, page.More, v.receipts
	}
	for _, message := range v.messages {
		thisRef.seen[message.ID] = message
	}
	// A thread or a topic being started: open it once it exists.
	for _, topic := range thisRef.topics {
		if thisRef.threadOf != "" && topic.RootID == thisRef.threadOf || thisRef.newTopic != "" && topic.RootID == "" && strings.EqualFold(topic.Title, thisRef.newTopic) {
			// The topic now exists: show it, its messages once read (those
			// held are the channel's).
			thisRef.topic, thisRef.threadOf, thisRef.newTopic = topic.ID, "", ""
			thisRef.messages = nil
			thisRef.requestReload()
		}
	}
	thisRef.showSidebar()
	thisRef.showTopics()
	thisRef.showMessages()
	thisRef.showTyping()
	thisRef.showStatus()
	thisRef.markRead()
}

func (thisRef *TUI) requestReload() {
	select {
	case thisRef.dirty <- struct{}{}:
	default:
	}
}

// --- the sidebar

// showSidebar lays the panes' rows out, as the GUI's: the channels at the
// top level, each group's, then the direct conversations; a channel not
// joined only while it is open (Browse finds the others).
func (thisRef *TUI) showSidebar() {
	thisRef.entries = thisRef.entries[:0]
	groups := map[string][]*clientapi.Channel{}
	var direct []*clientapi.Channel
	for i := range thisRef.state.Channels {
		channel := &thisRef.state.Channels[i]
		if !channel.Member && channel.ID != thisRef.channel {
			continue
		}
		if channel.Direct {
			direct = append(direct, channel)
			continue
		}
		groups[channel.GroupID] = append(groups[channel.GroupID], channel)
	}
	byName := func(a, b *clientapi.Channel) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	top := groups[""]
	slices.SortFunc(top, byName)
	for _, channel := range top {
		thisRef.entries = append(thisRef.entries, entry{channel: channel})
	}
	sortedGroups := slices.Clone(thisRef.state.Groups)
	slices.SortFunc(sortedGroups, func(a, b chatapi.Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	for _, group := range sortedGroups {
		thisRef.entries = append(thisRef.entries, entry{title: group.Name})
		in := groups[group.ID]
		slices.SortFunc(in, byName)
		for _, channel := range in {
			thisRef.entries = append(thisRef.entries, entry{channel: channel, indent: true})
		}
	}
	thisRef.dmStart = len(thisRef.entries)
	slices.SortFunc(direct, func(a, b *clientapi.Channel) int {
		return strings.Compare(thisRef.directName(a), thisRef.directName(b))
	})
	for _, channel := range direct {
		thisRef.entries = append(thisRef.entries, entry{channel: channel})
	}
	if len(direct) == 0 {
		thisRef.entries = append(thisRef.entries, entry{hint: "Start a conversation with +"})
	}
	thisRef.channels.SetCount(thisRef.dmStart)
	thisRef.directs.SetCount(len(thisRef.entries) - thisRef.dmStart)
	for index, e := range thisRef.entries {
		if e.channel == nil || e.channel.ID != thisRef.channel {
			continue
		}
		if index < thisRef.dmStart && thisRef.channels.Selected() != index {
			thisRef.channels.SetSelected(index)
		}
		if index >= thisRef.dmStart && thisRef.directs.Selected() != index-thisRef.dmStart {
			thisRef.directs.SetSelected(index - thisRef.dmStart)
		}
	}
	thisRef.drawRail()
	if thisRef.view == viewBrowse {
		thisRef.drawBrowse()
	}
}

func (thisRef *TUI) paintEntry(painter *ui.Painter, index int, style ui.Style) {
	if index >= len(thisRef.entries) {
		return
	}
	e := thisRef.entries[index]
	theme := painter.Theme()
	if e.hint != "" {
		painter.Text(1, 0, e.hint, mergeBackground(theme.Muted, style))
		return
	}
	if e.channel == nil {
		painter.Text(1, 0, strings.ToUpper(e.title), bold(mergeBackground(theme.Muted, style)))
		return
	}
	x := 1
	if e.indent {
		x = 3
	}
	mark := "#"
	if e.channel.Private {
		mark = "🔒"
	}
	label := mark + e.channel.Name
	if e.channel.Bridge != "" {
		label += " ⇄"
	}
	if e.channel.Direct {
		label = "@" + thisRef.directName(e.channel)
		if others := thisRef.others(e.channel); len(others) == 1 {
			label = thisRef.presenceMark(others[0]) + " " + label
		}
	}
	muted := thisRef.state.Prefs.Level(e.channel.ID) == chatapi.NotifyNone
	if muted {
		label += " (muted)"
	}
	nameStyle := style
	switch {
	case !e.channel.Member:
		nameStyle = mergeBackground(theme.Muted, style)
	case e.channel.Unread > 0 && !muted:
		nameStyle = bold(style)
	}
	if e.channel.Archived || muted {
		nameStyle = mergeBackground(theme.Muted, style)
	}
	painter.Text(x, 0, label, nameStyle)
	switch {
	case e.channel.Mentions > 0:
		count := fmt.Sprintf("@%d", e.channel.Mentions)
		painter.Text(painter.Size().Width-painter.Width(count)-1, 0, count, bold(mergeBackground(theme.Error, style)))
	case e.channel.Unread > 0 && !muted:
		count := fmt.Sprint(e.channel.Unread)
		painter.Text(painter.Size().Width-painter.Width(count)-1, 0, count, bold(mergeBackground(theme.Accent, style)))
	}
}

// mergeBackground is style's colours on the row's background.
func mergeBackground(style, row ui.Style) ui.Style {
	style.Background = row.Background
	return style
}

func (thisRef *TUI) openEntry(index int) {
	if index < 0 || index >= len(thisRef.entries) || thisRef.entries[index].channel == nil {
		return
	}
	thisRef.openChannel(thisRef.entries[index].channel.ID)
}

// openChannel opens a channel, the whole of it.
func (thisRef *TUI) openChannel(id string) {
	if thisRef.middle != nil {
		thisRef.showView(viewChat)
	}
	if id == thisRef.channel && thisRef.topic == "" && thisRef.threadOf == "" && thisRef.newTopic == "" {
		return
	}
	thisRef.saveDraft()
	thisRef.channel, thisRef.topic, thisRef.threadOf, thisRef.newTopic = id, "", "", ""
	thisRef.topics, thisRef.messages = nil, nil
	thisRef.pane.reset()
	thisRef.loadDraft()
	thisRef.showTopics()
	thisRef.showMessages()
	thisRef.requestReload()
}

// step opens the next channel (1) or the one before (-1), or the next
// with messages unread.
func (thisRef *TUI) step(direction int, unreadOnly bool) {
	var channels []*clientapi.Channel
	at := -1
	for _, e := range thisRef.entries {
		if e.channel == nil {
			continue
		}
		if e.channel.ID == thisRef.channel {
			at = len(channels)
		}
		channels = append(channels, e.channel)
	}
	for i := 1; i <= len(channels); i++ {
		next := channels[((at+direction*i)%len(channels)+len(channels))%len(channels)]
		if !unreadOnly || next.Unread > 0 {
			thisRef.openChannel(next.ID)
			return
		}
	}
}

// --- the topics

func (thisRef *TUI) showTopics() {
	thisRef.topicEntries = thisRef.topicEntries[:0]
	channel := thisRef.current()
	if channel == nil {
		thisRef.topicList.SetCount(0)
		return
	}
	all := "All of #" + channel.Name
	if channel.Direct {
		all = "All messages"
	}
	thisRef.topicEntries = append(thisRef.topicEntries, topicEntry{title: all})
	for i := range thisRef.topics {
		topic := &thisRef.topics[i]
		thisRef.topicEntries = append(thisRef.topicEntries, topicEntry{topic: topic})
	}
	thisRef.topicList.SetCount(len(thisRef.topicEntries))
	selected := 0
	for index, e := range thisRef.topicEntries {
		if e.topic != nil && e.topic.ID == thisRef.topic {
			selected = index
		}
	}
	if thisRef.topicList.Selected() != selected {
		thisRef.topicList.SetSelected(selected)
	}
	title := "Topics"
	if channel.Topics == chatapi.TopicsOptional {
		title = "Threads"
	}
	thisRef.topicList.SetBorder(true, title)
}

func (thisRef *TUI) paintTopic(painter *ui.Painter, index int, style ui.Style) {
	if index >= len(thisRef.topicEntries) {
		return
	}
	e := thisRef.topicEntries[index]
	theme := painter.Theme()
	if e.topic == nil {
		painter.Text(1, 0, e.title, style)
		return
	}
	mark := "• "
	if e.topic.RootID != "" {
		mark = "↳ "
	}
	if e.topic.Resolved {
		mark = "✔ "
	}
	if thisRef.state.Unread(*e.topic) {
		style = bold(style)
		mark = "● "
	}
	painter.Text(1, 0, mark+e.topic.Title, style)
	count := fmt.Sprint(e.topic.Replies)
	painter.Text(painter.Size().Width-painter.Width(count)-1, 0, count, mergeBackground(theme.Muted, style))
}

func (thisRef *TUI) openTopicEntry(index int) {
	if index < 0 || index >= len(thisRef.topicEntries) {
		return
	}
	topic := ""
	if e := thisRef.topicEntries[index]; e.topic != nil {
		topic = e.topic.ID
	}
	thisRef.openTopic(topic)
}

// openTopic opens a topic of the channel open; "" the whole channel.
func (thisRef *TUI) openTopic(id string) {
	if id == thisRef.topic && thisRef.threadOf == "" && thisRef.newTopic == "" {
		return
	}
	thisRef.saveDraft()
	thisRef.topic, thisRef.threadOf, thisRef.newTopic = id, "", ""
	thisRef.messages = nil
	thisRef.pane.reset()
	thisRef.loadDraft()
	thisRef.showTopics()
	thisRef.showMessages()
	thisRef.requestReload()
}

// openThread opens the thread of a message: its topic when it has one,
// else a thread to start, its first reply making it.
func (thisRef *TUI) openThread(messageID string) {
	for _, message := range thisRef.messages {
		if message.ID != messageID {
			continue
		}
		if message.TopicID != "" {
			thisRef.openTopic(message.TopicID)
			thisRef.composer.Focus()
			return
		}
		for _, topic := range thisRef.topics {
			if topic.RootID == messageID {
				thisRef.openTopic(topic.ID)
				thisRef.composer.Focus()
				return
			}
		}
		thisRef.saveDraft()
		thisRef.topic, thisRef.threadOf, thisRef.newTopic = "", messageID, ""
		thisRef.pane.reset()
		thisRef.loadDraft()
		thisRef.showMessages()
		thisRef.composer.Focus()
		return
	}
}

// back steps back, as the GUI's Escape: search's results or Browse, then
// the topic or thread open, for the whole channel; false when the whole
// channel is open (Escape goes on).
func (thisRef *TUI) back() bool {
	if thisRef.view != viewChat {
		if thisRef.view == viewSearch {
			thisRef.searchField.SetText("")
		}
		thisRef.showView(viewChat)
		thisRef.composer.Focus()
		return true
	}
	if thisRef.topic == "" && thisRef.threadOf == "" && thisRef.newTopic == "" {
		return thisRef.escapeDiscard()
	}
	thisRef.disarmDiscard()
	thisRef.openTopic("")
	thisRef.composer.Focus()
	return true
}

// discardWindow is how long the first Escape waits for the second.
const discardWindow = 3 * time.Second

// escapeDiscard is Escape with nothing to step back from (the owner,
// 2026-11-18: the GUI's Discard moved from Alt+X to Escape twice): while
// the channel open has messages the server refused, the first Escape only
// says "Press Escape again to discard" on them; a second Escape as the
// very next input, within discardWindow and in the same channel, discards
// them. Nothing refused: Escape goes on as before.
func (thisRef *TUI) escapeDiscard() bool {
	if !thisRef.refusedHere() {
		thisRef.disarmDiscard()
		return false
	}
	if thisRef.discardArmed && thisRef.discardChannel == thisRef.channel && thisRef.inputs == thisRef.discardAt+1 {
		thisRef.disarmDiscard()
		thisRef.outbox(false)
		return true
	}
	if thisRef.discardTimer != nil {
		thisRef.discardTimer.Stop()
	}
	thisRef.discardArmed, thisRef.discardChannel, thisRef.discardAt = true, thisRef.channel, thisRef.inputs
	thisRef.discardTimer = thisRef.app.After(discardWindow, thisRef.disarmDiscard)
	thisRef.showMessages()
	return true
}

// disarmDiscard takes back a first Escape: the hint goes.
func (thisRef *TUI) disarmDiscard() {
	if !thisRef.discardArmed {
		return
	}
	thisRef.discardArmed = false
	if thisRef.discardTimer != nil {
		thisRef.discardTimer.Stop()
		thisRef.discardTimer = nil
	}
	thisRef.showMessages()
}

// refusedHere reports whether the channel open has messages the server
// refused (what Discard drops).
func (thisRef *TUI) refusedHere() bool {
	for _, out := range thisRef.state.Outbox {
		if out.State == clientapi.Failed && out.Message.ChannelID == thisRef.channel {
			return true
		}
	}
	return false
}

// --- the messages

func (thisRef *TUI) current() *clientapi.Channel {
	for i := range thisRef.state.Channels {
		if thisRef.state.Channels[i].ID == thisRef.channel {
			return &thisRef.state.Channels[i]
		}
	}
	return nil
}

func (thisRef *TUI) topicByID(id string) *chatapi.Topic {
	for i := range thisRef.topics {
		if thisRef.topics[i].ID == id {
			return &thisRef.topics[i]
		}
	}
	return nil
}

func (thisRef *TUI) showMessages() {
	channel := thisRef.current()
	if channel == nil {
		thisRef.header.SetText("")
		thisRef.pane.SetEmpty("No channel yet: Ctrl+N makes one.")
		if !thisRef.known {
			thisRef.pane.SetEmpty("Waiting for the server…")
		}
		thisRef.pane.setItems(nil)
		thisRef.composer.SetPlaceholder("")
		return
	}
	header := "#" + channel.Name
	placeholder := "Message #" + channel.Name
	if channel.Direct {
		header = "@" + thisRef.directName(channel)
		placeholder = "Message " + thisRef.directName(channel)
	}
	switch {
	case thisRef.topic != "":
		if topic := thisRef.topicByID(thisRef.topic); topic != nil {
			kind := "topic"
			if topic.RootID != "" {
				kind = "thread"
			}
			header += " › " + topic.Title
			placeholder = "Reply in the " + kind + " " + topic.Title
			if topic.Resolved {
				header += " ✔ resolved"
			}
		}
	case thisRef.threadOf != "":
		header += " › new thread"
		placeholder = "Reply in a new thread"
	case thisRef.newTopic != "":
		header += " › " + thisRef.newTopic + " (new)"
		placeholder = "First message of " + thisRef.newTopic
	case channel.Topics == chatapi.TopicsRequired:
		placeholder = "Message #" + channel.Name + " (asks for a topic; Ctrl+T starts one)"
	}
	if channel.Bridge != "" {
		platform := strings.TrimPrefix(channel.Bridge, "bridge-")
		if thisRef.isPublic(channel) {
			header += "  ⇄ " + platform + ": REPLIES ARE PUBLIC (Ctrl+P: internal notes)"
			placeholder = "PUBLIC on " + platform + ": " + placeholder
		} else {
			header += "  ⇄ " + platform + ": internal notes (Ctrl+P: public replies)"
			placeholder = "Internal note: " + placeholder
		}
	}
	if channel.Purpose != "" {
		header += "  —  " + channel.Purpose
	}
	thisRef.header.SetText(" " + header)
	thisRef.composer.SetPlaceholder(placeholder)

	switch {
	case !channel.Member && channel.Private:
		thisRef.pane.SetEmpty("This channel is private.")
	case !channel.Member:
		thisRef.pane.SetEmpty("You are not in #" + channel.Name + ": Ctrl+J joins it.")
	default:
		thisRef.pane.SetEmpty("No messages yet.")
	}
	thisRef.pane.setItems(thisRef.items(channel))
}

// items are the messages of the conversation open, as the pane shows
// them, and the outbox's messages for it.
func (thisRef *TUI) items(channel *clientapi.Channel) []item {
	var items []item
	threads := map[string]*chatapi.Topic{}
	for i := range thisRef.topics {
		if thisRef.topics[i].RootID != "" {
			threads[thisRef.topics[i].RootID] = &thisRef.topics[i]
		}
	}
	whole := thisRef.topic == "" && thisRef.threadOf == "" && thisRef.newTopic == ""
	if topic := thisRef.topicByID(thisRef.topic); topic != nil && topic.RootID != "" {
		if root, ok := thisRef.seen[topic.RootID]; ok {
			it := thisRef.messageItem(root)
			it.note = "─── the thread ───"
			items = append(items, it)
		}
	}
	if thisRef.more && whole {
		items = append(items, item{text: "…", tone: widgets.ToneMuted})
	}
	for _, message := range thisRef.messages {
		tag := ""
		if whole && message.TopicID != "" {
			topic := thisRef.topicByID(message.TopicID)
			if topic != nil && topic.RootID != "" {
				continue // a thread's reply: under its root, as a count
			}
			if topic != nil {
				tag = topic.Title
			}
		}
		if thisRef.threadOf != "" && message.ID != thisRef.threadOf {
			continue
		}
		if _, thread := threads[message.ID]; message.Deleted && !thread {
			continue // a deleted message leaves nothing behind (the owner, 2026-11-16, the GUI's rule)
		}
		it := thisRef.messageItem(message)
		if tag != "" {
			it.tag = strings.TrimSpace(tag + " " + it.tag)
		}
		var notes []string
		for _, file := range message.Files {
			notes = append(notes, attach.Label(file))
		}
		if reactions := reactionsText(message.Reactions); reactions != "" {
			notes = append(notes, reactions)
		}
		if thread, ok := threads[message.ID]; ok && whole {
			line := fmt.Sprintf("↳ %d %s", thread.Replies, plural(thread.Replies, "reply", "replies"))
			if !thread.LastActive.IsZero() {
				line += " · last " + live.Ago(thread.LastActive, time.Now())
			}
			if thisRef.state.Unread(*thread) {
				line += " · new"
			}
			it.thread, it.threadLink = line, linkPrefix+"thread:"+message.ID
		}
		it.note = strings.Join(notes, "   ")
		if message.ID == thisRef.pane.Selected() && !message.Deleted {
			it.bar = thisRef.barOf(channel, message)
		}
		items = append(items, it)
	}
	// Who saw the newest message.
	if n := len(items); n > 0 && len(thisRef.messages) > 0 && items[n-1].id == thisRef.messages[len(thisRef.messages)-1].ID {
		last := thisRef.messages[len(thisRef.messages)-1]
		var who []string
		for _, id := range seenBy(thisRef.receipts, last, thisRef.state.Me.ID) {
			who = append(who, "@"+thisRef.handles[id])
		}
		if len(who) > 0 {
			items[n-1].note = strings.TrimSpace(items[n-1].note + "   ✓ seen by " + strings.Join(who, ", "))
		}
	}
	for _, out := range thisRef.state.Outbox {
		if out.Message.ChannelID != channel.ID || !thisRef.inView(out.Message) {
			continue
		}
		it := item{time: "     ", author: "@" + thisRef.state.Me.Handle, text: out.Message.Text, markdown: true,
			tone: widgets.ToneMuted, note: "… sending"}
		if out.State == clientapi.Failed {
			it.note, it.noteBad = "✗ not sent: "+out.Error+" (Alt+R retries, Escape twice discards)", true
			if thisRef.discardArmed && thisRef.discardChannel == channel.ID {
				it.note = "✗ not sent: " + out.Error + " · Press Escape again to discard"
			}
		}
		items = append(items, it)
	}
	return items
}

// inView reports whether an outbox message goes to the conversation open.
func (thisRef *TUI) inView(out clientapi.Outgoing) bool {
	switch {
	case thisRef.topic != "":
		topic := thisRef.topicByID(thisRef.topic)
		return out.TopicID == thisRef.topic || topic != nil && (out.ThreadOf == topic.RootID && topic.RootID != "" || strings.EqualFold(out.TopicTitle, topic.Title))
	case thisRef.threadOf != "":
		return out.ThreadOf == thisRef.threadOf
	case thisRef.newTopic != "":
		return strings.EqualFold(out.TopicTitle, thisRef.newTopic)
	}
	return out.ThreadOf == ""
}

func (thisRef *TUI) messageItem(message chatapi.Message) item {
	it := item{id: message.ID, time: message.Created.Local().Format("15:04"), author: "@" + thisRef.handles[message.AuthorID], text: message.Text,
		markdown: true}
	if message.Deleted {
		// only a thread's first message, kept so its replies stay reachable
		it.text, it.markdown = "Deleted; its thread stays.", false
		it.tone = widgets.ToneMuted
	}
	if message.Edited != nil && !message.Deleted {
		it.suffix, it.link = "(edited)", linkPrefix+"history:"+message.ID
	}
	if slices.Contains(message.Mentions, thisRef.state.Me.ID) {
		it.tone, it.bold = widgets.ToneWarning, true
	}
	if message.Public {
		it.tag = "⇄ public"
	}
	if message.AwaitingApproval {
		it.tag = "⧗ awaiting approval (" + thisRef.keys.label("ctrl+shift+a") + ")"
	}
	return it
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

// reactionsText is a message's reactions: "👍 2  🎉 1".
func reactionsText(reactions []chatapi.Reactions) string {
	var parts []string
	for _, r := range reactions {
		parts = append(parts, fmt.Sprintf("%s %d", r.Emoji, len(r.Users)))
	}
	return strings.Join(parts, "  ")
}

// actOnSelected is a key's action on the message selected (the GUI's
// Ctrl+R and Ctrl+Shift+Y/R/E/D/A/S).
func (thisRef *TUI) actOnSelected(action string) {
	id := thisRef.pane.Selected()
	if _, ok := thisRef.seen[id]; !ok || id == "" {
		widgets.Notify(thisRef.app, "Select a message first: click it, or Up and Down in the messages.", widgets.Info)
		return
	}
	thisRef.act(action, id)
}

// editMessage edits one of the user's messages (Up in an empty composer).
func (thisRef *TUI) editMessage(id string) { thisRef.act("edit", id) }

// act runs an action on a message: a reaction, a reply, an edit, a delete.
func (thisRef *TUI) act(action, id string) {
	var target *chatapi.Message
	for i := range thisRef.messages {
		if thisRef.messages[i].ID == id {
			target = &thisRef.messages[i]
		}
	}
	if target == nil {
		return
	}
	mine := target.AuthorID == thisRef.state.Me.ID
	react := func(emoji string) {
		remove := false
		for _, r := range target.Reactions {
			if r.Emoji == emoji && slices.Contains(r.Users, thisRef.state.Me.ID) {
				remove = true // the same emoji again takes it back
			}
		}
		thisRef.app.Go(func(ctx context.Context) {
			if _, err := thisRef.client.React(ctx, chatapi.Reaction{MessageID: id, Emoji: emoji, Remove: remove}); err != nil {
				thisRef.app.Do(func() { widgets.Notify(thisRef.app, "No reaction: "+message(err), widgets.Failure) })
			}
		})
	}
	switch action {
	case "reply":
		thisRef.openThread(id)
	case "move":
		thisRef.moveToTopic(*target)
	case "history":
		thisRef.editHistory(id)
	case "save":
		if len(target.Files) == 0 {
			widgets.Notify(thisRef.app, "The message has no files.", widgets.Info)
			return
		}
		files := target.Files
		thisRef.app.Go(func(ctx context.Context) {
			for _, file := range files {
				path, err := attach.Save(ctx, thisRef.client, file, attach.Downloads())
				thisRef.app.Do(func() {
					if err != nil {
						widgets.Notify(thisRef.app, "Not saved: "+message(err), widgets.Failure)
						return
					}
					widgets.Notify(thisRef.app, "Saved "+path, widgets.Success)
				})
			}
		})
	case "approve":
		if !target.AwaitingApproval {
			widgets.Notify(thisRef.app, "The message awaits no approval.", widgets.Info)
			return
		}
		where := "the platform"
		if c := thisRef.current(); c != nil && c.Bridge != "" {
			where = platformName(c.Bridge)
		}
		thisRef.confirmAction("Send publicly to "+where+"?", "“"+excerptOf(target.Text)+"”: an agent wrote it; everyone there sees it.", "Approve", func() {
			thisRef.app.Go(func(ctx context.Context) {
				if _, err := thisRef.client.Approve(ctx, id); err != nil {
					thisRef.app.Do(func() { widgets.Notify(thisRef.app, "Not approved: "+message(err), widgets.Failure) })
				}
			})
		})
	case "thumbsup":
		react("👍")
	case "👍", "👀", "✅", "🔥":
		react(action)
	case "react":
		thisRef.askReaction(react)
	case "edit":
		if !mine {
			widgets.Notify(thisRef.app, "Only your own messages can be edited.", widgets.Warning)
			return
		}
		thisRef.askLine("Edit", "the message", target.Text, func(text string) {
			thisRef.app.Go(func(ctx context.Context) {
				if _, err := thisRef.client.Edit(ctx, chatapi.MessageEdit{ID: id, Text: text}); err != nil {
					thisRef.app.Do(func() { widgets.Notify(thisRef.app, "Not edited: "+message(err), widgets.Failure) })
				}
			})
		})
	case "delete":
		if !mine && !thisRef.state.Me.Role.Admin() {
			widgets.Notify(thisRef.app, "Only your own messages can be deleted.", widgets.Warning)
			return
		}
		thisRef.confirmAction("Delete for everyone?", "“"+excerptOf(target.Text)+"” goes, its reactions too.", "Delete", func() {
			thisRef.app.Go(func(ctx context.Context) {
				if err := thisRef.client.Delete(ctx, id); err != nil {
					thisRef.app.Do(func() { widgets.Notify(thisRef.app, "Not deleted: "+message(err), widgets.Failure) })
				}
			})
		})
	}
}

// quickReactions are the GUI's hover bar's reactions (the owner,
// 2026-11-15), offered first when reacting.
var quickReactions = []string{"👍", "👀", "✅", "🔥"}

// askReaction offers the quick reactions as buttons, and a line for any
// other emoji (or :name:).
func (thisRef *TUI) askReaction(then func(emoji string)) {
	var dialog *widgets.Dialog
	other := widgets.NewInput("another emoji, or :name:")
	other.SetWidth(ui.Cells(36))
	var quick []ui.Widget
	var first *widgets.Button
	for _, emoji := range quickReactions {
		b := widgets.NewButton(emoji, func() { dialog.Close(); then(emoji) })
		if first == nil {
			first = b
		}
		quick = append(quick, b)
	}
	row := ui.Row(quick...)
	row.SetGap(1)
	other.OnSubmit(func(typed string) {
		if typed = strings.TrimSpace(typed); typed != "" {
			dialog.Close()
			then(typed)
		}
	})
	content := ui.Column(row, other)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "React", content, widgets.NewButton("Cancel", func() { dialog.Close() }))
	first.Focus()
}

// toggleReceipts switches the user's read receipts: off, they send none
// and are shown none.
func (thisRef *TUI) toggleReceipts() {
	send := thisRef.state.Me.NoReceipts
	thisRef.app.Go(func(ctx context.Context) {
		err := thisRef.client.SendReceipts(ctx, send)
		thisRef.app.Do(func() {
			switch {
			case err != nil:
				widgets.Notify(thisRef.app, "Not switched: "+message(err), widgets.Failure)
			case send:
				widgets.Notify(thisRef.app, "Read receipts on: people see what you read, you see what they read.", widgets.Success)
			default:
				widgets.Notify(thisRef.app, "Read receipts off: you send none, and see none.", widgets.Success)
			}
		})
	})
}

// attachFile asks for a file's path, uploads it, and keeps it for the
// next message.
func (thisRef *TUI) attachFile() {
	channel := thisRef.current()
	if channel == nil || !channel.Member {
		return
	}
	id := channel.ID
	thisRef.askLine("Attach a file", "its path: ~/Documents/plan.pdf", "", func(path string) {
		thisRef.app.Go(func(ctx context.Context) {
			file, err := attach.Upload(ctx, thisRef.client, id, path)
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Not attached: "+message(err), widgets.Failure)
					return
				}
				thisRef.pending = append(thisRef.pending, file)
				thisRef.showStatus()
				thisRef.composer.Focus()
			})
		})
	})
}

// askLine asks for a line in a dialog, filled with text, and gives what
// was typed to then.
func (thisRef *TUI) askLine(title, placeholder, text string, then func(string)) {
	field := widgets.NewInput(placeholder)
	field.SetWidth(ui.Cells(64))
	field.SetText(text)
	var dialog *widgets.Dialog
	done := func() {
		typed := strings.TrimSpace(field.Text())
		dialog.Close()
		if typed != "" {
			then(typed)
		}
	}
	field.OnSubmit(func(string) { done() })
	ok := widgets.NewButton("OK", done)
	ok.SetPrimary(true)
	dialog = widgets.ShowDialog(thisRef.app, title, field, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	field.Focus()
}

func excerptOf(text string) string {
	if runes := []rune(text); len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return text
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// loadOlder reads the page before the oldest message shown.
func (thisRef *TUI) loadOlder() {
	if !thisRef.more || len(thisRef.messages) == 0 || !thisRef.loading.TryLock() {
		return
	}
	channel, topic, before := thisRef.channel, thisRef.topic, thisRef.messages[0].Seq
	thisRef.app.Go(func(ctx context.Context) {
		defer thisRef.loading.Unlock()
		page, err := thisRef.client.History(ctx, chatapi.HistoryQuery{ChannelID: channel, TopicID: topic, BeforeSeq: before, Limit: historyLimit})
		if err != nil {
			return
		}
		thisRef.app.Do(func() {
			if channel != thisRef.channel || topic != thisRef.topic || len(thisRef.messages) == 0 || thisRef.messages[0].Seq != before {
				return
			}
			thisRef.messages, thisRef.more = append(page.Messages, thisRef.messages...), page.More
			thisRef.showMessages()
		})
	})
}

// markRead moves the read pointer to the newest message of the channel
// open, while its newest messages are in sight.
func (thisRef *TUI) markRead() {
	channel := thisRef.current()
	if channel == nil || !channel.Member || channel.Unread == 0 || !thisRef.pane.following() || thisRef.marked[channel.ID] >= channel.LastSeq {
		return
	}
	thisRef.marked[channel.ID] = channel.LastSeq
	id, seq := channel.ID, channel.LastSeq
	thisRef.app.Go(func(ctx context.Context) {
		thisRef.client.MarkRead(ctx, chatapi.ReadMark{ChannelID: id, Seq: seq})
	})
}

// --- sending

func (thisRef *TUI) send(message string) {
	if strings.TrimSpace(message) == "" && len(thisRef.pending) == 0 {
		return
	}
	channel := thisRef.current()
	if channel == nil {
		return
	}
	if !channel.Member {
		widgets.Notify(thisRef.app, "Join #"+channel.Name+" first: Ctrl+J", widgets.Warning)
		return
	}
	out := clientapi.Outgoing{ChannelID: channel.ID, Text: message}
	for _, file := range thisRef.pending {
		if file.ID != "" {
			out.Files = append(out.Files, file.ID)
		}
	}
	if channel.Bridge != "" {
		public := thisRef.isPublic(channel)
		out.Public = &public
	}
	switch {
	case thisRef.topic != "":
		out.TopicID = thisRef.topic
	case thisRef.threadOf != "":
		out.ThreadOf = thisRef.threadOf
	case thisRef.newTopic != "":
		out.TopicTitle = thisRef.newTopic
	case channel.Topics == chatapi.TopicsRequired:
		// The message needs a topic: ask for one, then send it there.
		thisRef.askTopic(func(title string) {
			thisRef.newTopic = title
			thisRef.showMessages()
			thisRef.send(message)
		})
		return
	}
	thisRef.composer.SetText("")
	thisRef.pending = nil
	thisRef.showStatus()
	thisRef.pane.reset()
	key := clientapi.Draft{ChannelID: channel.ID, TopicID: thisRef.topic}
	thisRef.app.Go(func(ctx context.Context) {
		if _, err := thisRef.client.Send(ctx, out); err != nil {
			thisRef.app.Do(func() { widgets.Notify(thisRef.app, "Not sent: "+err.Error(), widgets.Failure) })
			return
		}
		thisRef.client.SetDraft(ctx, key) // an empty draft drops it
	})
}

// outbox retries (or discards) the messages of the channel open that the
// server refused.
func (thisRef *TUI) outbox(retry bool) {
	var ids []string
	for _, out := range thisRef.state.Outbox {
		if out.State == clientapi.Failed && out.Message.ChannelID == thisRef.channel {
			ids = append(ids, out.ClientMsgID)
		}
	}
	thisRef.app.Go(func(ctx context.Context) {
		for _, id := range ids {
			if retry {
				thisRef.client.Retry(ctx, id)
			} else {
				thisRef.client.Discard(ctx, id)
			}
		}
	})
}

// --- drafts

func (thisRef *TUI) draftKey() clientapi.Draft {
	return clientapi.Draft{ChannelID: thisRef.channel, TopicID: thisRef.topic}
}

// saveDraft keeps what is typed in the conversation being left.
func (thisRef *TUI) saveDraft() {
	if thisRef.channel == "" || thisRef.threadOf != "" || thisRef.newTopic != "" {
		return
	}
	draft := thisRef.draftKey()
	draft.Text = thisRef.composer.Text()
	saved := ""
	for _, existing := range thisRef.state.Drafts {
		if existing.ChannelID == draft.ChannelID && existing.TopicID == draft.TopicID {
			saved = existing.Text
		}
	}
	if draft.Text == saved {
		return
	}
	thisRef.app.Go(func(ctx context.Context) { thisRef.client.SetDraft(ctx, draft) })
}

// loadDraft puts the draft of the conversation opened in the composer.
func (thisRef *TUI) loadDraft() {
	key := thisRef.draftKey()
	for _, draft := range thisRef.state.Drafts {
		if draft.ChannelID == key.ChannelID && draft.TopicID == key.TopicID && thisRef.threadOf == "" && thisRef.newTopic == "" {
			thisRef.composer.SetText(draft.Text)
			return
		}
	}
	thisRef.composer.SetText("")
}

// --- the status bar

func (thisRef *TUI) showStatus() {
	connection := thisRef.state.Connection
	left := ""
	if thisRef.known {
		left = thisRef.state.Org.Name + " · @" + thisRef.state.Me.Handle + " · "
	}
	switch connection.State {
	case clientapi.Online:
		left += "● online"
		if state, ok := thisRef.presence[thisRef.state.Me.ID]; ok && state != chatapi.PresenceOnline {
			left += " (" + live.Words(state) + ")"
		}
		if quiet := live.QuietWords(thisRef.state.Prefs, time.Now()); quiet != "" {
			left += " · " + quiet
		}
	case clientapi.Syncing:
		left += "◐ catching up"
	case clientapi.Offline:
		left += "○ offline: no server set up"
	case clientapi.SignedOut:
		left += "○ signed out"
	default:
		// the GUI's problem strip's sentences
		server := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(connection.Server, "wss://"), "ws://"), "/clients")
		waiting := 0
		for _, out := range thisRef.state.Outbox {
			if out.State == clientapi.Pending {
				waiting++
			}
		}
		if waiting > 0 {
			left += fmt.Sprintf("◌ Offline. %d %s will send when %s is back.", waiting, plural(waiting, "message", "messages"), server)
		} else {
			left += "◌ Can't reach " + server + " · trying again"
			if connection.Error != "" {
				left += " (" + connection.Error + ")"
			}
		}
	}
	thisRef.status.SetLeft(" " + left)
	pending, failed := 0, 0
	for _, out := range thisRef.state.Outbox {
		if out.State == clientapi.Failed {
			failed++
		} else {
			pending++
		}
	}
	right := ""
	for _, file := range thisRef.pending {
		right += attach.Label(file) + " "
	}
	if len(thisRef.pending) > 0 {
		right += "(" + thisRef.keys.label("shift+enter") + " sends) "
	}
	if pending > 0 {
		right += fmt.Sprintf("%d sending ", pending)
	}
	if failed > 0 {
		right += fmt.Sprintf("%d not sent ", failed)
	}
	thisRef.status.SetRight(right)
}

// --- dialogs

// switchItem is a row of the switcher: a conversation, or a person with no
// direct conversation yet.
type switchItem struct {
	channel *clientapi.Channel
	user    chatapi.User
}

// showSwitcher opens a list of the conversations and the people, filtered
// as typed (as the GUI's Ctrl+K): a person opens the direct conversation
// with them.
func (thisRef *TUI) showSwitcher() {
	var shown []switchItem
	filter := widgets.NewInput("Jump to a channel or a person")
	list := widgets.NewList(0, func(painter *ui.Painter, index int, style ui.Style) {
		if index >= len(shown) {
			return
		}
		item := shown[index]
		if item.channel == nil {
			x := painter.Text(1, 0, "@"+item.user.Handle, style)
			painter.Text(1+x+1, 0, nameOrHandle(item.user)+" · new direct message", mergeBackground(painter.Theme().Muted, style))
			return
		}
		name := "#" + item.channel.Name
		if item.channel.Direct {
			name = "@" + thisRef.directName(item.channel)
		}
		if item.channel.Unread > 0 {
			name += fmt.Sprintf("  (%d)", item.channel.Unread)
		}
		painter.Text(1, 0, name, style)
	})
	list.SetHeight(ui.Cells(10))
	list.SetWidth(ui.Cells(52))
	match := func(typed string) {
		shown = shown[:0]
		typed = strings.ToLower(strings.TrimLeft(typed, "#@"))
		direct := map[string]bool{}
		for _, e := range thisRef.entries {
			if e.channel == nil {
				continue
			}
			name := e.channel.Name
			if e.channel.Direct {
				name = thisRef.directName(e.channel)
				if others := thisRef.others(e.channel); len(others) == 1 {
					direct[others[0]] = true
				}
			}
			if strings.Contains(strings.ToLower(name), typed) {
				shown = append(shown, switchItem{channel: e.channel})
			}
		}
		people := slices.Clone(thisRef.state.Users)
		slices.SortFunc(people, func(a, b chatapi.User) int {
			return strings.Compare(strings.ToLower(a.Handle), strings.ToLower(b.Handle))
		})
		for _, u := range people {
			if u.ID == thisRef.state.Me.ID || direct[u.ID] || u.Deactivated || u.Role == chatapi.RoleContact {
				continue
			}
			if strings.Contains(strings.ToLower(u.Handle+" "+u.Name), typed) {
				shown = append(shown, switchItem{user: u})
			}
		}
		list.SetCount(len(shown))
		list.SetSelected(0)
	}
	match("")
	var dialog *widgets.Dialog
	open := func() {
		if index := list.Selected(); index >= 0 && index < len(shown) {
			if item := shown[index]; item.channel != nil {
				thisRef.openChannel(item.channel.ID)
			} else {
				thisRef.openDirect([]string{item.user.ID})
			}
		}
		dialog.Close()
		thisRef.composer.Focus()
	}
	filter.OnChange(match)
	filter.OnSubmit(func(string) { open() })
	filter.AddCommand(ui.Command{Name: "switch.down", Keys: []string{"down"}, Run: func() { list.SetSelected(min(list.Selected()+1, len(shown)-1)) }})
	filter.AddCommand(ui.Command{Name: "switch.up", Keys: []string{"up"}, Run: func() { list.SetSelected(max(list.Selected()-1, 0)) }})
	list.OnActivate(func(int) { open() })
	dialog = widgets.ShowDialog(thisRef.app, "Switch to", ui.Column(filter, list))
	filter.Focus()
}

// showNewChannel asks for a channel as the GUI's New channel does: its
// name (made a slug as typed, an existing one said), what it is for, who
// can find it, how conversations work, its group (the channel open's), and
// people to add.
func (thisRef *TUI) showNewChannel() {
	if !thisRef.known {
		return
	}
	label := func(text string, w ui.Widget) ui.Widget {
		l := widgets.NewLabel(text)
		l.SetWidth(ui.Cells(16))
		return ui.Row(l, w)
	}
	name := widgets.NewInput("e.g. #customer-feedback")
	name.SetWidth(ui.Cells(44))
	slug := widgets.NewLabel("")
	slug.SetTone(widgets.ToneMuted)
	name.OnChange(func(typed string) {
		s := channelSlug(typed)
		switch {
		case s == "":
			slug.SetText("")
			slug.SetTone(widgets.ToneMuted)
		case slices.ContainsFunc(thisRef.state.Channels, func(c clientapi.Channel) bool { return !c.Direct && c.Name == s }):
			slug.SetText("#" + s + " exists: Ctrl+K opens it.")
			slug.SetTone(widgets.ToneWarning)
		default:
			slug.SetText("#" + s)
			slug.SetTone(widgets.ToneMuted)
		}
	})
	purpose := widgets.NewInput("What it's for (optional)")
	purpose.SetWidth(ui.Cells(44))
	who := widgets.NewChoiceField("Public: anyone in the org can browse and join it", "Private: only the people added see it")
	who.SetValue(0)
	mode := widgets.NewChoiceField("Threads: messages flow; any message can start a thread", "Topics: every message belongs to a named topic, like a ticket")
	mode.SetValue(0)
	groups := []string{"No group"}
	at := 0
	current := ""
	if channel := thisRef.current(); channel != nil && !channel.Direct {
		current = channel.GroupID
	}
	for i, g := range thisRef.state.Groups {
		groups = append(groups, g.Name)
		if g.ID == current {
			at = i + 1
		}
	}
	group := widgets.NewChoiceField(groups...)
	group.SetValue(at)
	people := widgets.NewInput("@handle, @handle")
	people.SetWidth(ui.Cells(44))
	var dialog *widgets.Dialog
	create := func() {
		newChannel := chatapi.NewChannel{Name: channelSlug(name.Text()), Purpose: strings.TrimSpace(purpose.Text()), Private: who.Index() == 1, Topics: chatapi.TopicsOptional}
		if mode.Index() == 1 {
			newChannel.Topics = chatapi.TopicsRequired
		}
		if i := group.Index(); i > 0 && i <= len(thisRef.state.Groups) {
			newChannel.GroupID = thisRef.state.Groups[i-1].ID
		}
		if newChannel.Name == "" {
			name.Focus()
			return
		}
		ids, unknown := thisRef.handlesToIDs(people.Text())
		if len(unknown) > 0 {
			widgets.Notify(thisRef.app, "No one is "+strings.Join(unknown, ", "), widgets.Warning)
			return
		}
		dialog.Close()
		thisRef.app.Go(func(ctx context.Context) {
			made, err := thisRef.client.CreateChannel(ctx, newChannel)
			if err == nil && len(ids) > 0 {
				err = thisRef.client.AddMembers(ctx, chatapi.Members{ChannelID: made.ID, UserIDs: ids})
			}
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Not made: "+message(err), widgets.Failure)
					if made.ID == "" {
						return
					}
				}
				thisRef.openChannel(made.ID)
				thisRef.composer.Focus()
			})
		})
	}
	name.OnSubmit(func(string) { create() })
	ok := widgets.NewButton("Create", create)
	ok.SetPrimary(true)
	content := ui.Column(label("Name", name), label("", slug), label("Purpose", purpose), label("Who can find it", who), label("Conversations", mode),
		label("Group", group), label("Add people", people))
	dialog = widgets.ShowDialog(thisRef.app, "New channel", content, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	name.Focus()
}

// showNewTopic asks for a topic's title, and opens it to write its first
// message.
func (thisRef *TUI) showNewTopic() {
	if thisRef.current() == nil {
		return
	}
	thisRef.askTopic(func(title string) {
		thisRef.saveDraft()
		thisRef.topic, thisRef.threadOf, thisRef.newTopic = "", "", title
		for _, topic := range thisRef.topics {
			if topic.RootID == "" && strings.EqualFold(topic.Title, title) {
				thisRef.topic, thisRef.newTopic = topic.ID, ""
			}
		}
		thisRef.pane.reset()
		thisRef.showMessages()
		thisRef.requestReload()
		thisRef.composer.Focus()
	})
}

func (thisRef *TUI) askTopic(then func(title string)) {
	title := widgets.NewInput("topic")
	var dialog *widgets.Dialog
	done := func() {
		typed := strings.TrimSpace(title.Text())
		if typed == "" {
			return
		}
		dialog.Close()
		then(typed)
	}
	title.OnSubmit(func(string) { done() })
	ok := widgets.NewButton("Start", done)
	ok.SetPrimary(true)
	dialog = widgets.ShowDialog(thisRef.app, "Topic", title, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	title.Focus()
}

func (thisRef *TUI) join() {
	channel := thisRef.current()
	if channel == nil || channel.Member {
		return
	}
	id := channel.ID
	thisRef.app.Go(func(ctx context.Context) {
		if err := thisRef.client.JoinChannel(ctx, id); err != nil {
			thisRef.app.Do(func() { widgets.Notify(thisRef.app, "Not joined: "+message(err), widgets.Failure) })
		}
	})
}

// message is what a person reads of an error.
func message(err error) string {
	if errors.Is(err, clientapi.ErrOffline) {
		return "the server is not reachable now"
	}
	text := err.Error()
	if at := strings.LastIndex(text, "chatapi: "); at >= 0 {
		text = text[at+len("chatapi: "):]
	}
	return text
}

// isPublic reports whether the composer of a bridged channel sends to the
// platform: the channel's default until switched (Ctrl+P), never by itself.
func (thisRef *TUI) isPublic(channel *clientapi.Channel) bool {
	if public, switched := thisRef.public[channel.ID]; switched {
		return public
	}
	return channel.BridgePublic
}

func (thisRef *TUI) togglePublic() {
	channel := thisRef.current()
	if channel == nil || channel.Bridge == "" {
		return
	}
	thisRef.public[channel.ID] = !thisRef.isPublic(channel)
	thisRef.showMessages()
}

// directName is a direct conversation's name: its other people's handles.
// others are a direct conversation's people but the user.
func (thisRef *TUI) others(channel *clientapi.Channel) []string {
	var ids []string
	for _, id := range channel.Members {
		if id != thisRef.state.Me.ID {
			ids = append(ids, id)
		}
	}
	return ids
}

func (thisRef *TUI) directName(channel *clientapi.Channel) string {
	var names []string
	for _, id := range channel.Members {
		if id != thisRef.state.Me.ID {
			names = append(names, thisRef.handles[id])
		}
	}
	if len(names) == 0 {
		return thisRef.state.Me.Handle + " (you)"
	}
	return strings.Join(names, ", ")
}

// showNewDirect asks for people's handles, and opens the direct
// conversation with them.
func (thisRef *TUI) showNewDirect() {
	people := widgets.NewInput("@handle, @handle")
	var dialog *widgets.Dialog
	start := func() {
		ids, unknown := thisRef.handlesToIDs(people.Text())
		if len(unknown) > 0 {
			widgets.Notify(thisRef.app, "No one is "+strings.Join(unknown, ", "), widgets.Warning)
			return
		}
		if len(ids) == 0 {
			return
		}
		dialog.Close()
		thisRef.openDirect(ids)
	}
	people.OnSubmit(func(string) { start() })
	ok := widgets.NewButton("Open", start)
	ok.SetPrimary(true)
	dialog = widgets.ShowDialog(thisRef.app, "New direct message", people, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	people.Focus()
}

// openDirect opens the direct conversation with people (made when new).
func (thisRef *TUI) openDirect(ids []string) {
	thisRef.app.Go(func(ctx context.Context) {
		channel, err := thisRef.client.OpenDirect(ctx, ids)
		thisRef.app.Do(func() {
			if err != nil {
				widgets.Notify(thisRef.app, "Not opened: "+message(err), widgets.Failure)
				return
			}
			thisRef.openChannel(channel.ID)
			thisRef.composer.Focus()
		})
	})
}

// --- the state's helpers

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

func nameOf(state clientapi.State, id string) string {
	for _, channel := range state.Channels {
		if channel.ID == id {
			return channel.Name
		}
	}
	return ""
}

func isMember(state clientapi.State, id string) bool {
	for _, channel := range state.Channels {
		if channel.ID == id {
			return channel.Member
		}
	}
	return false
}

func isPrivate(state clientapi.State, id string) bool {
	for _, channel := range state.Channels {
		if channel.ID == id {
			return channel.Private
		}
	}
	return false
}
