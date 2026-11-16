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

// sideListOf is a list over the sidebar's rows from base: the channels'
// (base 0) or the direct messages' (base dmStart).
func (thisRef *GUI) sideListOf(name string, base func() int) *widgets.ListView {
	at := func(i int) int { return base() + i }
	l := widgets.NewListView(0, func(i int) string { return thisRef.rowText(at(i)) }, func(i int) { thisRef.openRow(at(i)) })
	l.Sidebar, l.Frameless, l.DisableTypeAhead = true, true, true
	l.RowHeight = 30
	l.Selectable = func(i int) bool { return at(i) < len(thisRef.rows) && thisRef.rows[at(i)].channel != nil }
	// the sections' headers and their buttons, the bell on a row (R268)
	l.Header = func(i int) bool {
		return at(i) < len(thisRef.rows) && thisRef.rows[at(i)].channel == nil && thisRef.rows[at(i)].hint == ""
	}
	l.RowActions = func(i int) []widgets.RowAction { return thisRef.rowActions(at(i)) }
	l.RowPaint = func(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
		return thisRef.paintRow(ctx, b, at(i), st)
	}
	l.SetAccessibleName(name)
	return l
}

func (thisRef *GUI) buildSidebar() widget.Component {
	thisRef.channelList = thisRef.sideListOf("Channels", func() int { return 0 })
	thisRef.dmList = thisRef.sideListOf("Direct messages", func() int { return thisRef.dmStart })
	pane := func(c widget.Component) widget.Component {
		column := widgets.NewColumn().WithGap(0).WithPadding(6, 6, 6, 6)
		column.AddFlex(c, 1)
		return column
	}
	thisRef.panes = widgets.NewStack(pane(thisRef.dmList), pane(thisRef.channelList), pane(thisRef.buildSearchPane()))
	row := widgets.NewRow().WithGap(0)
	row.Add(thisRef.buildRail())
	row.AddFlex(thisRef.panes, 1)
	return newGround(row)
}

// rowActions are a row's buttons: a header's + (and explore for the
// channels), always shown; a channel's bell, on the row under the pointer
// or the current one.
func (thisRef *GUI) rowActions(i int) []widgets.RowAction {
	if i < 0 || i >= len(thisRef.rows) {
		return nil
	}
	row := thisRef.rows[i]
	switch {
	case row.section == sectionChannels:
		return []widgets.RowAction{{Icon: style.IconPlus, Tip: "New channel (Ctrl+N)", Always: true, OnClick: func() { thisRef.newChannel("") }},
			{Icon: style.IconCompass, Tip: "Browse channels (Ctrl+Shift+J)", Always: true, OnClick: thisRef.openExplore}}
	case row.section == sectionGroup:
		group := row.groupID
		return []widgets.RowAction{{Icon: style.IconPlus, Tip: "New channel in " + row.title, Always: true, OnClick: func() { thisRef.newChannel(group) }}}
	case row.section == sectionDirect:
		return []widgets.RowAction{{Icon: style.IconPlus, Tip: "New direct message (Ctrl+O)", Always: true, OnClick: thisRef.newDirect}}
	case row.channel == nil || !row.channel.Member:
		return nil
	}
	c := row.channel
	name := "#" + c.Name
	if c.Direct {
		name = thisRef.directName(c)
	}
	id := c.ID
	level, icon, tip := chatapi.NotifyNone, style.IconBellOff, "Mute "+name+": no notifications, dimmed in the list"
	if thisRef.state.Prefs.Level(c.ID) == chatapi.NotifyNone {
		level, icon, tip = chatapi.NotifyDefault, style.IconBell, "Unmute "+name
	}
	return []widgets.RowAction{{Icon: icon, Tip: tip, OnClick: func() {
		thisRef.background(func(ctx context.Context) error {
			return thisRef.client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: id, Level: level})
		}, "Not changed", "")
	}}}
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
	thisRef.dmStart = len(thisRef.rows)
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
	thisRef.channelList.Count, thisRef.dmList.Count = thisRef.dmStart, len(thisRef.rows)-thisRef.dmStart
	thisRef.channelList.Selected, thisRef.dmList.Selected = -1, -1
	for i, row := range thisRef.rows {
		if row.channel != nil && row.channel.ID == thisRef.channel && thisRef.view == viewChat {
			if i < thisRef.dmStart {
				thisRef.channelList.Selected = i
			} else {
				thisRef.dmList.Selected = i - thisRef.dmStart
			}
		}
	}
	for _, l := range []*widgets.ListView{thisRef.channelList, thisRef.dmList} {
		l.RequestLayout()
		l.Invalidate()
	}
	thisRef.drawRail()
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
		drawAvatar(ctx, lk, paint2d.XYWH(x-d(2), mid-size/2, size, size), name, key, state, ground)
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

// --- the user's own button

// meCard is the user's avatar in the title bar, before Admin (the owner,
// 2026-11-16): their initials with their presence (do not disturb red); its
// tip and name say who and how they stand ("Do not disturb · until 14:30").
// A click opens their status and account.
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
	return paint2d.Pt(dip(thisRef, 34), dip(thisRef, 30))
}

func (thisRef *meCard) Arrange(r paint2d.Rect) { thisRef.SetBounds(r) }

func (thisRef *meCard) Paint(ctx *paint2d.Context) {
	lk := thisRef.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	g := thisRef.gui
	b := thisRef.LocalBounds()
	if thisRef.hovered {
		ctx.DrawRoundRect(b, d(6), d(6), paint2d.Fill(palette.Text.WithAlpha(0.08)))
	}
	me := g.state.Me
	state := g.presence[me.ID]
	if state == "" {
		state = chatapi.PresenceOnline
	}
	if live.QuietWords(g.state.Prefs, time.Now()) != "" {
		state = chatapi.PresenceBusy
	}
	size := min(b.Dx(), b.Dy()) - d(6)
	ground := palette.Background
	drawAvatar(ctx, lk, paint2d.XYWH(b.Min.X+(b.Dx()-size)/2, b.Min.Y+(b.Dy()-size)/2, size, size), nameOf(me), me.ID, state, ground)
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

func (thisRef *meCard) Tooltip() string {
	return nameOf(thisRef.gui.state.Me) + " · " + thisRef.status() + ": your status and account"
}

func (thisRef *meCard) FocusOnClick() bool { return false }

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
