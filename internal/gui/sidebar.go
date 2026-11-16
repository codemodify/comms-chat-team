package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/a11y"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// The sidebar: a section for the channels (+ new channel, explore to browse
// and join), one per group (+ a channel in it), one for direct messages (+
// a new one), each section's buttons on its header row; a bell on the row
// under the pointer mutes or unmutes it there. The user's own card at its
// foot opens their status and account.

// section is the kind of a sidebar header.
type section int

const (
	sectionChannels section = iota + 1
	sectionGroup
	sectionDirect
)

// sideRow is a row of the sidebar: a section's header, or a conversation.
type sideRow struct {
	section section // a header's
	title   string  // a header's
	groupID string  // a group header's
	channel *clientapi.Channel
	hint    string // a quiet line in place of an empty section's rows
}

// sideList is the sidebar's list with its headers' buttons over it, and
// the bell over the row under the pointer.
type sideList struct {
	widget.Base
	gui     *GUI
	list    *widgets.ListView
	headers []*widgets.FlexBox // a strip per header row, in the rows' order
	bell    *widgets.IconButton
	bellRow int
	offset  float32 // the list's scroll when the strips were placed
}

func (thisRef *GUI) buildSidebar() widget.Component {
	thisRef.channelList = widgets.NewListView(0, thisRef.rowText, thisRef.openRow)
	l := thisRef.channelList
	l.Sidebar, l.Frameless, l.DisableTypeAhead = true, true, true
	l.RowHeight = 30
	l.Selectable = func(i int) bool { return i < len(thisRef.rows) && thisRef.rows[i].channel != nil }
	l.RowPaint = thisRef.paintRow
	l.SetAccessibleName("Channels")
	s := &sideList{gui: thisRef, list: l, bellRow: -1}
	s.Init(s)
	s.Add(l)
	s.bell = widgets.NewFlatIconButton(style.IconBell, "Mute", func() { s.toggleMute() })
	s.Add(s.bell)
	l.OnHover = func(int) { s.place() }
	thisRef.side = s

	thisRef.me = newMeCard(thisRef)
	column := widgets.NewColumn().WithGap(0).WithPadding(6, 6, 6, 0)
	column.AddFlex(s, 1)
	column.Add(widgets.NewColumn(thisRef.me).WithPadding(2, 8, 2, 8))
	return newGround(column)
}

// drawSidebar lays the rows out: the channels at the top level, each group's,
// the direct conversations; a channel not joined only while it is open
// (Browse finds the others).
func (thisRef *GUI) drawSidebar() {
	thisRef.rows = thisRef.rows[:0]
	byName := func(a, b *clientapi.Channel) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	grouped := map[string][]*clientapi.Channel{}
	var direct []*clientapi.Channel
	for i := range thisRef.state.Channels {
		c := &thisRef.state.Channels[i]
		if !c.Member && c.ID != thisRef.channel {
			continue
		}
		if c.Direct {
			direct = append(direct, c)
			continue
		}
		grouped[c.GroupID] = append(grouped[c.GroupID], c)
	}
	thisRef.rows = append(thisRef.rows, sideRow{section: sectionChannels, title: "Channels"})
	top := grouped[""]
	slices.SortFunc(top, byName)
	for _, c := range top {
		thisRef.rows = append(thisRef.rows, sideRow{channel: c})
	}
	groups := slices.Clone(thisRef.state.Groups)
	slices.SortFunc(groups, func(a, b chatapi.Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	for _, g := range groups {
		thisRef.rows = append(thisRef.rows, sideRow{section: sectionGroup, title: g.Name, groupID: g.ID})
		in := grouped[g.ID]
		slices.SortFunc(in, byName)
		for _, c := range in {
			thisRef.rows = append(thisRef.rows, sideRow{channel: c})
		}
	}
	thisRef.rows = append(thisRef.rows, sideRow{section: sectionDirect, title: "Direct messages"})
	slices.SortFunc(direct, func(a, b *clientapi.Channel) int {
		return strings.Compare(thisRef.directName(a), thisRef.directName(b))
	})
	for _, c := range direct {
		thisRef.rows = append(thisRef.rows, sideRow{channel: c})
	}
	if len(direct) == 0 {
		thisRef.rows = append(thisRef.rows, sideRow{hint: "Start a conversation with +"})
	}
	l := thisRef.channelList
	l.Count = len(thisRef.rows)
	l.Selected = -1
	for i, row := range thisRef.rows {
		if row.channel != nil && row.channel.ID == thisRef.channel && thisRef.view == viewChat {
			l.Selected = i
		}
	}
	thisRef.side.strips()
	l.RequestLayout()
	l.Invalidate()
}

// rowText is a row as a screen reader says it: "# general, 2 mentions".
func (thisRef *GUI) rowText(i int) string {
	if i >= len(thisRef.rows) {
		return ""
	}
	row := thisRef.rows[i]
	switch {
	case row.hint != "":
		return row.hint
	case row.channel == nil:
		return row.title
	}
	c := row.channel
	text := "# " + c.Name
	if c.Private {
		text = "🔒 " + c.Name
	}
	if c.Direct {
		text = thisRef.directName(c)
		if others := thisRef.others(c); len(others) == 1 {
			text += ", " + live.Words(thisRef.presence[others[0]])
		}
	}
	if c.Bridge != "" {
		text += ", bridged to " + platformName(c.Bridge)
	}
	switch {
	case !c.Member:
		text += ", not joined"
	case c.Mentions > 0:
		text += fmt.Sprintf(", @%d", c.Mentions)
	case c.Unread > 0:
		text += fmt.Sprintf(", %d unread", c.Unread)
	}
	if thisRef.state.Prefs.Level(c.ID) == chatapi.NotifyNone {
		text += ", muted"
	}
	return text
}

func (thisRef *GUI) openRow(i int) {
	if i >= 0 && i < len(thisRef.rows) && thisRef.rows[i].channel != nil {
		thisRef.openChannel(thisRef.rows[i].channel.ID)
	}
}

// paintRow draws a row as the design has it: a header in small capitals;
// a channel's mark and name, bold while unread, dimmed when muted, a pill
// for mentions; a person's avatar with their presence.
func (thisRef *GUI) paintRow(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.rows) {
		return true
	}
	lk := thisRef.channelList.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	row := thisRef.rows[i]
	mid := b.Min.Y + b.Dy()/2
	if row.hint != "" {
		f := face(lk, style.WeightRegular, 0.92)
		f.Draw(ctx, row.hint, paint2d.Pt(b.Min.X+d(12), mid-f.Height()/2), palette.TextMuted)
		return true
	}
	if row.channel == nil {
		f := face(lk, style.WeightBold, 0.8)
		title := f.Fit(strings.ToUpper(row.title), b.Dx()-d(72))
		f.Draw(ctx, title, paint2d.Pt(b.Min.X+d(10), mid-f.Height()/2+d(3)), palette.TextMuted)
		return true
	}
	c := row.channel
	plate := inset(b, d(2), d(1))
	switch {
	case st.Checked():
		ctx.DrawRoundRect(plate, d(5), d(5), paint2d.Fill(palette.Accent.WithAlpha(0.16)))
		ctx.DrawRoundRect(plate.Inset(d(0.5)), d(5), d(5), paint2d.StrokePaint(palette.Accent.WithAlpha(0.5), d(1)))
	case st.Hovered():
		ctx.DrawRoundRect(plate, d(5), d(5), paint2d.Fill(palette.Text.WithAlpha(0.06)))
	}
	muted := thisRef.state.Prefs.Level(c.ID) == chatapi.NotifyNone
	unread := c.Member && c.Unread > 0 && !muted
	ink, mark := palette.Text, palette.TextMuted
	weight := style.WeightRegular
	if unread {
		weight, mark = style.WeightBold, palette.Text
	}
	if muted || !c.Member {
		ink, mark = palette.TextMuted, palette.TextMuted.WithAlpha(0.7)
	}
	x := b.Min.X + d(12)
	if c.GroupID != "" && !c.Direct {
		x += d(8)
	}
	right := b.Max.X - d(10)
	if c.Member && c.Mentions > 0 {
		right -= drawPill(ctx, lk, right, mid, fmt.Sprint(c.Mentions), true) + d(6)
	} else if unread && thisRef.state.Prefs.Level(c.ID) == chatapi.NotifyAll {
		right -= drawPill(ctx, lk, right, mid, fmt.Sprint(c.Unread), false) + d(6)
	}
	f := face(lk, weight, 1)
	if c.Direct {
		size := d(20)
		state := chatapi.PresenceState("")
		others := thisRef.others(c)
		key, name := thisRef.state.Me.ID, nameOf(thisRef.state.Me)
		if len(others) > 0 {
			key, name = others[0], nameOf(thisRef.handles[others[0]])
		}
		if len(others) == 1 {
			state = thisRef.presence[others[0]]
			if state == "" {
				state = chatapi.PresenceOffline
			}
		}
		ground := palette.Surface
		if st.Checked() {
			ground = palette.Surface.Lerp(palette.Accent, 0.16)
		}
		drawAvatar(ctx, lk, paint2d.XYWH(x-d(2), mid-size/2, size, size), name, avatarColor(key), state, ground)
		x += size + d(6)
		f.Draw(ctx, f.Fit(thisRef.directName(c), right-x), paint2d.Pt(x, mid-f.Height()/2), ink)
		return true
	}
	glyph := "#"
	if c.Private {
		glyph = "🔒"
	}
	gf := face(lk, style.WeightBold, 1.05)
	gf.Draw(ctx, glyph, paint2d.Pt(x, mid-gf.Height()/2), mark)
	x += d(16)
	name := c.Name
	if c.Bridge != "" {
		name += "  ⇄"
	}
	f.Draw(ctx, f.Fit(name, right-x), paint2d.Pt(x, mid-f.Height()/2), ink)
	return true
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

// strips makes a header strip for each header row: its section's buttons.
func (thisRef *sideList) strips() {
	g := thisRef.gui
	for _, strip := range thisRef.headers {
		thisRef.Remove(strip)
	}
	thisRef.headers = thisRef.headers[:0]
	for _, row := range g.rows {
		if row.channel != nil || row.hint != "" {
			continue
		}
		strip := widgets.NewRow().WithGap(0).WithAlign(layout.AlignCenter)
		button := func(icon style.ToolIcon, tip string, on func()) {
			b := widgets.NewFlatIconButton(icon, tip, on)
			b.SetFocusOnClick(false)
			strip.Add(b)
		}
		switch row.section {
		case sectionChannels:
			button(style.IconPlus, "New channel (Ctrl+N)", func() { g.newChannel("") })
			button(style.IconSearch, "Browse channels (Ctrl+Shift+J)", g.openExplore)
		case sectionGroup:
			group, name := row.groupID, row.title
			button(style.IconPlus, "New channel in "+name, func() { g.newChannel(group) })
		case sectionDirect:
			button(style.IconPlus, "New direct message (Ctrl+O)", g.newDirect)
		}
		thisRef.headers = append(thisRef.headers, strip)
		thisRef.Add(strip)
	}
	thisRef.place()
}

// place puts the header strips on their rows and the bell on the row under
// the pointer.
func (thisRef *sideList) place() {
	b := thisRef.Bounds()
	if b.Empty() {
		return
	}
	thisRef.Arrange(b)
	thisRef.Invalidate()
}

// toggleMute mutes the bell's channel, or gives it its default level back.
func (thisRef *sideList) toggleMute() {
	g := thisRef.gui
	if thisRef.bellRow < 0 || thisRef.bellRow >= len(g.rows) || g.rows[thisRef.bellRow].channel == nil {
		return
	}
	c := g.rows[thisRef.bellRow].channel
	level := chatapi.NotifyNone
	if g.state.Prefs.Level(c.ID) == chatapi.NotifyNone {
		level = chatapi.NotifyDefault
	}
	id := c.ID
	g.background(func(ctx context.Context) error {
		return g.client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: id, Level: level})
	}, "Not changed", "")
}

func (thisRef *sideList) Measure(c layout.Constraints) paint2d.Point { return thisRef.list.Measure(c) }

func (thisRef *sideList) Arrange(b paint2d.Rect) {
	thisRef.SetBounds(b)
	thisRef.list.Arrange(paint2d.XYWH(0, 0, b.Dx(), b.Dy()))
	thisRef.offset = thisRef.list.OffsetY
	g := thisRef.gui
	at := 0
	for i, row := range g.rows {
		if row.channel != nil || row.hint != "" || at >= len(thisRef.headers) {
			continue
		}
		strip := thisRef.headers[at]
		at++
		r := thisRef.list.RowRect(i)
		if r.Empty() {
			strip.SetVisible(false)
			strip.Arrange(paint2d.Rect{})
			continue
		}
		size := strip.Measure(layout.Loose(r.Dx(), r.Dy()))
		h := min(size.Y, r.Dy())
		strip.SetVisible(true)
		strip.Arrange(paint2d.XYWH(r.Max.X-size.X-dip(thisRef, 4), r.Min.Y+(r.Dy()-h)/2+dip(thisRef, 2), size.X, h))
	}
	// The bell: on the channel under the pointer.
	row := thisRef.list.HoverIndex()
	if row < 0 && thisRef.bell.Hovered() {
		row = thisRef.bellRow
	}
	thisRef.bellRow = -1
	r := thisRef.list.RowRect(row)
	if row < 0 || row >= len(g.rows) || g.rows[row].channel == nil || !g.rows[row].channel.Member || r.Empty() {
		thisRef.bell.SetVisible(false)
		thisRef.bell.Arrange(paint2d.Rect{})
		return
	}
	thisRef.bellRow = row
	c := g.rows[row].channel
	name := "#" + c.Name
	if c.Direct {
		name = g.directName(c)
	}
	if g.state.Prefs.Level(c.ID) == chatapi.NotifyNone {
		thisRef.bell.Icon = style.IconBell
		thisRef.bell.SetAction("Unmute " + name)
	} else {
		thisRef.bell.Icon = style.IconMute
		thisRef.bell.SetAction("Mute " + name + ": no notifications, dimmed in the list")
	}
	size := thisRef.bell.Measure(layout.Loose(r.Dy(), r.Dy()))
	h := min(size.Y, r.Dy()-dip(thisRef, 2))
	thisRef.bell.SetVisible(true)
	thisRef.bell.Arrange(paint2d.XYWH(r.Max.X-h-dip(thisRef, 6), r.Min.Y+(r.Dy()-h)/2, h, h))
}

func (thisRef *sideList) Paint(*paint2d.Context) {
	if thisRef.list.OffsetY != thisRef.offset {
		// scrolled: the strips follow their rows on the next frame
		thisRef.gui.post(thisRef.place)
	}
}

// --- the user's own card

// meCard is the user's card at the foot of the sidebar: their avatar with
// their presence, their name, how they stand ("Online", "Do not disturb ·
// until 14:30"). A click opens their status and account.
type meCard struct {
	widget.Base
	gui     *GUI
	hovered bool
}

func newMeCard(g *GUI) *meCard {
	m := &meCard{gui: g}
	m.Init(m)
	return m
}

func (thisRef *GUI) drawMe() { thisRef.me.Invalidate() }

func (thisRef *meCard) status() string {
	g := thisRef.gui
	if quiet := live.QuietWords(g.state.Prefs, time.Now()); quiet != "" {
		return strings.ToUpper(quiet[:1]) + quiet[1:]
	}
	state := g.presence[g.state.Me.ID]
	if state == "" {
		state = chatapi.PresenceOnline
	}
	words := live.Words(state)
	return strings.ToUpper(words[:1]) + words[1:]
}

func (thisRef *meCard) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(c.MaxW, dip(thisRef, 50)))
}

func (thisRef *meCard) Arrange(r paint2d.Rect) { thisRef.SetBounds(r) }

func (thisRef *meCard) Paint(ctx *paint2d.Context) {
	lk := thisRef.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	g := thisRef.gui
	b := thisRef.LocalBounds()
	fill := palette.Field
	if thisRef.hovered {
		fill = palette.Field.Lerp(palette.Text, 0.04)
	}
	ctx.DrawRoundRect(b, d(8), d(8), paint2d.Fill(fill))
	ctx.DrawRoundRect(b.Inset(d(0.5)), d(8), d(8), paint2d.StrokePaint(palette.Border, d(1)))
	me := g.state.Me
	state := g.presence[me.ID]
	if state == "" {
		state = chatapi.PresenceOnline
	}
	if live.QuietWords(g.state.Prefs, time.Now()) != "" {
		state = chatapi.PresenceBusy
	}
	size := d(32)
	drawAvatar(ctx, lk, paint2d.XYWH(b.Min.X+d(9), b.Min.Y+(b.Dy()-size)/2, size, size), nameOf(me), avatarColor(me.ID), state, fill)
	x := b.Min.X + d(9) + size + d(10)
	w := b.Max.X - x - d(8)
	bold, small := face(lk, style.WeightBold, 1), face(lk, style.WeightRegular, 0.88)
	top := b.Min.Y + (b.Dy()-bold.Height()-small.Height()-d(1))/2
	bold.Draw(ctx, bold.Fit(nameOf(me), w), paint2d.Pt(x, top), palette.Text)
	small.Draw(ctx, small.Fit(thisRef.status(), w), paint2d.Pt(x, top+bold.Height()+d(1)), palette.TextMuted)
}

func (thisRef *meCard) MouseMove(widget.MouseEvent) bool {
	if !thisRef.hovered {
		thisRef.hovered = true
		thisRef.Invalidate()
	}
	return true
}

func (thisRef *meCard) MouseExit() {
	thisRef.hovered = false
	thisRef.Invalidate()
}

func (thisRef *meCard) MousePress(e widget.MouseEvent) bool {
	if e.Button != platform.ButtonLeft {
		return false
	}
	thisRef.gui.accountPopover()
	return true
}

func (thisRef *meCard) CursorAt(paint2d.Point) platform.Cursor { return platform.CursorPointer }

func (thisRef *meCard) Tooltip() string { return "Your status and account" }

func (thisRef *meCard) Describe(n *a11y.Node) {
	n.Role = a11y.RoleButton
	n.Name = "Your status and account: " + nameOf(thisRef.gui.state.Me) + ", " + thisRef.status()
	n.Actions = n.Actions.With(a11y.ActionDefault)
}

func (thisRef *meCard) AccessibleAction(_ int, a a11y.Action) bool {
	if a != a11y.ActionDefault {
		return false
	}
	thisRef.gui.accountPopover()
	return true
}

// accountPopover is the user's status and account, over their card: who
// they are; notifications paused for how long, or until when with Turn it
// off; Account and security; Sign out.
func (thisRef *GUI) accountPopover() {
	me := thisRef.state.Me
	name := widgets.NewLabel(nameOf(me))
	name.Bold, name.Scale = true, 1.1
	role := string(me.Role)
	if role != "" {
		role = strings.ToUpper(role[:1]) + role[1:]
	}
	who := widgets.NewLabel("@" + me.Handle + " · " + role)
	who.Tone = widgets.ToneMuted
	var p *popover
	set := func(dnd chatapi.DoNotDisturb, said string) {
		p.close()
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SetDoNotDisturb(ctx, dnd) }, "Not changed", said)
	}
	body := widgets.NewColumn(widgets.NewColumn(name, who).WithGap(2), widgets.NewSeparator()).WithGap(10)
	status := widgets.NewLabel("Do not disturb")
	status.Bold = true
	var first widget.Component
	if quiet := live.QuietWords(thisRef.state.Prefs, time.Now()); quiet != "" {
		line := muted(strings.ToUpper(quiet[:1]) + quiet[1:] + ": no notifications; others see you busy.")
		off := widgets.NewButton("Turn it off", func() { set(chatapi.DoNotDisturb{}, "Notifications are back.") })
		off.Primary = true
		first = off
		body.Add(widgets.NewColumn(status, line, widgets.NewRow(off)).WithGap(6))
	} else {
		line := muted("Pause notifications on every device of yours:")
		lengths := widgets.NewWrap()
		for _, length := range live.QuietFor {
			words := map[time.Duration]string{30 * time.Minute: "30 min", time.Hour: "1 hour", 8 * time.Hour: "8 hours", 0: "Until I turn it off"}[length.For]
			b := widgets.NewButton(words, func() { set(live.Quiet(length.For, time.Now()), "Do not disturb: no notifications.") })
			if first == nil {
				first = b
			}
			lengths.Add(b)
		}
		body.Add(widgets.NewColumn(status, line, lengths).WithGap(6))
	}
	body.Add(widgets.NewSeparator())
	account := widgets.NewButton("Account and security…", func() { p.close(); thisRef.openSettings("security") })
	account.Icon = style.IconUser
	signOut := widgets.NewButton("Sign out of this device…", func() { p.close(); thisRef.confirmSignOut() })
	signOut.Icon = style.IconQuit
	body.Add(widgets.NewColumn(widgets.NewRow(account), widgets.NewRow(signOut)).WithGap(6))
	p = thisRef.showPopover(anchorOf(thisRef.me), widgets.NewWidthBox(300, body), first)
}

// ground is the sidebar's ground: the look's sidebar view, as its list's,
// so the list and the card at its foot sit on one surface.
type ground struct {
	widget.Base
	child widget.Component
}

func newGround(child widget.Component) *ground {
	g := &ground{child: child}
	g.Init(g)
	g.Add(child)
	return g
}

func (thisRef *ground) Measure(c layout.Constraints) paint2d.Point { return thisRef.child.Measure(c) }

func (thisRef *ground) Arrange(r paint2d.Rect) {
	thisRef.SetBounds(r)
	thisRef.child.Arrange(paint2d.XYWH(0, 0, r.Dx(), r.Dy()))
}

func (thisRef *ground) Paint(ctx *paint2d.Context) {
	ctx.DrawRect(thisRef.LocalBounds(), paint2d.Fill(style.ViewBackgroundOf(thisRef.Look(), style.StateSidebar)))
}
