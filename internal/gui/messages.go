package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui-widgets/emoji/picker"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// What is done to a message: from its hover bar, its links (a reaction's
// chip, "(edited)", "3 replies", a file, Retry and Discard) and the keys
// that act on the message selected.

// quickReactions are the hover bar's reactions (the owner, 2026-11-15).
var quickReactions = []string{"👍", "👀", "✅", "🔥"}

// barActions are the buttons of a message's hover bar (goframework's
// Transcript.Actions, R269, the emoji drawn by RowAction.Text, R280): only
// what applies to it. view is the transcript it is in; the thread panel's
// has no reply.
func (thisRef *GUI) barActions(view *transcript, id string) []widgets.RowAction {
	m, ok := thisRef.seen[id]
	if !ok || m.Deleted {
		return nil
	}
	thread := view != thisRef.transcript
	at := func() paint2d.Rect { return thisRef.entryAnchor(view, id) }
	me := thisRef.state.Me
	c := thisRef.current()
	member := c != nil && c.Member && !c.Archived
	names := map[string]string{"👍": "thumbs up", "👀": "eyes", "✅": "check mark", "🔥": "fire"}
	var out []widgets.RowAction
	if member {
		for _, emoji := range quickReactions {
			out = append(out, widgets.RowAction{Text: emoji, Tip: "React with " + names[emoji], OnClick: func() { thisRef.react(id, emoji) }})
		}
		out = append(out, widgets.RowAction{Icon: style.IconEmoji, Tip: "More reactions… (Ctrl+Shift+R)", OnClick: func() {
			thisRef.emojiPicker(at(), func(emoji string) { thisRef.react(id, emoji) })
		}})
	}
	if t := thisRef.topicByID(m.TopicID); !thread && (m.TopicID == "" || t != nil && t.RootID == id) && c != nil && c.Topics != chatapi.TopicsRequired {
		out = append(out, widgets.RowAction{Icon: style.IconReply, Tip: "Reply in thread (Ctrl+R)", OnClick: func() { thisRef.openThread(id) }})
	}
	if m.AuthorID == me.ID && member {
		out = append(out, widgets.RowAction{Icon: style.IconPen, Tip: "Edit (Ctrl+Shift+E)", OnClick: func() { thisRef.editMessage(id) }})
	}
	if member && !thread && c.Topics != chatapi.TopicsRequired && !c.Direct && m.TopicID == "" {
		out = append(out, widgets.RowAction{Icon: style.IconForward, Tip: "Move to topic…: the message and its thread", OnClick: func() { thisRef.moveToTopic(id) }})
	}
	if (m.AuthorID == me.ID || me.Role.Admin()) && member {
		out = append(out, widgets.RowAction{Icon: style.IconTrash, Tip: "Delete (Ctrl+Shift+D)", OnClick: func() { thisRef.confirmDelete(id, at()) }})
	}
	if len(m.Files) > 0 {
		out = append(out, widgets.RowAction{Icon: style.IconDownload, Tip: "Save its files to Downloads (Ctrl+Shift+S)", OnClick: func() { thisRef.saveFiles(id) }})
	}
	if m.AwaitingApproval && member {
		out = append(out, widgets.RowAction{Icon: style.IconCheck, Tip: "Approve: send it publicly (Ctrl+Shift+A)", OnClick: func() { thisRef.confirmApprove(id, at()) }})
	}
	return out
}

// act is a key's action on the message selected (or under the pointer).
func (thisRef *GUI) act(action string) {
	view := thisRef.transcript
	if thisRef.panel == panelThread && thisRef.threadView.selectedID() != "" {
		view = thisRef.threadView
	}
	id := view.target()
	if _, ok := thisRef.seen[id]; !ok {
		thisRef.toast("Select a message first: click it, or Up and Down in the messages.")
		return
	}
	anchor := thisRef.entryAnchor(view, id)
	switch action {
	case "thumbsup":
		thisRef.react(id, "👍")
	case "react":
		thisRef.emojiPicker(anchor, func(emoji string) { thisRef.react(id, emoji) })
	case "edit":
		thisRef.editMessage(id)
	case "delete":
		thisRef.confirmDelete(id, anchor)
	case "save":
		thisRef.saveFiles(id)
	case "approve":
		thisRef.confirmApprove(id, anchor)
	case "reply":
		thisRef.openThread(id)
	}
}

// entryAnchor is where a message is drawn, in window coordinates.
func (thisRef *GUI) entryAnchor(view *transcript, id string) paint2d.Rect {
	o := widget.DeviceOrigin(view)
	box, ok := view.boxes[id]
	if !ok {
		b := view.LocalBounds()
		return paint2d.XYWH(o.X, o.Y+b.Dy()-1, b.Dx(), 1)
	}
	return paint2d.XYWH(o.X+box.Min.X, o.Y+box.Min.Y, view.LocalBounds().Dx()-box.Min.X, box.Dy())
}

// followLink does what a link of the transcript stands for: a reaction's
// chip toggles it, "(edited)" shows the earlier texts, "3 replies" opens
// the thread, a file is saved, Retry and Discard act on a message not sent;
// anything else is an address, opened.
func (thisRef *GUI) followLink(link string) {
	kind, rest, _ := strings.Cut(link, ":")
	switch kind {
	case "react":
		id, emoji, _ := strings.Cut(rest, ":")
		thisRef.react(id, emoji)
	case "history":
		thisRef.editHistory(rest)
	case "thread":
		thisRef.openThread(rest)
	case "file":
		id, file, _ := strings.Cut(rest, ":")
		thisRef.saveFiles(id, file)
	case "retry":
		thisRef.outbox(true, rest)
	case "discard":
		thisRef.outbox(false, rest)
	case "approve":
		thisRef.confirmApprove(rest, thisRef.entryAnchor(thisRef.transcript, rest))
	default:
		thisRef.openLink(link)
	}
}

// chipClicked toggles the reaction of a chip, or opens the picker for +.
func (thisRef *GUI) chipClicked(id, emoji string, anchor paint2d.Rect) {
	if emoji == "" {
		thisRef.emojiPicker(anchor, func(emoji string) { thisRef.react(id, emoji) })
		return
	}
	thisRef.react(id, emoji)
}

// linkTip says what a link does, as its tooltip.
func (thisRef *GUI) linkTip(link string) string {
	kind, rest, _ := strings.Cut(link, ":")
	switch kind {
	case "react":
		id, emoji, _ := strings.Cut(rest, ":")
		m := thisRef.seen[id]
		for _, r := range m.Reactions {
			if r.Emoji != emoji {
				continue
			}
			var who []string
			mine := false
			for _, user := range r.Users {
				if user == thisRef.state.Me.ID {
					mine = true
					continue
				}
				who = append(who, nameOf(thisRef.handles[user]))
			}
			if mine {
				who = append(who, "you")
			}
			text := strings.Join(who, ", ") + " reacted with " + emoji
			if mine {
				return text + " · click to take yours back"
			}
			return text + " · click to add yours"
		}
		return "React with " + emoji
	case "history":
		return "Edited: click for the earlier texts"
	case "thread":
		return "Open the thread"
	case "file":
		return "Save to Downloads"
	case "retry":
		return "Send it again (Alt+R)"
	case "discard":
		return "Drop it (Escape twice)"
	case "approve":
		return "Send the agent's message publicly"
	}
	return link
}

func (thisRef *GUI) react(id, emoji string) {
	m, ok := thisRef.seen[id]
	if !ok {
		return
	}
	remove := false
	for _, r := range m.Reactions {
		if r.Emoji == emoji && slices.Contains(r.Users, thisRef.state.Me.ID) {
			remove = true
		}
	}
	go func() {
		if _, err := thisRef.client.React(thisRef.ctx, chatapi.Reaction{MessageID: id, Emoji: emoji, Remove: remove}); err != nil {
			thisRef.post(func() { thisRef.toast("No reaction: " + reason(err)) })
		}
	}()
}

// emojiPicker shows goframework's emoji picker (R271) at anchor: search,
// recently used (the quick reactions first, until the user has their own),
// the groups, a skin tone; the one picked goes to then.
func (thisRef *GUI) emojiPicker(anchor paint2d.Rect, then func(string)) {
	widget.DismissPopup(thisRef.root)
	p := picker.New(func(emoji string) {
		thisRef.noteRecent(emoji)
		then(emoji)
	})
	recent := thisRef.recentEmoji
	if len(recent) == 0 {
		recent = quickReactions
	}
	p.SetRecent(recent)
	p.ShowAt(thisRef.root, anchor)
}

// noteRecent keeps an emoji at the front of the recently used (this run).
func (thisRef *GUI) noteRecent(emoji string) {
	recent := []string{emoji}
	for _, e := range thisRef.recentEmoji {
		if e != emoji && len(recent) < 24 {
			recent = append(recent, e)
		}
	}
	thisRef.recentEmoji = recent
}

func (thisRef *GUI) insertEmoji(emoji string) {
	thisRef.composer.SetText(thisRef.composer.Text + emoji)
	thisRef.composer.RequestFocus()
}

// editMessage edits a message of the user's in place: an editor over it,
// Shift+Enter saves, Escape leaves it as it was.
func (thisRef *GUI) editMessage(id string) {
	m, ok := thisRef.seen[id]
	if !ok {
		return
	}
	if m.AuthorID != thisRef.state.Me.ID {
		thisRef.toast("Only your own messages can be edited.")
		return
	}
	view := thisRef.transcript
	if _, drawn := view.boxes[id]; !drawn && thisRef.threadView != nil {
		view = thisRef.threadView
	}
	anchor := thisRef.entryAnchor(view, id)
	var p *popover
	editor := newComposerArea("The message's text", nil)
	editor.SetAccessibleName("Edit message")
	editor.TextArea.SetText(m.Text)
	save := func() {
		text := strings.TrimSpace(editor.Text)
		p.close()
		if text == "" || text == m.Text {
			return
		}
		go func() {
			if _, err := thisRef.client.Edit(thisRef.ctx, chatapi.MessageEdit{ID: id, Text: text}); err != nil {
				thisRef.post(func() { thisRef.toast("Not edited: " + reason(err)) })
			}
		}()
	}
	editor.send = save
	hint := widgets.NewLabel("Shift+Enter saves · Escape cancels")
	hint.Tone, hint.Scale = widgets.ToneMuted, 0.9
	saveButton := widgets.NewButton("Save", save)
	saveButton.Primary = true
	foot := widgets.NewRow().WithGap(8).WithAlign(layout.AlignCenter)
	foot.AddFlex(hint, 1)
	foot.Add(widgets.NewButton("Cancel", func() { p.close() }))
	foot.Add(saveButton)
	width := max(360, min(anchor.Dx()/style.LookScale(thisRef.root.Look())-40, 760))
	body := widgets.NewWidthBox(width, widgets.NewColumn(editor, foot).WithGap(8))
	p = thisRef.showPopover(paint2d.XYWH(anchor.Min.X, anchor.Min.Y-1, anchor.Dx(), 1), body, editor)
}

// confirmDelete asks, beside what was pressed, before a message goes for
// everyone.
func (thisRef *GUI) confirmDelete(id string, anchor paint2d.Rect) {
	m, ok := thisRef.seen[id]
	if !ok {
		return
	}
	me := thisRef.state.Me
	if m.AuthorID != me.ID && !me.Role.Admin() {
		thisRef.toast("Only your own messages can be deleted.")
		return
	}
	thisRef.confirm(anchor, "Delete for everyone?", "“"+excerptOf(m.Text)+"” goes, its reactions too.", "Delete", func() {
		go func() {
			if err := thisRef.client.Delete(thisRef.ctx, id); err != nil {
				thisRef.post(func() { thisRef.toast("Not deleted: " + reason(err)) })
			}
		}()
	})
}

func (thisRef *GUI) confirmApprove(id string, anchor paint2d.Rect) {
	m, ok := thisRef.seen[id]
	if !ok || !m.AwaitingApproval {
		thisRef.toast("The message awaits no approval.")
		return
	}
	where := "the platform"
	if c := thisRef.current(); c != nil && c.Bridge != "" {
		where = platformName(c.Bridge)
	}
	thisRef.confirm(anchor, "Send publicly to "+where+"?", "“"+excerptOf(m.Text)+"”: an agent wrote it; everyone there sees it.", "Approve", func() {
		go func() {
			if _, err := thisRef.client.Approve(thisRef.ctx, id); err != nil {
				thisRef.post(func() { thisRef.toast("Not approved: " + reason(err)) })
			}
		}()
	})
}

// confirm is a question in a popover beside anchor, with Cancel and the
// action. Every one asks before something is lost or can't be taken back,
// so Cancel is the default (R211, the owner 2026-11-20): the focus and its
// ring on it as it opens, and Return there does nothing. The action keeps
// its accent (the owner's answer, 2026-11-20): drawn as the main action,
// not the default.
func (thisRef *GUI) confirm(anchor paint2d.Rect, question, detail, action string, then func()) {
	var p *popover
	title := widgets.NewLabel(question)
	title.Bold = true
	text := widgets.NewLabel(detail)
	text.Wrap, text.Tone = true, widgets.ToneMuted
	cancel := widgets.NewButton("Cancel", func() { p.close() })
	cancel.SetDefault(true)
	do := widgets.NewButton(action, func() { p.close(); then() })
	do.Primary = true
	do.SetDefault(false)
	buttons := widgets.NewRow().WithGap(8).WithJustify(layout.JustifyEnd)
	buttons.Add(cancel)
	buttons.Add(do)
	body := widgets.NewWidthBox(300, widgets.NewColumn(title, text, buttons).WithGap(8))
	p = thisRef.showPopover(anchor, body, cancel) // Cancel the popover's InitialFocus: its ring shows (R346, R350)
}

// editHistory shows a message's earlier texts, newest first.
func (thisRef *GUI) editHistory(id string) {
	anchor := thisRef.entryAnchor(thisRef.transcript, id)
	go func() {
		revisions, err := thisRef.client.EditHistory(thisRef.ctx, id)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Edit history: " + reason(err))
				return
			}
			title := widgets.NewLabel("Earlier texts")
			title.Bold = true
			body := widgets.NewColumn(title).WithGap(8)
			for i := len(revisions) - 1; i >= 0; i-- {
				r := revisions[i]
				when := widgets.NewLabel("Until " + r.Replaced.Local().Format("Jan 2, 15:04"))
				when.Tone, when.Scale = widgets.ToneMuted, 0.88
				text := widgets.NewLabel(r.Text)
				text.Wrap = true
				body.Add(widgets.NewColumn(when, text).WithGap(2))
			}
			if len(revisions) == 0 {
				body.Add(widgets.NewLabel("No earlier text kept."))
			}
			thisRef.showPopover(anchor, widgets.NewWidthBox(380, body), nil)
		})
	}()
}

// saveFiles saves a message's files (or the one named) to Downloads.
func (thisRef *GUI) saveFiles(id string, only ...string) {
	m, ok := thisRef.seen[id]
	if !ok || len(m.Files) == 0 {
		thisRef.toast("The message has no files.")
		return
	}
	var files []chatapi.File
	for _, f := range m.Files {
		if len(only) == 0 || slices.Contains(only, f.ID) {
			files = append(files, f)
		}
	}
	go func() {
		for _, f := range files {
			path, err := attach.Save(thisRef.ctx, thisRef.client, f, attach.Downloads())
			thisRef.post(func() {
				if err != nil {
					thisRef.toast("Not saved: " + reason(err))
					return
				}
				thisRef.told("Saved " + path)
			})
		}
	}()
}

// editLast edits the user's last message in the conversation open (Up in
// an empty composer).
func (thisRef *GUI) editLast() bool {
	for i := len(thisRef.messages) - 1; i >= 0; i-- {
		m := thisRef.messages[i]
		if t := thisRef.topicByID(m.TopicID); thisRef.whole() && t != nil && t.RootID != "" {
			continue
		}
		if m.AuthorID == thisRef.state.Me.ID && !m.Deleted {
			thisRef.editMessage(m.ID)
			return true
		}
	}
	return false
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
	if c == nil || !c.Member {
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
			if id != thisRef.channel {
				return
			}
			thisRef.pending = append(thisRef.pending, f)
			thisRef.drawComposer()
			thisRef.composer.RequestFocus()
		})
	}()
}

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

// --- the topic open

func (thisRef *GUI) toggleResolved() {
	t := thisRef.topicByID(thisRef.threadTopic)
	if t == nil {
		return
	}
	resolved := !t.Resolved
	id := t.ID
	said := "Resolved."
	if !resolved {
		said = "Reopened."
	}
	thisRef.background(func(ctx context.Context) error {
		_, err := thisRef.client.UpdateTopic(ctx, chatapi.TopicUpdate{ID: id, Resolved: &resolved})
		return err
	}, "Not changed", said)
}

// renameTopic edits the topic's title in place, over the header.
func (thisRef *GUI) renameTopic() {
	t := thisRef.topicByID(thisRef.threadTopic)
	if t == nil {
		return
	}
	id := t.ID
	thisRef.editInPlace(anchorOf(thisRef.detailsTitle), "Topic", t.Title, func(title string) {
		thisRef.background(func(ctx context.Context) error {
			_, err := thisRef.client.UpdateTopic(ctx, chatapi.TopicUpdate{ID: id, Title: &title})
			return err
		}, "Not renamed", "")
	})
}

// editInPlace is a field over anchor holding text: Return keeps what is
// typed (when it changed), Escape leaves it.
func (thisRef *GUI) editInPlace(anchor paint2d.Rect, name, text string, then func(string)) {
	var p *popover
	field := widgets.NewTextField(text, name, nil)
	field.SetAccessibleName(name)
	field.OnSubmit = func(typed string) {
		typed = strings.TrimSpace(typed)
		p.close()
		if typed != "" && typed != text {
			then(typed)
		}
	}
	hint := widgets.NewLabel("Enter keeps it · Escape cancels")
	hint.Tone, hint.Scale = widgets.ToneMuted, 0.88
	p = thisRef.showPopover(paint2d.XYWH(anchor.Min.X, anchor.Min.Y-1, anchor.Dx(), 1), widgets.NewWidthBox(360, widgets.NewColumn(field, hint).WithGap(6)), field)
}

func (thisRef *GUI) join() {
	c := thisRef.current()
	if c == nil || c.Member {
		return
	}
	id, name := c.ID, c.Name
	thisRef.background(func(ctx context.Context) error { return thisRef.client.JoinChannel(ctx, id) }, "Not joined", "You joined #"+name+".")
}

func (thisRef *GUI) setArchived(archived bool) {
	c := thisRef.current()
	if c == nil || c.Direct {
		return
	}
	id, name := c.ID, c.Name
	said := "#" + name + " is archived: read-only."
	if !archived {
		said = "#" + name + " is back."
	}
	thisRef.background(func(ctx context.Context) error {
		_, err := thisRef.client.UpdateChannel(ctx, chatapi.ChannelUpdate{ID: id, Archived: &archived})
		return err
	}, "Not changed", said)
}

// timeWords is when, for a list: "14:02" today, "Mon 14:02" this week, a
// date else.
func timeWords(at time.Time) string {
	at = at.Local()
	now := time.Now()
	switch {
	case at.YearDay() == now.YearDay() && at.Year() == now.Year():
		return at.Format("15:04")
	case now.Sub(at) < 6*24*time.Hour:
		return at.Format("Mon 15:04")
	}
	return at.Format("Jan 2")
}

var _ = fmt.Sprint

// moveToTopic asks where a message and its thread go as a topic: a channel
// that keeps every message in a topic (or a new one, named), and the
// topic's title, proposed from the message.
func (thisRef *GUI) moveToTopic(id string) {
	m, ok := thisRef.seen[id]
	if !ok {
		return
	}
	var names, ids []string
	for _, c := range thisRef.state.Channels {
		if c.Member && !c.Direct && !c.Archived && c.Topics == chatapi.TopicsRequired {
			names, ids = append(names, "#"+c.Name), append(ids, c.ID)
		}
	}
	names = append(names, "A new channel…")
	target := widgets.NewComboBox(names, 0, nil)
	target.SetAccessibleName("Move to")
	newName := widgets.NewTextField("", "the new channel's name", nil)
	newName.SetAccessibleName("New channel")
	newName.SetVisible(len(ids) == 0)
	target.OnChange = func(i int) { newName.SetVisible(i == len(ids)); newName.RequestLayout() }
	title := widgets.NewTextField(topicTitleFrom(m.Text), "the topic's title", nil)
	title.SetAccessibleName("Topic title")
	replies := 0
	for _, t := range thisRef.topics {
		if t.RootID == id {
			replies = t.Replies
		}
	}
	what := "The message moves"
	if replies > 0 {
		what = fmt.Sprintf("The message and its %d %s move", replies, plural(replies, "reply", "replies"))
	}
	note := muted(what + " out of #" + channelName(thisRef.state, m.ChannelID) + " into a topic of the channel chosen, which keeps every message in a topic.")
	move := func() {
		topic := strings.TrimSpace(title.Text)
		if topic == "" {
			thisRef.focus(title)
			return
		}
		channelID, name := "", ""
		if i := target.Selected; i >= 0 && i < len(ids) {
			channelID = ids[i]
		} else if name = channelSlug(newName.Text); name == "" {
			thisRef.focus(newName)
			return
		}
		thisRef.close()
		thisRef.runMove(id, channelID, name, topic)
	}
	title.OnSubmit = func(string) { move() }
	ok2 := widgets.NewButton("Move", move)
	ok2.Primary = true
	body := widgets.NewColumn(labelled("To the channel", widgets.NewColumn(target, newName).WithGap(6)), labelled("As the topic", title), note).WithGap(12)
	thisRef.dialog("Move to a topic", widgets.NewWidthBox(440, body), title, widgets.NewButton("Cancel", thisRef.close), ok2)
}

// topicTitleFrom proposes a topic's title from a message: its first line,
// its Markdown marks left out, short.
func topicTitleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.Trim(strings.NewReplacer("**", "", "__", "", "`", "", "~~", "", "> ", "").Replace(line), " #*_-")
	if runes := []rune(line); len(runes) > 60 {
		line = strings.TrimSpace(string(runes[:59])) + "…"
	}
	return line
}
