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
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// The details panel, on the right and closed by default: a message's thread
// with its own composer, the channel's threads, its members, its files, and
// About (name and purpose edited in place, notifications, members, More,
// leave and archive). Its ×, Escape or the same header button closes it.

type detailsState struct {
	detailsTitle *widgets.Label
	detailsSub   *widgets.Label
	panelRename  *widgets.IconButton
	panelResolve *widgets.IconButton
	panelDelete  *widgets.IconButton
	pages        *widgets.Stack

	aboutPage *widgets.FlexBox
	aboutKey  string // what the About page was drawn from

	memberRows   []chatapi.User // the members list's rows
	memberList   *clickList
	memberQuery  *widgets.TextField
	removeMember *widgets.Button

	fileRows []fileRow
	fileList *clickList

	threadRows []string
	threadList *clickList
	threadNone *widgets.Label

	threadView     *transcript
	threadComposer *composerArea
}

type fileRow struct {
	file    chatapi.File
	message chatapi.Message
}

func (thisRef *GUI) buildDetails() widget.Component {
	thisRef.detailsTitle = widgets.NewLabel("")
	thisRef.detailsTitle.Bold, thisRef.detailsTitle.Scale = true, 1.08
	thisRef.detailsSub = widgets.NewLabel("")
	thisRef.detailsSub.Tone = widgets.ToneMuted
	thisRef.detailsSub.Truncate = widgets.TruncateEnd
	closeButton := widgets.NewFlatIconButton(style.IconClose, "Close (Escape)", func() { thisRef.showPanel(panelNone); thisRef.composer.RequestFocus() })
	closeButton.SetFocusOnClick(false)
	head := widgets.NewRow().WithGap(8).WithAlign(layout.AlignCenter)
	thisRef.panelRename = widgets.NewFlatIconButton(style.IconPen, "Rename the topic", thisRef.renameTopic)
	thisRef.panelResolve = widgets.NewFlatIconButton(style.IconCheckCircle, "Resolve the topic", thisRef.toggleResolved)
	for _, b := range []*widgets.IconButton{thisRef.panelRename, thisRef.panelResolve} {
		b.SetFocusOnClick(false)
		b.SetVisible(false)
	}
	head.Add(thisRef.detailsTitle)
	head.AddFlex(thisRef.detailsSub, 1)
	thisRef.panelDelete = widgets.NewFlatIconButton(style.IconTrash, "Delete the topic…", func() { thisRef.deleteTopic() })
	thisRef.panelDelete.SetFocusOnClick(false)
	thisRef.panelDelete.SetVisible(false)
	head.Add(thisRef.panelRename)
	head.Add(thisRef.panelResolve)
	head.Add(thisRef.panelDelete)
	head.Add(closeButton)
	header := widgets.NewBox(widgets.BackgroundNone, widgets.NewHeightBox(52, head)).WithPadding(16, 0, 8, 0).WithRules(style.EdgeBottom)

	// the thread
	thisRef.threadView = newTranscript()
	thisRef.threadView.OnLink = thisRef.followLink
	thisRef.threadView.tip = thisRef.linkTip
	thisRef.threadView.onChip = thisRef.chipClicked
	thisRef.threadView.SetAccessibleName("Thread")
	thisRef.threadView.Actions = func(key string) []widgets.RowAction { return thisRef.barActions(thisRef.threadView, key) }
	thisRef.threadComposer = newComposerArea("Reply…", thisRef.sendThread)
	thisRef.threadComposer.SetAccessibleName("Reply")
	thisRef.threadComposer.accel = thisRef.accelerator
	thisRef.threadComposer.key = thisRef.keyPressed
	send := widgets.NewIconButton(style.IconSend, "Send the reply (Shift+Enter)", thisRef.sendThread)
	send.Primary = true
	send.SetFocusOnClick(false)
	replyRow := widgets.NewRow().WithGap(6).WithAlign(layout.AlignEnd)
	replyRow.AddFlex(thisRef.threadComposer, 1)
	replyRow.Add(send)
	threadPage := widgets.NewColumn().WithGap(0)
	threadPage.AddFlex(thisRef.threadView, 1)
	threadPage.Add(widgets.NewColumn(replyRow).WithPadding(12, 6, 12, 12))

	// the threads
	thisRef.threadList = newClickList(thisRef.threadText, func(i int) {
		if i >= 0 && i < len(thisRef.threadRows) {
			if t := thisRef.topicByID(thisRef.threadRows[i]); t != nil {
				thisRef.openThreadPanel(t.RootID)
			}
		}
	})
	thisRef.threadList.Frameless, thisRef.threadList.RowHeight, thisRef.threadList.DisableTypeAhead = true, 56, true
	thisRef.threadList.RowPaint = thisRef.paintThread
	thisRef.threadList.SetAccessibleName("Threads")
	thisRef.threadNone = widgets.NewLabel("Replies to a message show here: “Reply in thread” on its bar.")
	thisRef.threadNone.Tone, thisRef.threadNone.Wrap = widgets.ToneMuted, true
	threadsPage := widgets.NewColumn(widgets.NewPad(16, thisRef.threadNone)).WithGap(0)
	threadsPage.AddFlex(thisRef.threadList, 1)

	// the members
	thisRef.memberQuery = widgets.NewTextField("", "Find a member", nil)
	thisRef.memberQuery.SetAccessibleName("Find a member")
	thisRef.memberQuery.OnChange = func(string) { thisRef.drawMembers() }
	thisRef.memberList = newClickList(thisRef.memberText, func(i int) {
		if i >= 0 && i < len(thisRef.memberRows) && thisRef.memberRows[i].ID != thisRef.state.Me.ID {
			thisRef.openDirect([]string{thisRef.memberRows[i].ID})
		}
	})
	thisRef.memberList.Frameless, thisRef.memberList.RowHeight, thisRef.memberList.DisableTypeAhead = true, 46, true
	thisRef.memberList.RowPaint = thisRef.paintMember
	thisRef.memberList.SetAccessibleName("Members")
	addPeople := widgets.NewButton("Add people…", thisRef.addMembers)
	addPeople.Icon = style.IconPlus
	thisRef.removeMember = widgets.NewButton("Remove from channel", thisRef.removeSelectedMember)
	thisRef.removeMember.Tip = "Take the member selected out of the channel"
	membersTop := widgets.NewColumn(thisRef.memberQuery, widgets.NewRow(addPeople, thisRef.removeMember).WithGap(8)).WithGap(8).WithPadding(16, 12, 16, 8)
	membersPage := widgets.NewColumn(membersTop).WithGap(0)
	membersPage.AddFlex(thisRef.memberList, 1)

	// the files
	thisRef.fileList = newClickList(thisRef.fileText, func(i int) {
		if i >= 0 && i < len(thisRef.fileRows) {
			thisRef.saveFiles(thisRef.fileRows[i].message.ID, thisRef.fileRows[i].file.ID)
		}
	})
	thisRef.fileList.Frameless, thisRef.fileList.RowHeight, thisRef.fileList.DisableTypeAhead = true, 46, true
	thisRef.fileList.RowPaint = thisRef.paintFile
	thisRef.fileList.SetAccessibleName("Files")
	filesNote := widgets.NewLabel("Newest first. A click saves one to Downloads.")
	filesNote.Tone, filesNote.Wrap, filesNote.Scale = widgets.ToneMuted, true, 0.92
	filesPage := widgets.NewColumn(widgets.NewPad(16, filesNote)).WithGap(0)
	filesPage.AddFlex(thisRef.fileList, 1)

	thisRef.aboutPage = widgets.NewColumn().WithGap(14).WithPadding(14, 14, 14, 16)
	about := widgets.NewScrollView(thisRef.aboutPage)

	thisRef.pages = widgets.NewStack(threadPage, threadsPage, membersPage, filesPage, about)
	panel := widgets.NewColumn(header).WithGap(0)
	panel.AddFlex(thisRef.pages, 1)
	return panel
}

// drawDetails fills the details panel for what it shows.
func (thisRef *GUI) drawDetails() {
	if thisRef.panel == panelNone || thisRef.pages == nil {
		return
	}
	c := thisRef.current()
	if c == nil {
		thisRef.showPanel(panelNone)
		return
	}
	for i, page := range thisRef.pages.Children() {
		page.SetVisible(panel(i+1) == thisRef.panel)
	}
	where := "# " + c.Name
	if c.Direct {
		where = thisRef.directName(c)
	}
	switch thisRef.panel {
	case panelThread:
		title := thisRef.threadTitle()
		thisRef.detailsTitle.SetText(title)
		thisRef.detailsSub.SetText(where)
		t := thisRef.topicByID(thisRef.threadTopic)
		thisRef.panelResolve.SetVisible(t != nil && c.Member)
		thisRef.panelRename.SetVisible(t != nil && t.RootID == "" && c.Member)
		me := thisRef.state.Me
		thisRef.panelDelete.SetVisible(t != nil && t.RootID == "" && c.Member && c.Bridge == "" && (me.Role.Admin() || t.CreatedBy == me.ID || c.CreatedBy == me.ID))
		if t != nil && t.Resolved {
			thisRef.panelResolve.SetAction("Reopen the topic")
		} else {
			thisRef.panelResolve.SetAction("Resolve the topic")
		}
		thisRef.threadComposer.Placeholder = "Reply…"
		if t != nil && t.RootID == "" || thisRef.newTopic != "" {
			thisRef.threadComposer.Placeholder = "Reply in " + title
		}
		thisRef.drawThread(c)
		if thisRef.topicListShown() {
			thisRef.drawTopicList()
		}
	case panelThreads:
		thisRef.detailsTitle.SetText("Threads")
		if c.Topics == chatapi.TopicsRequired {
			thisRef.detailsTitle.SetText("Topics")
		}
		thisRef.detailsSub.SetText(where)
		thisRef.threadRows = thisRef.topicsOf(2, c.Topics != chatapi.TopicsRequired)
		thisRef.threadList.Count = len(thisRef.threadRows)
		thisRef.threadList.SetVisible(len(thisRef.threadRows) > 0)
		thisRef.threadNone.SetVisible(len(thisRef.threadRows) == 0)
		thisRef.threadList.Invalidate()
	case panelMembers:
		thisRef.detailsTitle.SetText(fmt.Sprintf("Members · %d", len(c.Members)))
		thisRef.detailsSub.SetText("")
		thisRef.drawMembers()
	case panelFiles:
		thisRef.detailsTitle.SetText("Files")
		thisRef.detailsSub.SetText(where)
		thisRef.drawFiles()
	case panelAbout:
		thisRef.detailsTitle.SetText("About")
		thisRef.detailsSub.SetText("")
		thisRef.drawAbout(c)
	}
	thisRef.pages.RequestLayout()
	thisRef.pages.Invalidate()
}

// --- the thread

func (thisRef *GUI) drawThread(c *clientapi.Channel) {
	var out []entry
	if root, ok := thisRef.seen[thisRef.threadOf]; ok {
		e := thisRef.entryOf(root)
		e.root = true
		out = append(out, e)
	}
	var previous *chatapi.Message
	for i := range thisRef.threadMessages {
		m := thisRef.threadMessages[i]
		if m.ID == thisRef.threadOf || m.Deleted {
			continue
		}
		e := thisRef.entryOf(m)
		e.grouped = previous != nil && previous.AuthorID == m.AuthorID && m.Created.Sub(previous.Created) < 5*time.Minute
		out = append(out, e)
		previous = &thisRef.threadMessages[i]
	}
	out = append(out, thisRef.outboxEntries(c, func(o clientapi.Outgoing) bool {
		return o.ThreadOf == thisRef.threadOf && thisRef.threadOf != "" || o.TopicID != "" && o.TopicID == thisRef.threadTopic ||
			o.TopicTitle != "" && strings.EqualFold(o.TopicTitle, thisRef.threadTitle())
	})...)
	thisRef.threadView.setEntries(out, "")
	thisRef.threadComposer.SetVisible(c.Member && !c.Archived)
}

// --- the threads

func (thisRef *GUI) threadText(i int) string {
	if i >= len(thisRef.threadRows) {
		return ""
	}
	t := thisRef.topicByID(thisRef.threadRows[i])
	if t == nil {
		return ""
	}
	return fmt.Sprintf("%s, %d %s", t.Title, t.Replies, plural(t.Replies, "message", "messages"))
}

func (thisRef *GUI) paintThread(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.threadRows) {
		return true
	}
	t := thisRef.topicByID(thisRef.threadRows[i])
	if t == nil {
		return true
	}
	lk := thisRef.threadList.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	if st.Hovered() || st.Checked() {
		ctx.DrawRoundRect(inset(b, d(8), d(2)), d(6), d(6), paint2d.Fill(palette.Text.WithAlpha(0.05)))
	}
	weight := style.WeightRegular
	if thisRef.state.Unread(*t) {
		weight = style.WeightBold
	}
	title, small := face(lk, weight, 1), face(lk, style.WeightRegular, 0.88)
	x, w := b.Min.X+d(16), b.Dx()-d(32)
	top := b.Min.Y + (b.Dy()-title.Height()-small.Height()-d(3))/2
	text := t.Title
	if root, ok := thisRef.seen[t.RootID]; ok {
		text = excerptOf(root.Text)
	}
	title.Draw(ctx, title.Fit(text, w), paint2d.Pt(x, top), palette.Text)
	replies := t.Replies
	line := fmt.Sprintf("%d %s · last %s", replies, plural(replies, "reply", "replies"), live.Ago(t.LastActive, time.Now()))
	if t.Resolved {
		line = "✓ " + line
	}
	small.Draw(ctx, small.Fit(line, w), paint2d.Pt(x, top+title.Height()+d(3)), palette.TextMuted)
	return true
}

// --- the members

func (thisRef *GUI) drawMembers() {
	c := thisRef.current()
	thisRef.memberRows = thisRef.memberRows[:0]
	if c == nil {
		return
	}
	query := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(thisRef.memberQuery.Text, "@")))
	for _, id := range c.Members {
		user, ok := thisRef.handles[id]
		if !ok {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(nameOf(user)+" "+user.Handle), query) {
			continue
		}
		thisRef.memberRows = append(thisRef.memberRows, user)
	}
	order := map[chatapi.PresenceState]int{chatapi.PresenceOnline: 0, chatapi.PresenceBusy: 1, chatapi.PresenceAway: 2}
	rank := func(u chatapi.User) int {
		if r, ok := order[thisRef.presence[u.ID]]; ok {
			return r
		}
		return 3
	}
	slices.SortStableFunc(thisRef.memberRows, func(a, b chatapi.User) int {
		if rank(a) != rank(b) {
			return rank(a) - rank(b)
		}
		return strings.Compare(strings.ToLower(nameOf(a)), strings.ToLower(nameOf(b)))
	})
	me := thisRef.state.Me
	thisRef.removeMember.SetVisible(!c.Direct && (me.Role.Admin() || c.CreatedBy == me.ID))
	thisRef.memberList.Count = len(thisRef.memberRows)
	thisRef.memberList.RequestLayout()
	thisRef.memberList.Invalidate()
}

func (thisRef *GUI) memberText(i int) string {
	if i >= len(thisRef.memberRows) {
		return ""
	}
	u := thisRef.memberRows[i]
	text := nameOf(u) + ", @" + u.Handle + ", " + live.Words(thisRef.presence[u.ID])
	if role := roleWords(u.Role); role != "" {
		text += ", " + role
	}
	return text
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

func (thisRef *GUI) paintMember(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.memberRows) {
		return true
	}
	thisRef.paintPerson(ctx, thisRef.memberList.Look(), b, thisRef.memberRows[i], st)
	return true
}

// paintPerson draws a person's row: avatar with presence, name, @handle, a
// role's badge.
func (thisRef *GUI) paintPerson(ctx *paint2d.Context, lk style.LookAndFeel, b paint2d.Rect, u chatapi.User, st style.ControlState) {
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	if st.Hovered() || st.Checked() {
		ctx.DrawRoundRect(inset(b, d(8), d(2)), d(6), d(6), paint2d.Fill(palette.Text.WithAlpha(0.05)))
	}
	size := d(30)
	state := thisRef.presence[u.ID]
	if state == "" {
		state = chatapi.PresenceOffline
	}
	drawAvatar(ctx, lk, paint2d.XYWH(b.Min.X+d(16), b.Min.Y+(b.Dy()-size)/2, size, size), nameOf(u), u.ID, state, palette.Background)
	x := b.Min.X + d(16) + size + d(10)
	right := b.Max.X - d(16)
	if role := roleWords(u.Role); role != "" {
		f := face(lk, style.WeightBold, 0.78)
		w := f.Advance(role) + d(12)
		badge := paint2d.XYWH(right-w, b.Min.Y+(b.Dy()-d(18))/2, w, d(18))
		ctx.DrawRoundRect(badge, d(4), d(4), paint2d.Fill(palette.Text.WithAlpha(0.07)))
		f.Draw(ctx, role, paint2d.Pt(badge.Min.X+d(6), badge.Min.Y+(d(18)-f.Height())/2), palette.TextMuted)
		right -= w + d(8)
	}
	name, small := face(lk, style.WeightBold, 0.98), face(lk, style.WeightRegular, 0.86)
	top := b.Min.Y + (b.Dy()-name.Height()-small.Height()-d(1))/2
	who := nameOf(u)
	if u.ID == thisRef.state.Me.ID {
		who += " (you)"
	}
	name.Draw(ctx, name.Fit(who, right-x), paint2d.Pt(x, top), palette.Text)
	small.Draw(ctx, small.Fit("@"+u.Handle+" · "+live.Words(state), right-x), paint2d.Pt(x, top+name.Height()+d(1)), palette.TextMuted)
}

// addMembers asks whom to add to the channel open: their handles, with the
// people of the org shown as typed.
func (thisRef *GUI) addMembers() {
	c := thisRef.current()
	if c == nil || c.Direct || !c.Member {
		return
	}
	id, name := c.ID, c.Name
	thisRef.pickPeople("Add people to #"+name, "Add", func(u chatapi.User) bool { return !slices.Contains(c.Members, u.ID) }, func(ids []string) {
		thisRef.background(func(ctx context.Context) error {
			return thisRef.client.AddMembers(ctx, chatapi.Members{ChannelID: id, UserIDs: ids})
		}, "Not added", fmt.Sprintf("Added %d to #%s.", len(ids), name))
	})
}

// --- the files

func (thisRef *GUI) drawFiles() {
	c := thisRef.current()
	if c == nil {
		return
	}
	id := c.ID
	go func() {
		page, err := thisRef.client.ChannelFiles(thisRef.ctx, chatapi.FilesQuery{ChannelID: id, Limit: 200})
		thisRef.post(func() {
			if err != nil || id != thisRef.channel || thisRef.panel != panelFiles {
				if err != nil {
					thisRef.drawLoadedFiles()
				}
				return
			}
			thisRef.fileRows = thisRef.fileRows[:0]
			for _, f := range page.Files {
				m := thisRef.seen[f.MessageID]
				m.ID, m.AuthorID, m.ChannelID, m.TopicID = f.MessageID, f.AuthorID, id, f.TopicID
				if m.Created.IsZero() {
					m.Created = f.File.Created
				}
				if !slices.ContainsFunc(m.Files, func(x chatapi.File) bool { return x.ID == f.File.ID }) {
					m.Files = append(m.Files, f.File)
				}
				thisRef.seen[f.MessageID] = m
				thisRef.fileRows = append(thisRef.fileRows, fileRow{file: f.File, message: m})
			}
			thisRef.fileList.Count = len(thisRef.fileRows)
			thisRef.fileList.RequestLayout()
			thisRef.fileList.Invalidate()
		})
	}()
}

// drawLoadedFiles lists the files of the messages read, when the server's
// listing cannot be had.
func (thisRef *GUI) drawLoadedFiles() {
	thisRef.fileRows = thisRef.fileRows[:0]
	for i := len(thisRef.messages) - 1; i >= 0; i-- {
		m := thisRef.messages[i]
		if m.Deleted {
			continue
		}
		for _, f := range m.Files {
			thisRef.fileRows = append(thisRef.fileRows, fileRow{file: f, message: m})
		}
	}
	thisRef.fileList.Count = len(thisRef.fileRows)
	thisRef.fileList.RequestLayout()
	thisRef.fileList.Invalidate()
}

func (thisRef *GUI) fileText(i int) string {
	if i >= len(thisRef.fileRows) {
		return ""
	}
	r := thisRef.fileRows[i]
	return attach.Label(r.file) + ", from " + nameOf(thisRef.handles[r.message.AuthorID])
}

func (thisRef *GUI) paintFile(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.fileRows) {
		return true
	}
	r := thisRef.fileRows[i]
	lk := thisRef.fileList.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	if st.Hovered() || st.Checked() {
		ctx.DrawRoundRect(inset(b, d(8), d(2)), d(6), d(6), paint2d.Fill(palette.Text.WithAlpha(0.05)))
	}
	tile := paint2d.XYWH(b.Min.X+d(16), b.Min.Y+(b.Dy()-d(30))/2, d(30), d(30))
	ctx.DrawRoundRect(tile, d(6), d(6), paint2d.Fill(palette.Accent.WithAlpha(0.12)))
	glyph := "📄"
	if strings.HasPrefix(r.file.ContentType, "image/") {
		glyph = "🖼"
	}
	g := face(lk, style.WeightRegular, 1.05)
	g.Draw(ctx, glyph, paint2d.Pt(tile.Min.X+(tile.Dx()-g.Advance(glyph))/2, tile.Min.Y+(tile.Dy()-g.Height())/2), palette.Text)
	x, w := tile.Max.X+d(10), b.Max.X-tile.Max.X-d(26)
	name, small := face(lk, style.WeightRegular, 0.98), face(lk, style.WeightRegular, 0.86)
	top := b.Min.Y + (b.Dy()-name.Height()-small.Height()-d(1))/2
	name.Draw(ctx, name.FitMiddle(r.file.Name, w), paint2d.Pt(x, top), palette.Text)
	line := strings.TrimPrefix(strings.TrimPrefix(attach.Label(r.file), "📎 "), r.file.Name+" ")
	line += " · " + nameOf(thisRef.handles[r.message.AuthorID]) + " · " + timeWords(r.message.Created)
	small.Draw(ctx, small.Fit(line, w), paint2d.Pt(x, top+name.Height()+d(1)), palette.TextMuted)
	return true
}

// --- about

// drawAbout fills About for the channel open: its name and purpose (edited
// in place), how the user hears of it, its first members, More (group,
// conversations, read receipts, bridge), Leave and Archive.
func (thisRef *GUI) drawAbout(c *clientapi.Channel) {
	level := thisRef.state.Prefs.Level(c.ID)
	var presence []string
	for _, id := range c.Members {
		presence = append(presence, id+string(thisRef.presence[id]))
	}
	key := fmt.Sprint(c.ID, c.Name, c.Purpose, c.GroupID, c.Topics, c.Archived, c.NoReceipts, c.Member, c.Bridge, level, presence, len(thisRef.state.Groups), thisRef.state.Me.Role)
	if key == thisRef.aboutKey {
		return
	}
	thisRef.aboutKey = key
	page := thisRef.aboutPage
	page.ClearChildren()
	me := thisRef.state.Me
	editable := c.Member && !c.Direct && (me.Role.Admin() || c.CreatedBy == me.ID || !c.Private)

	section := func(title string) *widgets.Label {
		l := widgets.NewLabel(strings.ToUpper(title))
		l.Bold, l.Tone, l.Scale = true, widgets.ToneMuted, 0.8
		return l
	}
	if !c.Direct {
		name := widgets.NewLabel("# " + c.Name)
		name.Bold, name.Scale, name.Truncate = true, 1.2, widgets.TruncateEnd
		nameRow := widgets.NewRow().WithGap(4).WithAlign(layout.AlignCenter)
		nameRow.AddFlex(name, 1)
		if editable {
			nameRow.Add(widgets.NewFlatIconButton(style.IconPen, "Rename the channel", func() {
				thisRef.editInPlace(anchorOf(name), "Channel name", c.Name, func(typed string) {
					typed = channelSlug(typed)
					thisRef.updateChannel(chatapi.ChannelUpdate{ID: c.ID, Name: &typed}, "Not renamed")
				})
			}))
		}
		purposeText := c.Purpose
		if purposeText == "" {
			purposeText = "No purpose yet."
		}
		purpose := widgets.NewLabel(purposeText)
		purpose.Wrap, purpose.Tone = true, widgets.ToneMuted
		purposeRow := widgets.NewRow().WithGap(4).WithAlign(layout.AlignStart)
		purposeRow.AddFlex(purpose, 1)
		if editable {
			purposeRow.Add(widgets.NewFlatIconButton(style.IconPen, "Edit the purpose", func() {
				thisRef.editInPlace(anchorOf(purpose), "Purpose", c.Purpose, func(typed string) {
					thisRef.updateChannel(chatapi.ChannelUpdate{ID: c.ID, Purpose: &typed}, "Not saved")
				})
			}))
		}
		page.Add(widgets.NewColumn(nameRow, purposeRow).WithGap(4))
		page.Add(widgets.NewSeparator())
	}

	if c.Member {
		levels := widgets.NewSegmented([]string{"Default", "All", "Mentions", "Mute"}, live.LevelIndex(level), nil)
		levels.SetAccessibleName("Notifications")
		levels.OnChange = func(i int) {
			chosen := live.Levels[i].Level
			thisRef.background(func(ctx context.Context) error {
				return thisRef.client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: c.ID, Level: chosen})
			}, "Not changed", "")
		}
		line := widgets.NewLabel([...]string{"Default: direct messages and mentions.", "Every message notifies.", "Only mentions of you notify.",
			"Muted: nothing notifies, dimmed in the list."}[live.LevelIndex(level)])
		line.Tone, line.Wrap, line.Scale = widgets.ToneMuted, true, 0.9
		page.Add(widgets.NewColumn(section("Notifications"), levels, line).WithGap(6))
	}

	members := widgets.NewColumn(section(fmt.Sprintf("Members · %d", len(c.Members)))).WithGap(6)
	shown := slices.Clone(c.Members)
	slices.SortFunc(shown, func(a, b string) int {
		return strings.Compare(strings.ToLower(nameOf(thisRef.handles[a])), strings.ToLower(nameOf(thisRef.handles[b])))
	})
	for _, id := range shown[:min(5, len(shown))] {
		members.Add(newPersonRow(thisRef, thisRef.handles[id]))
	}
	seeAll := widgets.NewButton("See all", func() { thisRef.showPanel(panelMembers) })
	members.Add(widgets.NewRow(seeAll))
	page.Add(members)

	if !c.Direct && c.Member {
		more := widgets.NewColumn().WithGap(10)
		groups := []string{"No group"}
		at := 0
		for i, g := range thisRef.state.Groups {
			groups = append(groups, g.Name)
			if g.ID == c.GroupID {
				at = i + 1
			}
		}
		group := widgets.NewComboBox(groups, at, func(i int) {
			id := ""
			if i > 0 {
				id = thisRef.state.Groups[i-1].ID
			}
			thisRef.updateChannel(chatapi.ChannelUpdate{ID: c.ID, GroupID: &id}, "Not moved")
		})
		group.SetAccessibleName("Group")
		more.Add(labelled("Group", group))
		mode := 0
		if c.Topics == chatapi.TopicsRequired {
			mode = 1
		}
		conversations := widgets.NewSegmented([]string{"Threads", "Topics"}, mode, func(i int) {
			topics := chatapi.TopicsOptional
			if i == 1 {
				topics = chatapi.TopicsRequired
			}
			thisRef.updateChannel(chatapi.ChannelUpdate{ID: c.ID, Topics: &topics}, "Not changed")
		})
		conversations.SetAccessibleName("Conversations")
		modeLine := widgets.NewLabel("Threads: messages flow, any can start a thread. Topics: every message in a named topic, like a ticket.")
		modeLine.Tone, modeLine.Wrap, modeLine.Scale = widgets.ToneMuted, true, 0.88
		more.Add(widgets.NewColumn(labelled("Conversations", conversations), modeLine).WithGap(4))
		if me.Role.Admin() {
			receipts := widgets.NewSwitch("Read receipts in this channel", !c.NoReceipts, func(on bool) {
				off := !on
				thisRef.updateChannel(chatapi.ChannelUpdate{ID: c.ID, NoReceipts: &off}, "Not changed")
			})
			more.Add(receipts)
		}
		if c.Bridge != "" {
			bridge := widgets.NewLabel("Bridged to " + platformName(c.Bridge) + ". Replies are internal notes unless sent publicly (Ctrl+P). Bridges are set up in Admin › Bridges.")
			bridge.Wrap, bridge.Tone = true, widgets.ToneMuted
			more.Add(bridge)
		}
		page.Add(widgets.NewExpander("More", false, more))
	}

	if !c.Direct && c.Member {
		foot := widgets.NewColumn().WithGap(8)
		var leave, archive *widgets.Button
		leave = widgets.NewButton("Leave channel", func() {
			thisRef.confirm(anchorOf(leave), "Leave #"+c.Name+"?", "You can join again from Browse channels.", "Leave", func() {
				id, name := c.ID, c.Name
				thisRef.background(func(ctx context.Context) error { return thisRef.client.LeaveChannel(ctx, id) }, "Not left", "You left #"+name+".")
				thisRef.showPanel(panelNone)
			})
		})
		leave.Icon = style.IconQuit
		foot.Add(widgets.NewRow(leave))
		if !c.Archived {
			archive = widgets.NewButton("Archive channel", func() {
				thisRef.confirm(anchorOf(archive), "Archive #"+c.Name+"?", "It is kept with its history, read-only; it can be unarchived.", "Archive", func() { thisRef.setArchived(true) })
			})
			archive.Icon = style.IconArchive
			foot.Add(widgets.NewRow(archive))
		}
		switch {
		case !(me.Role.Admin() || c.CreatedBy == me.ID), c.Name == "general":
			// #general stays (the server refuses it); nothing offered
		case c.Bridge != "":
			foot.Add(muted("A bridged channel is deleted once its bridge is removed (Admin › Bridges)."))
		default:
			remove := widgets.NewButton("Delete channel…", func() { thisRef.deleteChannel(c) })
			remove.Icon, remove.Tip = style.IconTrash, "Delete #"+c.Name+" and everything in it, for everyone"
			foot.Add(widgets.NewRow(remove))
		}
		page.Add(widgets.NewSeparator())
		page.Add(foot)
	}
	page.RequestLayout()
}

func (thisRef *GUI) updateChannel(update chatapi.ChannelUpdate, failed string) {
	thisRef.background(func(ctx context.Context) error {
		_, err := thisRef.client.UpdateChannel(ctx, update)
		return err
	}, failed, "")
}

// labelled is a control with its name above it.
func labelled(name string, control widget.Component) widget.Component {
	l := widgets.NewLabel(name)
	l.Scale = 0.92
	return widgets.NewColumn(l, control).WithGap(4)
}

// personRow is a person in a short list (About's members): avatar with
// presence, name, @handle, role.
type personRow struct {
	widget.Base
	gui  *GUI
	user chatapi.User
}

func newPersonRow(g *GUI, u chatapi.User) *personRow {
	p := &personRow{gui: g, user: u}
	p.Init(p)
	p.SetAccessibleName(nameOf(u) + ", @" + u.Handle + ", " + live.Words(g.presence[u.ID]))
	return p
}

func (thisRef *personRow) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(c.MaxW, dip(thisRef, 44)))
}

func (thisRef *personRow) Arrange(r paint2d.Rect) { thisRef.SetBounds(r) }

func (thisRef *personRow) Paint(ctx *paint2d.Context) {
	b := thisRef.LocalBounds()
	b.Min.X -= dip(thisRef, 16)
	b.Max.X += dip(thisRef, 16)
	thisRef.gui.paintPerson(ctx, thisRef.Look(), b, thisRef.user, 0)
}

// removeSelectedMember takes the member selected out of the channel open,
// once asked.
func (thisRef *GUI) removeSelectedMember() {
	c := thisRef.current()
	i := thisRef.memberList.Selected
	if c == nil || i < 0 || i >= len(thisRef.memberRows) {
		thisRef.toast("Select a member first.")
		return
	}
	u := thisRef.memberRows[i]
	id, name := c.ID, c.Name
	thisRef.confirm(anchorOf(thisRef.removeMember), "Remove "+nameOf(u)+" from #"+name+"?", "They can be added again.", "Remove", func() {
		thisRef.background(func(ctx context.Context) error {
			return thisRef.client.RemoveMembers(ctx, chatapi.Members{ChannelID: id, UserIDs: []string{u.ID}})
		}, "Not removed", nameOf(u)+" is out of #"+name+".")
	})
}

// threadTitle is the panel's title: a topic's, the one being started, or
// "Thread" for a message's replies.
func (thisRef *GUI) threadTitle() string {
	if t := thisRef.topicByID(thisRef.threadTopic); t != nil && t.RootID == "" {
		return t.Title
	}
	if thisRef.newTopic != "" && thisRef.threadTopic == "" {
		return thisRef.newTopic
	}
	return "Thread"
}

// deleteChannel deletes a channel and everything in it, for everyone, once
// its name is typed back and the password asked again (the server's
// DeleteChannel wants a grant).
func (thisRef *GUI) deleteChannel(c *clientapi.Channel) {
	id, name := c.ID, c.Name
	files := len(thisRef.fileRows)
	lost := "Every message, topic, thread, reaction and file of #" + name + " goes from the server for everyone. It can't be undone; Archive keeps it read-only instead."
	if files > 0 {
		lost += fmt.Sprintf(" (%d files at least.)", files)
	}
	text := muted(lost)
	text.Tone = widgets.ToneDanger
	typed := widgets.NewTextField("", name, nil)
	typed.SetAccessibleName("Type the channel's name to confirm")
	remove := widgets.NewButton("Delete #"+name, nil)
	remove.Primary = true
	remove.SetEnabled(false)
	typed.OnChange = func(t string) { remove.SetEnabled(strings.TrimPrefix(strings.TrimSpace(t), "#") == name) }
	remove.OnClick = func() {
		if strings.TrimPrefix(strings.TrimSpace(typed.Text), "#") != name {
			return
		}
		thisRef.close()
		thisRef.sensitive(func(ctx context.Context, reauth string) error {
			err := thisRef.client.DeleteChannel(ctx, chatapi.ChannelDelete{ID: id, Reauth: reauth})
			if err == nil {
				thisRef.post(func() {
					thisRef.showPanel(panelNone)
					thisRef.channel = ""
					thisRef.reloadUntil(func() bool { return channelIn(thisRef.state, id) == nil }, func() {
						if id := generalOr(thisRef.state); id != "" {
							thisRef.openChannel(id)
						}
					})
				})
			}
			return err
		}, "Not deleted", "#"+name+" is deleted.")
	}
	body := widgets.NewColumn(text, labelled("Type “"+name+"” to confirm", typed)).WithGap(12)
	thisRef.dialog("Delete #"+name+"?", widgets.NewWidthBox(440, body), typed, widgets.NewButton("Cancel", thisRef.close), remove)
}

// deleteTopic deletes the topic open in the panel and its messages, once
// asked beside its button.
func (thisRef *GUI) deleteTopic() {
	t := thisRef.topicByID(thisRef.threadTopic)
	if t == nil {
		return
	}
	id, title, n := t.ID, t.Title, t.Replies
	thisRef.confirm(anchorOf(thisRef.panelDelete), "Delete “"+title+"”?",
		fmt.Sprintf("Its %d %s and their files go from the server for everyone; it can't be undone.", n, plural(n, "message", "messages")), "Delete", func() {
			thisRef.background(func(ctx context.Context) error {
				err := thisRef.client.DeleteTopic(ctx, id)
				if err == nil {
					thisRef.post(func() { thisRef.showPanel(panelNone) })
				}
				return err
			}, "Not deleted", "“"+title+"” is deleted.")
		})
}
