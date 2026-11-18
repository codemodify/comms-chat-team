package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/live"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// The channel dialog (Alt+C): what the GUI's details panel holds, for the
// channel open (its About: name, purpose, notifications, group, threads or
// topics, read receipts, archived; members, files; leaving, joining,
// deleting it), the topic open (renamed, resolved or reopened, deleted),
// and the message selected in the messages (moved to a topic, its earlier
// texts). None of them has a key of its own.
func (thisRef *TUI) showChannel() {
	channel := thisRef.current()
	if channel == nil {
		return
	}
	c := *channel
	me := thisRef.state.Me
	var dialog *widgets.Dialog
	var rows []ui.Widget
	field := func(title string, input *widgets.Input) ui.Widget {
		label := widgets.NewLabel(title)
		label.SetWidth(ui.Cells(14))
		input.SetWidth(ui.Cells(48))
		return ui.Row(label, input)
	}
	choice := func(title string, input *widgets.ChoiceField) ui.Widget {
		label := widgets.NewLabel(title)
		label.SetWidth(ui.Cells(14))
		return ui.Row(label, input)
	}
	name, purpose := widgets.NewInput("name"), widgets.NewInput("what the channel is for")
	name.SetText(c.Name)
	purpose.SetText(c.Purpose)
	if !c.Direct {
		rows = append(rows, field("Name", name), field("Purpose", purpose))
	}
	levels := make([]string, len(live.Levels))
	for i, level := range live.Levels {
		levels[i] = level.Words
	}
	notify := widgets.NewChoiceField(levels...)
	notify.SetValue(live.LevelIndex(thisRef.state.Prefs.Level(c.ID)))
	rows = append(rows, widgets.NewLabel(""), choice("Notifications", notify))

	// More, as the GUI's About: the group, how conversations work, read
	// receipts (admins), archived.
	groupNames := []string{"No group"}
	groupAt := 0
	for i, g := range thisRef.state.Groups {
		groupNames = append(groupNames, g.Name)
		if g.ID == c.GroupID {
			groupAt = i + 1
		}
	}
	group := widgets.NewChoiceField(groupNames...)
	group.SetValue(groupAt)
	mode := widgets.NewChoiceField("Threads: messages flow, any can start a thread", "Topics: every message in a named topic")
	mode.SetValue(0)
	if c.Topics == chatapi.TopicsRequired {
		mode.SetValue(1)
	}
	receipts := widgets.NewCheckbox("Read receipts in this channel", !c.NoReceipts, nil)
	archived := widgets.NewCheckbox("Archived: kept, read-only", c.Archived, nil)
	more := !c.Direct && c.Member
	if more {
		rows = append(rows, widgets.NewLabel(""), choice("Group", group), choice("Conversations", mode))
		if me.Role.Admin() {
			rows = append(rows, receipts)
		}
	}
	if !c.Direct {
		rows = append(rows, archived)
	}
	if c.Bridge != "" {
		bridge := widgets.NewLabel("Bridged to " + platformName(c.Bridge) + ". Replies are internal notes unless sent publicly (Ctrl+P). Bridges are set up in Settings › Admin › Bridges.")
		bridge.SetWrap(true)
		bridge.SetTone(widgets.ToneMuted)
		rows = append(rows, bridge)
	}
	var members []string
	for _, id := range c.Members {
		members = append(members, thisRef.presenceMark(id)+" @"+thisRef.handles[id])
	}
	slices.Sort(members)
	list := widgets.NewLabel(fmt.Sprintf("Members (%d): %s", len(members), strings.Join(members, ", ")))
	list.SetWrap(true)
	rows = append(rows, widgets.NewLabel(""), list)

	buttonRow := func(title string, buttons []ui.Widget) {
		if len(buttons) == 0 {
			return
		}
		label := widgets.NewLabel(title)
		label.SetTone(widgets.ToneAccent)
		label.SetTruncate(widgets.TruncateEnd)
		row := ui.Row(buttons...)
		row.SetGap(1)
		rows = append(rows, widgets.NewLabel(""), label, row)
	}
	button := func(title string, run func()) ui.Widget {
		return widgets.NewButton(title, func() { dialog.Close(); run() })
	}

	// The channel.
	var actions []ui.Widget
	var bridgedNote *widgets.Label
	actions = append(actions, button("Members…", func() { thisRef.showMembers(c.ID) }))
	if c.Member && !c.Direct {
		actions = append(actions, button("Add members…", func() { thisRef.addMembers(c) }))
	}
	actions = append(actions, button("Files…", func() { thisRef.showFiles(c.ID) }))
	if c.Member && !c.Direct {
		actions = append(actions, button("Leave…", func() {
			thisRef.confirmAction("Leave #"+c.Name+"?", "You can join again (Ctrl+J).", "Leave", func() {
				thisRef.background(func(ctx context.Context) error { return thisRef.client.LeaveChannel(ctx, c.ID) }, "Not left", "You left #"+c.Name+".")
			})
		}))
	}
	if !c.Member && !c.Private {
		actions = append(actions, button("Join", thisRef.join))
	}
	if c.Member && !c.Direct && c.Name != "general" && (me.Role.Admin() || c.CreatedBy == me.ID) {
		if c.Bridge == "" {
			actions = append(actions, button("Delete channel…", func() {
				thisRef.deleteChannel(c.ID, c.Name, nil, func() {
					thisRef.channel = ""
					thisRef.openChannel(generalOr(thisRef.state))
				})
			}))
		} else {
			bridgedNote = widgets.NewLabel("A bridged channel is deleted once its bridge is removed (Settings › Admin › Bridges).")
			bridgedNote.SetWrap(true)
			bridgedNote.SetTone(widgets.ToneMuted)
		}
	}
	buttonRow("The channel", actions)
	if bridgedNote != nil {
		rows = append(rows, bridgedNote)
	}

	// The topic open: renamed, resolved or reopened, deleted.
	if topic := thisRef.topicByID(thisRef.topic); topic != nil && c.Member {
		t := *topic
		var topicActions []ui.Widget
		if t.RootID == "" {
			topicActions = append(topicActions, button("Rename topic…", func() { thisRef.renameTopic(t) }))
		}
		resolved := !t.Resolved
		words := "Resolve topic"
		if t.Resolved {
			words = "Reopen topic"
		}
		topicActions = append(topicActions, button(words, func() {
			thisRef.background(func(ctx context.Context) error {
				_, err := thisRef.client.UpdateTopic(ctx, chatapi.TopicUpdate{ID: t.ID, Resolved: &resolved})
				return err
			}, "Not changed", map[bool]string{true: "Resolved: ", false: "Reopened: "}[resolved]+t.Title)
		}))
		if t.RootID == "" && c.Bridge == "" && (me.Role.Admin() || t.CreatedBy == me.ID || c.CreatedBy == me.ID) {
			topicActions = append(topicActions, button("Delete topic…", func() { thisRef.deleteTopic(t) }))
		}
		buttonRow("The topic "+t.Title, topicActions)
	}

	// The message selected in the messages.
	if m, ok := thisRef.selectedMessage(); ok {
		var messageActions []ui.Widget
		whole := thisRef.topic == "" && thisRef.threadOf == "" && thisRef.newTopic == ""
		if c.Member && !c.Archived && whole && !c.Direct && c.Topics != chatapi.TopicsRequired && m.TopicID == "" {
			messageActions = append(messageActions, button("Move to topic…", func() { thisRef.moveToTopic(m) }))
		}
		if m.Edited != nil {
			messageActions = append(messageActions, button("Earlier texts…", func() { thisRef.editHistory(m.ID) }))
		}
		buttonRow("The message selected: "+excerptOf(m.Text), messageActions)
	}

	save := func() {
		update := chatapi.ChannelUpdate{ID: c.ID}
		changed := false
		if typed := strings.TrimPrefix(strings.TrimSpace(name.Text()), "#"); !c.Direct && typed != "" && typed != c.Name {
			update.Name, changed = &typed, true
		}
		if typed := strings.TrimSpace(purpose.Text()); !c.Direct && typed != c.Purpose {
			update.Purpose, changed = &typed, true
		}
		if on := archived.Checked(); !c.Direct && on != c.Archived {
			update.Archived, changed = &on, true
		}
		if more {
			if i := group.Index(); i != groupAt && i >= 0 {
				id := ""
				if i > 0 {
					id = thisRef.state.Groups[i-1].ID
				}
				update.GroupID, changed = &id, true
			}
			topics := chatapi.TopicsOptional
			if mode.Index() == 1 {
				topics = chatapi.TopicsRequired
			}
			if topics != c.Topics && (topics == chatapi.TopicsRequired || c.Topics == chatapi.TopicsRequired) {
				update.Topics, changed = &topics, true
			}
			if off := !receipts.Checked(); me.Role.Admin() && off != c.NoReceipts {
				update.NoReceipts, changed = &off, true
			}
		}
		level := live.Levels[max(notify.Index(), 0)].Level
		dialog.Close()
		client := thisRef.client
		thisRef.app.Go(func(ctx context.Context) {
			var err error
			if changed {
				_, err = client.UpdateChannel(ctx, update)
			}
			if err == nil && level != thisRef.state.Prefs.Level(c.ID) {
				err = client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: c.ID, Level: level})
			}
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Not saved: "+message(err), widgets.Failure)
				}
			})
		})
	}
	name.OnSubmit(func(string) { save() })
	purpose.OnSubmit(func(string) { save() })
	ok := widgets.NewButton("Save", save)
	ok.SetPrimary(true)
	content := ui.Column(rows...) // no gap: the sections are spaced by blank lines, so the dialog fits 24 rows more often
	title := "#" + c.Name
	if c.Direct {
		title = "@" + thisRef.directName(channel)
	}
	dialog = widgets.ShowDialog(thisRef.app, title, widgets.NewScrollView(content), widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	if c.Direct {
		notify.Focus()
	} else {
		name.Focus()
	}
}

// selectedMessage is the message selected in the messages pane, if any.
func (thisRef *TUI) selectedMessage() (chatapi.Message, bool) {
	id := thisRef.pane.Selected()
	if id == "" {
		return chatapi.Message{}, false
	}
	for _, m := range thisRef.messages {
		if m.ID == id && !m.Deleted {
			return m, true
		}
	}
	return chatapi.Message{}, false
}

// addMembers asks for handles, and adds them to the channel.
func (thisRef *TUI) addMembers(c clientapi.Channel) {
	thisRef.askLine("Add to #"+c.Name, "@handle, @handle", "", func(typed string) {
		ids, unknown := thisRef.handlesToIDs(typed)
		if len(unknown) > 0 {
			widgets.Notify(thisRef.app, "No one is "+strings.Join(unknown, ", "), widgets.Failure)
			return
		}
		thisRef.background(func(ctx context.Context) error {
			return thisRef.client.AddMembers(ctx, chatapi.Members{ChannelID: c.ID, UserIDs: ids})
		}, "Not added", fmt.Sprintf("Added %d to #%s.", len(ids), c.Name))
	})
}

// handlesToIDs reads "@ana, bob" as the people's IDs; the handles nobody
// has are given back.
func (thisRef *TUI) handlesToIDs(typed string) (ids, unknown []string) {
	for _, handle := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' }) {
		handle = strings.TrimPrefix(handle, "@")
		found := ""
		for id, h := range thisRef.handles {
			if strings.EqualFold(h, handle) {
				found = id
			}
		}
		if found == "" {
			unknown = append(unknown, "@"+handle)
			continue
		}
		if !slices.Contains(ids, found) {
			ids = append(ids, found)
		}
	}
	return ids, unknown
}

// showMembers lists the channel's members, the connected first: Message
// opens a direct conversation; Remove (the channel's creator, admins)
// takes one out, once asked.
func (thisRef *TUI) showMembers(channelID string) {
	c := channelIn(thisRef.state, channelID)
	if c == nil {
		return
	}
	me := thisRef.state.Me
	order := map[chatapi.PresenceState]int{chatapi.PresenceOnline: 0, chatapi.PresenceBusy: 1, chatapi.PresenceAway: 2}
	rank := func(id string) int {
		if r, ok := order[thisRef.presence[id]]; ok {
			return r
		}
		return 3
	}
	people := slices.Clone(c.Members)
	slices.SortStableFunc(people, func(a, b string) int {
		if rank(a) != rank(b) {
			return rank(a) - rank(b)
		}
		return strings.Compare(strings.ToLower(thisRef.handles[a]), strings.ToLower(thisRef.handles[b]))
	})
	var dialog *widgets.Dialog
	var rows []adminRow
	for _, id := range people {
		user := userIn(thisRef.state, id)
		text := thisRef.presenceMark(id) + " " + nameOrHandle(user) + " @" + user.Handle + " · " + live.Words(thisRef.presence[id])
		if role := roleWords(user.Role); role != "" {
			text += " · " + role
		}
		if id == me.ID {
			text += " (you)"
		}
		var buttons []*widgets.Button
		if id != me.ID {
			buttons = append(buttons, widgets.NewButton("Message", func() {
				dialog.Close()
				thisRef.openDirect([]string{id})
			}))
			if !c.Direct && (me.Role.Admin() || c.CreatedBy == me.ID) {
				buttons = append(buttons, widgets.NewButton("Remove…", func() {
					dialog.Close()
					thisRef.confirmAction("Remove "+nameOrHandle(user)+" from #"+c.Name+"?", "They can be added again.", "Remove", func() {
						thisRef.background(func(ctx context.Context) error {
							return thisRef.client.RemoveMembers(ctx, chatapi.Members{ChannelID: c.ID, UserIDs: []string{id}})
						}, "Not removed", nameOrHandle(user)+" is out of #"+c.Name+".")
					})
				}))
			}
		}
		rows = append(rows, adminRow{text, buttons})
	}
	dialog = thisRef.listDialog(fmt.Sprintf("Members · %d", len(people)), "", rows, "No members.", "Back to the channel", thisRef.showChannel)
}

// showFiles lists the channel's files, newest first; Save puts one in
// Downloads.
func (thisRef *TUI) showFiles(channelID string) {
	reading(thisRef, "Files", func(ctx context.Context) (chatapi.FilesPage, error) {
		return thisRef.client.ChannelFiles(ctx, chatapi.FilesQuery{ChannelID: channelID, Limit: 200})
	}, func(page chatapi.FilesPage) {
		var rows []adminRow
		for _, f := range page.Files {
			file := f.File
			text := attach.Label(file) + " · @" + thisRef.handles[f.AuthorID] + " · " + timeWords(file.Created)
			rows = append(rows, adminRow{text, []*widgets.Button{widgets.NewButton("Save", func() { thisRef.saveFile(file) })}})
		}
		thisRef.listDialog("Files", "Newest first. Save puts one in Downloads.", rows, "No files in this channel yet.", "Back to the channel", thisRef.showChannel)
	})
}

// saveFile saves a file to Downloads.
func (thisRef *TUI) saveFile(file chatapi.File) {
	thisRef.app.Go(func(ctx context.Context) {
		path, err := attach.Save(ctx, thisRef.client, file, attach.Downloads())
		thisRef.app.Do(func() {
			if err != nil {
				widgets.Notify(thisRef.app, "Not saved: "+message(err), widgets.Failure)
				return
			}
			widgets.Notify(thisRef.app, "Saved "+path, widgets.Success)
		})
	})
}

// renameTopic asks a topic's new title.
func (thisRef *TUI) renameTopic(t chatapi.Topic) {
	thisRef.askLine("Rename the topic", "the topic's title", t.Title, func(title string) {
		if title == t.Title {
			return
		}
		thisRef.background(func(ctx context.Context) error {
			_, err := thisRef.client.UpdateTopic(ctx, chatapi.TopicUpdate{ID: t.ID, Title: &title})
			return err
		}, "Not renamed", "")
	})
}

// deleteTopic deletes a topic and its messages for everyone, once asked.
func (thisRef *TUI) deleteTopic(t chatapi.Topic) {
	thisRef.confirmAction("Delete “"+t.Title+"”?", fmt.Sprintf("Its %d %s and their files go from the server for everyone; it can't be undone.", t.Replies, plural(t.Replies, "message", "messages")), "Delete", func() {
		thisRef.background(func(ctx context.Context) error {
			err := thisRef.client.DeleteTopic(ctx, t.ID)
			if err == nil {
				thisRef.app.Do(func() {
					if thisRef.topic == t.ID {
						thisRef.openTopic("")
					}
				})
			}
			return err
		}, "Not deleted", "“"+t.Title+"” is deleted.")
	})
}

// moveToTopic asks where a message and its thread go as a topic, as the
// GUI's: a channel that keeps every message in a topic (or a new one,
// named), and the topic's title, proposed from the message.
func (thisRef *TUI) moveToTopic(m chatapi.Message) {
	var names, ids []string
	for _, c := range thisRef.state.Channels {
		if c.Member && !c.Direct && !c.Archived && c.Topics == chatapi.TopicsRequired {
			names, ids = append(names, "#"+c.Name), append(ids, c.ID)
		}
	}
	names = append(names, "A new channel…")
	target := widgets.NewChoiceField(names...)
	target.SetValue(0)
	newName := widgets.NewInput("the new channel's name")
	newName.SetWidth(ui.Cells(40))
	title := widgets.NewInput("the topic's title")
	title.SetWidth(ui.Cells(52))
	title.SetText(topicTitleFrom(m.Text))
	replies := 0
	for _, t := range thisRef.topics {
		if t.RootID == m.ID {
			replies = t.Replies
		}
	}
	what := "The message moves"
	if replies > 0 {
		what = fmt.Sprintf("The message and its %d %s move", replies, plural(replies, "reply", "replies"))
	}
	note := widgets.NewLabel(what + " out of #" + nameOf(thisRef.state, m.ChannelID) + " into a topic of the channel chosen, which keeps every message in a topic. A new channel's name is used when “A new channel…” is chosen.")
	note.SetWrap(true)
	note.SetWidth(ui.Cells(64))
	note.SetTone(widgets.ToneMuted)
	var dialog *widgets.Dialog
	move := func() {
		topic := strings.TrimSpace(title.Text())
		if topic == "" {
			title.Focus()
			return
		}
		channelID, channel := "", ""
		if i := target.Index(); i >= 0 && i < len(ids) {
			channelID = ids[i]
		} else if channel = channelSlug(newName.Text()); channel == "" {
			newName.Focus()
			return
		}
		dialog.Close()
		move := chatapi.TopicMove{ChannelID: m.ChannelID, MessageID: m.ID, TargetID: channelID, Title: topic}
		if channelID == "" {
			move.NewChannel = &chatapi.NewChannel{Name: channel, Topics: chatapi.TopicsRequired}
		}
		thisRef.app.Go(func(ctx context.Context) {
			made, err := thisRef.client.MoveToTopic(ctx, move)
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Not moved: "+message(err), widgets.Failure)
					return
				}
				where := channel
				if where == "" {
					where = nameOf(thisRef.state, made.ChannelID)
				}
				thisRef.openChannel(made.ChannelID)
				thisRef.openTopic(made.ID)
				widgets.Notify(thisRef.app, "Moved to #"+where+" › "+made.Title+".", widgets.Success)
			})
		})
	}
	title.OnSubmit(func(string) { move() })
	newName.OnSubmit(func(string) { move() })
	label := func(text string, w ui.Widget) ui.Widget {
		l := widgets.NewLabel(text)
		l.SetWidth(ui.Cells(16))
		return ui.Row(l, w)
	}
	content := ui.Column(label("To the channel", target), label("New channel", newName), label("As the topic", title), note)
	content.SetGap(1)
	ok := widgets.NewButton("Move", move)
	ok.SetPrimary(true)
	dialog = widgets.ShowDialog(thisRef.app, "Move to a topic", content, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	target.Focus()
}

// editHistory shows a message's earlier texts, newest first.
func (thisRef *TUI) editHistory(id string) {
	reading(thisRef, "Edit history", func(ctx context.Context) ([]chatapi.Revision, error) {
		return thisRef.client.EditHistory(ctx, id)
	}, func(revisions []chatapi.Revision) {
		var lines []ui.Widget
		for i := len(revisions) - 1; i >= 0; i-- {
			r := revisions[i]
			when := widgets.NewLabel("Until " + r.Replaced.Local().Format("Jan 2, 15:04"))
			when.SetTone(widgets.ToneMuted)
			text := widgets.NewLabel(r.Text)
			text.SetWrap(true)
			text.SetWidth(ui.Cells(64))
			lines = append(lines, when, text)
		}
		if len(revisions) == 0 {
			lines = append(lines, widgets.NewLabel("No earlier text kept."))
		}
		content := ui.Column(lines...)
		var dialog *widgets.Dialog
		done := widgets.NewButton("Close", func() { dialog.Close() })
		done.SetPrimary(true)
		dialog = widgets.ShowDialog(thisRef.app, "Earlier texts", widgets.NewScrollView(content), done)
		done.Focus()
	})
}

// channelSlug is a channel's name as typed made one, as the GUI's: lower
// case, words joined by dashes ("Customer Feedback" -> "customer-feedback").
func channelSlug(typed string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimPrefix(strings.TrimSpace(typed), "#")) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		default:
			dash = true
		}
	}
	return b.String()
}

// topicTitleFrom proposes a topic's title from a message, as the GUI's: its
// first line, its Markdown marks left out, short.
func topicTitleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.Trim(strings.NewReplacer("**", "", "__", "", "`", "", "~~", "", "> ", "").Replace(line), " #*_-")
	if runes := []rune(line); len(runes) > 60 {
		line = strings.TrimSpace(string(runes[:59])) + "…"
	}
	return line
}

// platformName is a connector's platform, as people call it.
func platformName(connector string) string {
	name := strings.TrimPrefix(connector, "bridge-")
	switch name {
	case "mastodon":
		return "Mastodon"
	case "bluesky":
		return "Bluesky"
	case "feed":
		return "a web feed"
	}
	return name
}

// roleWords is the badge a role gets in a list of people; members get none.
func roleWords(role chatapi.Role) string {
	switch role {
	case chatapi.RoleOwner:
		return "Owner"
	case chatapi.RoleAdmin:
		return "Admin"
	case chatapi.RoleGuest:
		return "Guest"
	case chatapi.RoleBot:
		return "Bot"
	}
	return ""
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

func channelIn(state clientapi.State, id string) *clientapi.Channel {
	for i := range state.Channels {
		if state.Channels[i].ID == id {
			return &state.Channels[i]
		}
	}
	return nil
}

func userIn(state clientapi.State, id string) chatapi.User {
	for _, u := range state.Users {
		if u.ID == id {
			return u
		}
	}
	return chatapi.User{ID: id}
}

func nameOrHandle(u chatapi.User) string {
	if u.Name != "" {
		return u.Name
	}
	return "@" + u.Handle
}

// generalOr is #general's ID, else the first channel's: where the UI goes
// after the channel open is deleted.
func generalOr(state clientapi.State) string {
	for _, c := range state.Channels {
		if c.Name == "general" && !c.Direct {
			return c.ID
		}
	}
	return firstChannel(state)
}
