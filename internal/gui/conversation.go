package gui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	wtranscript "goframework.io/desktop-ui-widgets/transcript"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// The conversation: its header (the channel's name and purpose, or the
// topic's breadcrumb; members, threads or topics, files, about), the
// messages with their hover bar, the topic list of a channel that keeps
// every message in a topic, who is typing, and the composer: Enter a new
// line, Shift+Enter sends (the owner, 2026-11-15).

type conversation struct {
	chatView *widgets.FlexBox

	backButton   *widgets.IconButton
	title        *widgets.Label
	purpose      *widgets.Label
	renameButton *widgets.IconButton
	resolve      *widgets.IconButton
	newTopicBtn  *widgets.Button
	members      *widgets.IconButton
	threads      *widgets.IconButton
	files        *widgets.IconButton
	about        *widgets.IconButton

	transcript *transcript
	topicsView *widgets.FlexBox
	topicList  *clickList
	topicShown []string // the topic list's rows
	topicShow  *widgets.Segmented
	topicEmpty *widgets.Label

	typingLine *widgets.Label
	composer   *composerArea
	topicField *widgets.TextField
	topicRow   *widgets.FlexBox
	chipsRow   *widgets.FlexBox
	chips      *widgets.ChipBar
	publicBar  *widgets.Segmented
	publicLine *widgets.Label
	composing  *widgets.FlexBox // the composer's rows
	preview    *widgets.Box     // in place of the composer, in a channel not joined
	previewMsg *widgets.Label
	archived   *widgets.Box
	drop       *widgets.DropZone
}

// composerArea is a multi-line message field: Enter a new line,
// Shift+Enter sends; Up in an empty one edits the last message; the
// window's shortcuts reach it first.
type composerArea struct {
	*widgets.TextArea
	send   func()
	up     func() bool
	accel  func(widget.KeyEvent) bool
	escape func() bool
	key    func(widget.KeyEvent) // sees every key first (a first Escape taken back)
}

func newComposerArea(placeholder string, send func()) *composerArea {
	c := &composerArea{TextArea: widgets.NewTextArea("", placeholder, nil), send: send}
	c.Init(c) // the window gives the keys to this type
	c.FitRows, c.MinRows, c.MaxRows = true, 1, 10
	return c
}

func (thisRef *composerArea) KeyPress(e widget.KeyEvent) bool {
	if thisRef.key != nil {
		thisRef.key(e)
	}
	switch {
	case e.Key == platform.KeyReturn && e.Mods.Shift() && !e.Mods.Ctrl() && !e.Mods.Alt():
		if thisRef.send != nil {
			thisRef.send()
		}
		return true
	case e.Key == platform.KeyUp && e.Mods == 0 && thisRef.Text == "" && thisRef.up != nil:
		return thisRef.up()
	case e.Key == platform.KeyEscape && thisRef.escape != nil:
		return thisRef.escape()
	case (e.Mods.Ctrl() || e.Mods.Alt()) && thisRef.accel != nil && thisRef.accel(e):
		return true
	}
	return thisRef.TextArea.KeyPress(e)
}

func (thisRef *composerArea) SetText(text string) {
	thisRef.TextArea.SetText(text)
	thisRef.RequestLayout()
}

func (thisRef *GUI) buildConversation() {
	thisRef.backButton = widgets.NewFlatIconButton(style.IconArrowLeft, "Back to the channel (Escape)", func() { thisRef.openTopic("") })
	thisRef.title = widgets.NewTitle("")
	thisRef.title.Truncate = widgets.TruncateEnd
	thisRef.purpose = widgets.NewLabel("")
	thisRef.purpose.Tone = widgets.ToneMuted
	thisRef.purpose.Truncate = widgets.TruncateEnd
	thisRef.renameButton = widgets.NewFlatIconButton(style.IconPen, "Rename the topic", thisRef.renameTopic)
	thisRef.resolve = widgets.NewFlatIconButton(style.IconCheck, "Resolve the topic", thisRef.toggleResolved)
	thisRef.newTopicBtn = widgets.NewButton("New topic", thisRef.newTopicDialog)
	thisRef.newTopicBtn.Icon = style.IconPlus
	thisRef.newTopicBtn.Tip = "Start a topic (Ctrl+T)"
	thisRef.members = widgets.NewFlatIconButton(style.IconUsers, "Members", func() { thisRef.togglePanel(panelMembers) })
	thisRef.threads = widgets.NewFlatIconButton(style.IconThreads, "Threads", func() { thisRef.togglePanel(panelThreads) })
	thisRef.files = widgets.NewFlatIconButton(style.IconAttach, "Files", func() { thisRef.togglePanel(panelFiles) })
	thisRef.about = widgets.NewFlatIconButton(style.IconInfo, "About this channel (Ctrl+I)", func() { thisRef.togglePanel(panelAbout) })
	for _, b := range []*widgets.IconButton{thisRef.backButton, thisRef.renameButton, thisRef.resolve, thisRef.members, thisRef.threads, thisRef.files, thisRef.about} {
		b.SetFocusOnClick(false)
	}
	names := widgets.NewRow(thisRef.backButton, thisRef.title, thisRef.renameButton).WithGap(4).WithAlign(layout.AlignCenter)
	headerRow := widgets.NewRow().WithGap(12).WithAlign(layout.AlignCenter)
	headerRow.Add(names)
	headerRow.AddFlex(thisRef.purpose, 1)
	headerRow.Add(widgets.NewRow(thisRef.resolve, thisRef.newTopicBtn, thisRef.members, thisRef.threads, thisRef.files, thisRef.about).WithGap(2).WithAlign(layout.AlignCenter))
	header := widgets.NewBox(widgets.BackgroundField, widgets.NewHeightBox(52, headerRow)).WithPadding(18, 0, 10, 0).WithRules(style.EdgeBottom)

	thisRef.transcript = newTranscript()
	thisRef.transcript.OnActivate = func(key string) {
		if e, ok := thisRef.transcript.byKey[key]; ok && e.id != "" && thisRef.whole() {
			thisRef.openThread(e.id)
		}
	}
	// a click on a message opens its thread on the right (the owner,
	// 2026-11-16), a new one when it has none
	thisRef.transcript.onClick = func(key string) {
		if e, ok := thisRef.transcript.byKey[key]; ok && e.id != "" {
			if m, ok := thisRef.seen[e.id]; ok && !m.Deleted || ok && thisRef.hasThread(e.id) {
				thisRef.openThread(e.id)
			}
		}
	}
	thisRef.transcript.OnLink = thisRef.followLink
	thisRef.transcript.OnTop = thisRef.loadOlder
	thisRef.transcript.tip = thisRef.linkTip
	thisRef.transcript.onChip = thisRef.chipClicked
	thisRef.transcript.SetAccessibleName("Messages")
	thisRef.transcript.Actions = func(key string) []widgets.RowAction { return thisRef.barActions(thisRef.transcript, key) }

	thisRef.buildTopicList()

	thisRef.typingLine = widgets.NewLabel("")
	thisRef.typingLine.Tone = widgets.ToneMuted
	thisRef.typingLine.Scale = 0.9
	thisRef.typingLine.SetAccessibleName("Who is typing")

	thisRef.composer = newComposerArea("Message", func() { thisRef.send() })
	thisRef.composer.SetAccessibleName("Message")
	thisRef.composer.OnInput = thisRef.typed
	thisRef.composer.up = thisRef.editLast
	thisRef.composer.accel = thisRef.accelerator
	thisRef.composer.key = thisRef.keyPressed
	thisRef.topicField = widgets.NewTextField("", "Topic: what is it about?", nil)
	thisRef.topicField.SetAccessibleName("Topic")
	thisRef.topicField.OnSubmit = func(string) { thisRef.composer.RequestFocus() }
	thisRef.chips = widgets.NewChipBar("")
	thisRef.chips.OnRemove = func(i int) {
		if i >= 0 && i < len(thisRef.pending) {
			thisRef.pending = slices.Delete(thisRef.pending, i, i+1)
			thisRef.drawComposer()
		}
	}
	thisRef.chips.SetAccessibleName("Files to send")
	thisRef.publicBar = widgets.NewSegmented([]string{"Internal note", "Public"}, 0, func(i int) {
		if c := thisRef.current(); c != nil {
			thisRef.public[c.ID] = i == 1
			thisRef.drawComposer()
		}
	})
	thisRef.publicBar.SetAccessibleName("Send as (Ctrl+P)")
	thisRef.publicLine = widgets.NewLabel("")
	thisRef.publicLine.Scale = 0.9
	attachButton := widgets.NewFlatIconButton(style.IconAttach, "Attach a file (Ctrl+U)", thisRef.attachFile)
	var emoji *widgets.IconButton
	emoji = widgets.NewFlatIconButton(style.IconEmoji, "Insert an emoji", func() { thisRef.emojiPicker(anchorOf(emoji), thisRef.insertEmoji) })
	emoji.SetFocusOnClick(false)
	send := widgets.NewIconButton(style.IconSend, "Send (Shift+Enter)", func() { thisRef.send() })
	send.Primary = true
	for _, b := range []*widgets.IconButton{attachButton, send} {
		b.SetFocusOnClick(false)
	}
	writeRow := widgets.NewRow().WithGap(6).WithAlign(layout.AlignEnd)
	writeRow.Add(attachButton)
	writeRow.Add(thisRef.publicBar)
	writeRow.AddFlex(thisRef.composer, 1)
	writeRow.Add(emoji)
	writeRow.Add(send)
	// the topic field, the files and the line under line up with the text
	aligned := func(c widget.Component) *widgets.FlexBox {
		row := widgets.NewRow().WithGap(0).WithPadding(40, 0, 76, 0)
		row.AddFlex(c, 1)
		return row
	}
	thisRef.topicRow, thisRef.chipsRow = aligned(thisRef.topicField), aligned(thisRef.chips)
	thisRef.composing = widgets.NewColumn(thisRef.topicRow, thisRef.chipsRow, writeRow, aligned(thisRef.publicLine)).WithGap(6).WithPadding(16, 2, 16, 12)

	thisRef.previewMsg = widgets.NewLabel("")
	join := widgets.NewButton("Join channel", thisRef.join)
	join.Primary, join.Tip = true, "Join (Ctrl+J)"
	previewRow := widgets.NewRow().WithGap(12).WithAlign(layout.AlignCenter)
	previewRow.AddFlex(thisRef.previewMsg, 1)
	previewRow.Add(join)
	thisRef.preview = widgets.NewBox(widgets.BackgroundSurfaceAlt, previewRow).WithPadding(18, 10, 14, 10).WithRules(style.EdgeTop)
	unarchive := widgets.NewButton("Unarchive", func() { thisRef.setArchived(false) })
	archivedText := widgets.NewLabel("Archived · read-only")
	archivedText.Tone = widgets.ToneMuted
	archivedRow := widgets.NewRow().WithGap(12).WithAlign(layout.AlignCenter)
	archivedRow.AddFlex(archivedText, 1)
	archivedRow.Add(unarchive)
	thisRef.archived = widgets.NewBox(widgets.BackgroundSurfaceAlt, archivedRow).WithPadding(18, 10, 14, 10).WithRules(style.EdgeTop)

	body := widgets.NewColumn().WithGap(0)
	body.AddFlex(widgets.NewStack(thisRef.transcript, thisRef.topicsView), 1)
	body.Add(widgets.NewPad(2, widgets.NewRow(thisRef.typingLine).WithPadding(16, 0, 16, 0)))
	body.Add(thisRef.composing)
	body.Add(thisRef.preview)
	body.Add(thisRef.archived)
	thisRef.drop = widgets.NewDropZone(body, func(paths []string) {
		for _, path := range paths {
			thisRef.attachPath(path)
		}
	})
	thisRef.chatView = widgets.NewColumn(header).WithGap(0)
	thisRef.chatView.AddFlex(widgets.NewBox(widgets.BackgroundField, thisRef.drop), 1)
}

// drawConversation shows the channel open: its header, its messages or its
// topic list, the composer or what stands in for it.
func (thisRef *GUI) drawConversation() {
	if thisRef.view != viewChat {
		return
	}
	thisRef.drawHeader()
	topicList := thisRef.topicListShown()
	thisRef.transcript.SetVisible(!topicList)
	thisRef.topicsView.SetVisible(topicList)
	if topicList {
		thisRef.drawTopicList()
	} else {
		thisRef.drawMessages()
	}
	thisRef.drawTyping()
	thisRef.drawComposer()
	thisRef.chatView.RequestLayout()
}

// topicListShown reports whether the conversation is a channel's topic list:
// a channel that keeps every message in a topic, no topic open.
func (thisRef *GUI) topicListShown() bool {
	c := thisRef.current()
	return c != nil && c.Topics == chatapi.TopicsRequired && thisRef.whole()
}

func (thisRef *GUI) drawHeader() {
	c := thisRef.current()
	inTopic := false
	title, purpose := "", ""
	switch {
	case c == nil && thisRef.state.Known:
		title, purpose = "Welcome to "+thisRef.state.Org.Name, "Create a channel with + in the sidebar, or browse the channels with explore."
	case c == nil:
		title = "Waiting for the server…"
	case c.Direct:
		title = thisRef.directName(c)
		if others := thisRef.others(c); len(others) == 1 {
			purpose = "@" + thisRef.handles[others[0]].Handle + " · " + live.Words(thisRef.presence[others[0]])
		} else {
			purpose = fmt.Sprintf("%d people", len(c.Members))
		}
	default:
		title, purpose = "# "+c.Name, c.Purpose
		if c.Private {
			title = "🔒 " + c.Name
		}
		if c.Bridge != "" {
			purpose = "⇄ " + platformName(c.Bridge) + "   " + purpose
		}
	}
	thisRef.title.SetText(title)
	thisRef.purpose.SetText(purpose)
	thisRef.backButton.SetVisible(inTopic)
	thisRef.renameButton.SetVisible(false)
	thisRef.resolve.SetVisible(false)
	thisRef.newTopicBtn.SetVisible(thisRef.topicListShown() && c.Member)
	thisRef.drawHeaderButtons()
}

// drawHeaderButtons counts the header's buttons and marks the one whose
// panel is open.
func (thisRef *GUI) drawHeaderButtons() {
	c := thisRef.current()
	for _, b := range []*widgets.IconButton{thisRef.members, thisRef.threads, thisRef.files, thisRef.about} {
		b.SetVisible(c != nil)
	}
	if c == nil {
		return
	}
	thisRef.members.Badge = ""
	if n := len(c.Members); n > 0 {
		thisRef.members.Badge = fmt.Sprint(n)
	}
	thisRef.members.SetAction(fmt.Sprintf("Members (%d)", len(c.Members)))
	threads, unread := 0, 0
	for _, t := range thisRef.topics {
		if t.RootID != "" || c.Topics == chatapi.TopicsRequired {
			threads++
			if thisRef.state.Unread(t) {
				unread++
			}
		}
	}
	thisRef.threads.Badge = ""
	if unread > 0 {
		thisRef.threads.Badge = fmt.Sprint(unread)
	}
	what := "Threads"
	if c.Topics == chatapi.TopicsRequired {
		what = "Topics"
	}
	thisRef.threads.SetAction(fmt.Sprintf("%s (%d)", what, threads))
	thisRef.threads.SetVisible(!c.Direct && !thisRef.topicListShown())
	about := "About this channel (Ctrl+I)"
	if c.Direct {
		about = "About this conversation (Ctrl+I)"
	}
	thisRef.about.SetAction(about)
	for b, p := range map[*widgets.IconButton]panel{thisRef.members: panelMembers, thisRef.threads: panelThreads, thisRef.files: panelFiles, thisRef.about: panelAbout} {
		b.Flat = thisRef.panel != p
		b.Invalidate()
	}
}

func (thisRef *GUI) drawMessages() {
	c := thisRef.current()
	empty := ""
	switch {
	case c == nil:
	case !c.Member && c.Private:
		empty = "This channel is private."
	case c.Direct:
		empty = "This is the start of your conversation with " + thisRef.directName(c) + "."
	case thisRef.topic != "":
		empty = "No messages in this topic yet."
	default:
		empty = "This is the start of #" + c.Name + "."
		if c.Purpose != "" {
			empty += " " + c.Purpose
		}
	}
	thisRef.transcript.setEntries(thisRef.entries(c), empty) // following the newest while it did
}

// entries are the messages of the conversation open, and the outbox's for
// it, as the transcript shows them.
func (thisRef *GUI) entries(c *clientapi.Channel) []entry {
	if c == nil {
		return nil
	}
	threads := map[string]chatapi.Topic{}
	for _, t := range thisRef.topics {
		if t.RootID != "" {
			threads[t.RootID] = t
		}
	}
	var out []entry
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
				continue // a reply in a thread: under its first message's count
			}
			if t != nil {
				tag = t.Title
			}
		}
		t, thread := threads[m.ID]
		if m.Deleted && !thread {
			continue // a deleted message leaves nothing behind (the owner, 2026-11-16)
		}
		e := thisRef.entryOf(m)
		e.tag = tag
		e.grouped = previous != nil && previous.AuthorID == m.AuthorID && tag == "" && m.Created.Sub(previous.Created) < 5*time.Minute
		if thread && thisRef.whole() {
			e.tail = append(e.tail, thisRef.threadNote(m.ID, t))
		}
		if i == len(thisRef.messages)-1 {
			var who []string
			for _, id := range seenBy(thisRef.receipts, m, thisRef.state.Me.ID) {
				who = append(who, nameOf(thisRef.handles[id]))
			}
			if len(who) > 0 {
				e.tail = append(e.tail, wtranscript.Line{Spans: []wtranscript.Span{{Text: "✓ Seen by " + strings.Join(who, ", "), Tone: widgets.ToneMuted}}})
			}
		}
		out = append(out, e)
		previous = &thisRef.messages[i]
	}
	return append(out, thisRef.outboxEntries(c, func(o clientapi.Outgoing) bool { return thisRef.inView(o) })...)
}

// outboxEntries are the messages on their way to a conversation: dimmed
// while waiting, red with Retry and Discard when refused.
func (thisRef *GUI) outboxEntries(c *clientapi.Channel, in func(clientapi.Outgoing) bool) []entry {
	var out []entry
	me := thisRef.state.Me
	for _, item := range thisRef.state.Outbox {
		if item.Message.ChannelID != c.ID || !in(item.Message) || item.State == clientapi.Sent || item.State == clientapi.Discarded {
			continue
		}
		e := entry{key: "outbox:" + item.ClientMsgID, userID: me.ID, author: nameOf(me), meta: "@" + me.Handle, text: item.Message.Text, markdown: true, muted: true}
		line := wtranscript.Line{Spans: []wtranscript.Span{{Text: "sending…", Tone: widgets.ToneMuted}}}
		if item.State == clientapi.Failed {
			line = wtranscript.Line{Spans: []wtranscript.Span{
				{Text: "Not sent: " + item.Error + " · ", Tone: widgets.ToneDanger},
				{Text: "Retry", Tone: widgets.ToneDanger, Bold: true, Link: "retry:" + item.ClientMsgID},
				{Text: " · ", Tone: widgets.ToneDanger},
				{Text: "Discard", Tone: widgets.ToneDanger, Bold: true, Link: "discard:" + item.ClientMsgID},
			}}
			if thisRef.discardArmed && thisRef.discardChannel == c.ID {
				line.Spans = append(line.Spans, wtranscript.Span{Text: " · Press Escape again to discard", Tone: widgets.ToneDanger})
			}
		}
		e.notes = append(e.notes, line)
		out = append(out, e)
	}
	return out
}

// threadNote is the line under a thread's first message: "3 replies · last
// 2 min ago", a link that opens the thread.
func (thisRef *GUI) threadNote(rootID string, t chatapi.Topic) wtranscript.Line {
	replies := t.Replies
	tone := widgets.ToneAccent
	text := fmt.Sprintf("%d %s", replies, plural(replies, "reply", "replies"))
	line := wtranscript.Line{Spans: []wtranscript.Span{{Text: text, Tone: tone, Bold: true, Link: "thread:" + rootID}}}
	if !t.LastActive.IsZero() {
		line.Spans = append(line.Spans, wtranscript.Span{Text: " · last " + live.Ago(t.LastActive, time.Now()), Tone: widgets.ToneMuted})
	}
	if thisRef.state.Unread(t) {
		line.Spans = append(line.Spans, wtranscript.Span{Text: " · new", Tone: widgets.ToneAccent})
	}
	return line
}

func (thisRef *GUI) entryOf(m chatapi.Message) entry {
	user := thisRef.handles[m.AuthorID]
	e := entry{id: m.ID, userID: m.AuthorID, author: nameOf(user), meta: "@" + user.Handle + " · " + m.Created.Local().Format("15:04"), text: m.Text,
		markdown: true, public: m.Public}
	if m.Deleted {
		// only a thread's first message, kept so its replies stay reachable
		e.text, e.muted, e.markdown = "Deleted; its thread stays.", true, false
		return e
	}
	e.edited = m.Edited != nil
	e.mention = slices.Contains(m.Mentions, thisRef.state.Me.ID)
	if m.Public {
		e.meta += " · ⇄ public"
	}
	if m.AwaitingApproval {
		e.notes = append(e.notes, wtranscript.Line{Spans: []wtranscript.Span{{Text: "⧗ Awaiting approval · ", Tone: widgets.ToneWarning},
			{Text: "Approve", Tone: widgets.ToneWarning, Bold: true, Link: "approve:" + m.ID}}})
	}
	if len(m.Files) > 0 {
		var spans []wtranscript.Span
		for i, f := range m.Files {
			if i > 0 {
				spans = append(spans, wtranscript.Span{Text: "   "})
			}
			spans = append(spans, wtranscript.Span{Text: attach.Label(f), Tone: widgets.ToneAccent, Link: "file:" + m.ID + ":" + f.ID})
		}
		e.notes = append(e.notes, wtranscript.Line{Spans: spans})
	}
	for _, r := range m.Reactions {
		chip := reactionChip{emoji: r.Emoji, count: len(r.Users)}
		var who []string
		for _, user := range r.Users {
			if user == thisRef.state.Me.ID {
				chip.mine = true
				continue
			}
			who = append(who, nameOf(thisRef.handles[user]))
		}
		if chip.mine {
			who = append(who, "you")
		}
		chip.who = strings.Join(who, ", ") + " reacted with " + r.Emoji
		if chip.mine {
			chip.who += " · click to take yours back"
		}
		e.reactions = append(e.reactions, chip)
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

func (thisRef *GUI) inView(out clientapi.Outgoing) bool {
	switch {
	case thisRef.topic != "":
		t := thisRef.topicByID(thisRef.topic)
		return out.TopicID == thisRef.topic || t != nil && strings.EqualFold(out.TopicTitle, t.Title)
	case thisRef.newTopic != "":
		return strings.EqualFold(out.TopicTitle, thisRef.newTopic)
	}
	return out.ThreadOf == "" && out.TopicID == "" && out.TopicTitle == ""
}

// drawComposer shows the composer as the conversation wants it: the topic
// field when a topic is being started, the files to send, the public or
// internal switch of a bridged channel; a preview bar in a channel not
// joined, an archived bar in an archived one.
func (thisRef *GUI) drawComposer() {
	c := thisRef.current()
	joined := c != nil && c.Member && !c.Archived
	thisRef.composing.SetVisible(joined)
	thisRef.preview.SetVisible(c != nil && !c.Member && !c.Private)
	thisRef.archived.SetVisible(c != nil && c.Member && c.Archived)
	if c == nil {
		return
	}
	if !c.Member {
		what := "You're previewing #" + c.Name
		if n := len(c.Members); n > 0 {
			what += fmt.Sprintf(" · %d %s", n, plural(n, "member", "members"))
		}
		thisRef.previewMsg.SetText(what)
	}
	wantsTopic := thisRef.topicListShown() || thisRef.starting
	if thisRef.topicField.Visible() != wantsTopic || thisRef.topicRow.Visible() != wantsTopic {
		thisRef.topicField.SetVisible(wantsTopic)
		thisRef.topicRow.SetVisible(wantsTopic)
		if !wantsTopic {
			thisRef.topicField.SetText("")
		}
	}
	chips := make([]widgets.Chip, len(thisRef.pending))
	for i, f := range thisRef.pending {
		chips[i] = widgets.Chip{Text: attach.Label(f), Icon: style.IconAttach, Tip: "Sent with the message; × takes it off"}
	}
	thisRef.chips.SetChips(chips)
	thisRef.chips.SetVisible(len(chips) > 0)
	thisRef.chipsRow.SetVisible(len(chips) > 0)
	placeholder := "Message #" + c.Name
	if c.Direct {
		placeholder = "Message " + thisRef.directName(c)
	}
	if t := thisRef.topicByID(thisRef.topic); t != nil {
		placeholder = "Reply in " + t.Title
	} else if wantsTopic {
		placeholder = "The topic's first message"
	}
	bridged := c.Bridge != ""
	thisRef.publicBar.SetVisible(bridged)
	thisRef.publicLine.SetVisible(bridged)
	if bridged {
		platform := platformName(c.Bridge)
		thisRef.publicBar.Segments[1] = "Public on " + platform
		if thisRef.isPublic(c) {
			thisRef.publicBar.Selected = 1
			thisRef.publicLine.Tone = widgets.ToneWarning
			thisRef.publicLine.SetText("Replying publicly on " + platform + ": everyone there sees it.")
			placeholder = "Public reply on " + platform
		} else {
			thisRef.publicBar.Selected = 0
			thisRef.publicLine.Tone = widgets.ToneMuted
			thisRef.publicLine.SetText("Internal note: the team sees it, " + platform + " does not.")
			placeholder = "Internal note"
		}
		thisRef.publicBar.Invalidate()
	}
	thisRef.composer.Placeholder = placeholder
	thisRef.composer.Invalidate()
	thisRef.composing.RequestLayout()
}

// --- sending

// send sends the composer's text (and the files attached) to the
// conversation open: its topic, a topic being started, the channel.
func (thisRef *GUI) send() {
	text := thisRef.composer.Text
	c := thisRef.current()
	if strings.TrimSpace(text) == "" && len(thisRef.pending) == 0 || c == nil {
		return
	}
	if !c.Member {
		thisRef.toast("Join #" + c.Name + " first (Ctrl+J).")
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
	case thisRef.topicField.Visible():
		title := strings.TrimSpace(thisRef.topicField.Text)
		if title == "" {
			thisRef.toast("Give the topic a title first.")
			thisRef.focus(thisRef.topicField)
			return
		}
		out.TopicTitle = title
		thisRef.starting = false
		thisRef.threadOf, thisRef.threadTopic, thisRef.threadMessages, thisRef.newTopic = "", "", nil, title
		for _, t := range thisRef.topics {
			if t.RootID == "" && strings.EqualFold(t.Title, title) {
				out.TopicTitle, out.TopicID = "", t.ID
				thisRef.threadTopic, thisRef.newTopic = t.ID, ""
			}
		}
		thisRef.topicField.SetText("")
		thisRef.showPanel(panelThread) // the topic opens on the right
	}
	thisRef.composer.SetText("")
	thisRef.pending = nil
	draft := clientapi.Draft{ChannelID: c.ID, TopicID: thisRef.topic}
	thisRef.draw()
	thisRef.transcript.End()
	go func() {
		if _, err := thisRef.client.Send(thisRef.ctx, out); err != nil {
			thisRef.post(func() { thisRef.toast("Not sent: " + reason(err)) })
			return
		}
		thisRef.client.SetDraft(thisRef.ctx, draft)
	}()
}

// sendThread sends the thread composer's text to the thread in the
// details panel: a reply, or the first reply that makes the thread.
func (thisRef *GUI) sendThread() {
	text := thisRef.threadComposer.Text
	c := thisRef.current()
	if strings.TrimSpace(text) == "" || c == nil || thisRef.threadOf == "" && thisRef.threadTopic == "" && thisRef.newTopic == "" {
		return
	}
	out := clientapi.Outgoing{ChannelID: c.ID, Text: text}
	switch {
	case thisRef.threadTopic != "":
		out.TopicID = thisRef.threadTopic
	case thisRef.threadOf != "":
		out.ThreadOf = thisRef.threadOf
	default:
		out.TopicTitle = thisRef.newTopic // the topic on its way
	}
	if c.Bridge != "" {
		public := thisRef.isPublic(c)
		out.Public = &public
	}
	thisRef.threadComposer.SetText("")
	thisRef.threadView.End()
	go func() {
		if _, err := thisRef.client.Send(thisRef.ctx, out); err != nil {
			thisRef.post(func() { thisRef.toast("Not sent: " + reason(err)) })
		}
	}()
}

func (thisRef *GUI) outbox(retry bool, ids ...string) {
	if len(ids) == 0 {
		for _, item := range thisRef.state.Outbox {
			if item.State == clientapi.Failed && item.Message.ChannelID == thisRef.channel {
				ids = append(ids, item.ClientMsgID)
			}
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

// newTopicDialog starts a topic in the channel open: the composer asks
// its title, its first message makes it.
func (thisRef *GUI) newTopicDialog() {
	c := thisRef.current()
	if c == nil || !c.Member || c.Direct {
		return
	}
	thisRef.saveDraft()
	thisRef.showView(viewChat)
	thisRef.topic, thisRef.newTopic = "", ""
	thisRef.starting = c.Topics != chatapi.TopicsRequired
	thisRef.composer.SetText("")
	thisRef.topicField.SetText("")
	thisRef.draw()
	thisRef.focus(thisRef.topicField)
}

// --- typing

// Typing is told who is typing: the line above the composer says it for
// the conversation open.
func (thisRef *GUI) Typing(list []chatapi.Typing) {
	thisRef.post(func() {
		thisRef.typing = list
		thisRef.drawTyping()
	})
}

func (thisRef *GUI) drawTyping() {
	text := live.TypingLine(thisRef.typing, thisRef.channel, thisRef.topic, func(id string) string { return nameOf(thisRef.handles[id]) })
	if text == thisRef.typingLine.Text {
		return
	}
	thisRef.typingLine.SetText(text)
	thisRef.typingLine.RequestLayout()
}

// typed tells the daemon the user is typing, every half of
// chatapi.TypingFor at most.
func (thisRef *GUI) typed(text string) {
	c := thisRef.current()
	if text == "" || c == nil || !c.Member || time.Since(thisRef.lastTyping) < chatapi.TypingFor/2 {
		return
	}
	thisRef.lastTyping = time.Now()
	typing := chatapi.Typing{ChannelID: c.ID, TopicID: thisRef.topic}
	go thisRef.client.Typing(thisRef.ctx, typing)
}

// Presence is told who is there: the direct conversations, the members and
// the user's own card show it.
func (thisRef *GUI) Presence(list []chatapi.Presence) {
	thisRef.post(func() {
		thisRef.presence = live.PresenceOf(list)
		thisRef.channelList.Invalidate()
		thisRef.drawMe()
		if thisRef.panel == panelMembers || thisRef.panel == panelAbout {
			thisRef.drawDetails()
		}
		if c := thisRef.current(); c != nil && c.Direct {
			thisRef.drawHeader()
		}
	})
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
	thisRef.drawComposer()
}

// others are a direct conversation's people besides the user.
func (thisRef *GUI) others(c *clientapi.Channel) []string {
	var ids []string
	for _, id := range c.Members {
		if id != thisRef.state.Me.ID {
			ids = append(ids, id)
		}
	}
	return ids
}

// directName is a direct conversation's name: its other people's names.
func (thisRef *GUI) directName(c *clientapi.Channel) string {
	var names []string
	for _, id := range thisRef.others(c) {
		names = append(names, nameOf(thisRef.handles[id]))
	}
	if len(names) == 0 {
		return nameOf(thisRef.state.Me) + " (you)"
	}
	return strings.Join(names, ", ")
}

// people are the org's people who sign in, by name, the user left out.
func (thisRef *GUI) people() []chatapi.User {
	var out []chatapi.User
	for _, user := range thisRef.state.Users {
		if user.ID != thisRef.state.Me.ID && !user.Deactivated && user.Role != chatapi.RoleContact {
			out = append(out, user)
		}
	}
	slices.SortFunc(out, func(a, b chatapi.User) int {
		return strings.Compare(strings.ToLower(nameOf(a)), strings.ToLower(nameOf(b)))
	})
	return out
}

// hasThread reports whether a message starts a thread.
func (thisRef *GUI) hasThread(id string) bool {
	return slices.ContainsFunc(thisRef.topics, func(t chatapi.Topic) bool { return t.RootID == id })
}
