package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// Making and finding conversations: New channel (+ on the channels' or a
// group's header, Ctrl+N), Browse channels (explore, Ctrl+Shift+J) in the
// conversation's place, New direct message (+ on its header, Ctrl+O).

type exploreState struct {
	exploreView  *widgets.FlexBox
	exploreQuery *widgets.TextField
	exploreShow  *widgets.Segmented
	exploreList  *clickList
	exploreRows  []*clientapi.Channel
	exploreNone  *widgets.Label
	exploreJoin  *widgets.Button
	exploreHover *exploreList
	directory    map[string]chatapi.DirectoryEntry // the server's directory: members and last activity of each channel
}

// channelSlug is a channel's name as typed made one: lower case, words
// joined by dashes ("Customer Feedback" -> "customer-feedback").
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

// newChannel asks for a channel: its name (made a slug as typed, an
// existing one said), what it is for, who can find it, how conversations
// work, its group (the section whose + was pressed), people to add.
func (thisRef *GUI) newChannel(groupID string) {
	if !thisRef.state.Known {
		return
	}
	name := widgets.NewTextField("", "e.g. #customer-feedback", nil)
	name.SetAccessibleName("Channel name")
	exists := widgets.NewLabel("")
	exists.Tone, exists.Scale = widgets.ToneWarning, 0.9
	exists.SetVisible(false)
	slug := widgets.NewLabel("")
	slug.Tone, slug.Scale = widgets.ToneMuted, 0.9
	name.OnChange = func(typed string) {
		s := channelSlug(typed)
		slug.SetText("")
		if s != "" {
			slug.SetText("#" + s)
		}
		found := false
		for _, c := range thisRef.state.Channels {
			if !c.Direct && c.Name == s {
				found = true
			}
		}
		exists.SetText("#" + s + " exists: Browse channels opens it.")
		exists.SetVisible(found)
		exists.RequestLayout()
	}
	purpose := widgets.NewTextField("", "What it's for (optional)", nil)
	purpose.SetAccessibleName("Purpose")
	who := widgets.NewSegmented([]string{"Public", "Private"}, 0, nil)
	who.SetAccessibleName("Who can find it")
	whoLine := widgets.NewLabel("Public: anyone in the org can browse and join it.")
	whoLine.Tone, whoLine.Scale = widgets.ToneMuted, 0.9
	who.OnChange = func(i int) {
		whoLine.SetText([...]string{"Public: anyone in the org can browse and join it.", "Private: only the people added see it."}[i])
	}
	mode := widgets.NewChoiceCards([]widgets.Choice{
		{Icon: style.IconThreads, Title: "Threads", Line: "Messages flow; any message can start a thread."},
		{Icon: style.IconHash, Title: "Topics", Line: "Every message belongs to a named topic, like a ticket."},
	}, 0, nil)
	mode.SetAccessibleName("How conversations work")
	groups := []string{"No group"}
	at := 0
	for i, g := range thisRef.state.Groups {
		groups = append(groups, g.Name)
		if g.ID == groupID {
			at = i + 1
		}
	}
	group := widgets.NewComboBox(groups, at, nil)
	group.SetAccessibleName("Group")
	people := widgets.NewTokenField("@handle, @handle", nil)
	people.SetAccessibleName("Add people")
	people.Suggest = func(typed string) []widgets.Suggestion { return thisRef.suggestPeople(typed, nil) }
	create := func() {
		channel := chatapi.NewChannel{Name: channelSlug(name.Text), Purpose: strings.TrimSpace(purpose.Text), Private: who.Selected == 1, Topics: chatapi.TopicsOptional}
		if mode.Selected == 1 {
			channel.Topics = chatapi.TopicsRequired
		}
		if i := group.Selected; i > 0 && i <= len(thisRef.state.Groups) {
			channel.GroupID = thisRef.state.Groups[i-1].ID
		}
		if channel.Name == "" {
			thisRef.focus(name)
			return
		}
		ids, unknown := thisRef.handlesToIDs(append(people.Tokens(), people.Pending()))
		if len(unknown) > 0 {
			thisRef.toast("No one is " + strings.Join(unknown, ", "))
			return
		}
		thisRef.close()
		go func() {
			made, err := thisRef.client.CreateChannel(thisRef.ctx, channel)
			if err == nil && len(ids) > 0 {
				err = thisRef.client.AddMembers(thisRef.ctx, chatapi.Members{ChannelID: made.ID, UserIDs: ids})
			}
			thisRef.post(func() {
				if err != nil {
					thisRef.toast("Not made: " + reason(err))
					if made.ID == "" {
						return
					}
				}
				thisRef.reloadUntil(thisRef.known(made.ID, true), func() { thisRef.openChannel(made.ID); thisRef.composer.RequestFocus() })
			})
		}()
	}
	name.OnSubmit = func(string) { create() }
	body := widgets.NewColumn(
		labelled("Name", widgets.NewColumn(name, slug, exists).WithGap(4)),
		labelled("What it's for", purpose),
		labelled("Who can find it", widgets.NewColumn(who, whoLine).WithGap(4)),
		labelled("How conversations work", mode),
		labelled("Group", group),
		labelled("Add people (optional)", people),
	).WithGap(14)
	createButton := widgets.NewButton("Create", create)
	createButton.Primary = true
	thisRef.dialog("New channel", widgets.NewWidthBox(460, body), name, widgets.NewButton("Cancel", thisRef.close), createButton)
}

// handlesToIDs finds people by their handles ("@bob", "bob"), saying the
// handles no one has.
func (thisRef *GUI) handlesToIDs(handles []string) (ids, unknown []string) {
	for _, typed := range handles {
		for _, handle := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' }) {
			handle = strings.TrimPrefix(handle, "@")
			found := ""
			for id, user := range thisRef.handles {
				if strings.EqualFold(user.Handle, handle) {
					found = id
				}
			}
			if found == "" {
				unknown = append(unknown, "@"+handle)
			} else if !slices.Contains(ids, found) {
				ids = append(ids, found)
			}
		}
	}
	return ids, unknown
}

// --- browsing

func (thisRef *GUI) buildExplore() widget.Component {
	title := widgets.NewTitle("Browse channels")
	closeButton := widgets.NewFlatIconButton(style.IconClose, "Back to the conversation (Escape)", func() { thisRef.back() })
	closeButton.SetFocusOnClick(false)
	head := widgets.NewRow().WithGap(8).WithAlign(layout.AlignCenter)
	head.AddFlex(title, 1)
	head.Add(closeButton)
	header := widgets.NewBox(widgets.BackgroundField, widgets.NewHeightBox(52, head)).WithPadding(18, 0, 10, 0).WithRules(style.EdgeBottom)
	thisRef.exploreQuery = widgets.NewTextField("", "Find a channel by its name or purpose", nil)
	thisRef.exploreQuery.SetAccessibleName("Find a channel")
	thisRef.exploreQuery.OnChange = func(string) { thisRef.drawExplore() }
	thisRef.exploreQuery.OnSubmit = func(string) {
		if thisRef.exploreList.Count > 0 {
			thisRef.exploreOpen(max(thisRef.exploreList.Selected, 0))
		}
	}
	thisRef.exploreShow = widgets.NewSegmented([]string{"All", "Not joined", "Joined", "Archived"}, 0, func(int) { thisRef.drawExplore() })
	thisRef.exploreShow.SetAccessibleName("Show")
	thisRef.exploreList = newClickList(thisRef.exploreText, thisRef.exploreOpen)
	l := thisRef.exploreList
	l.Frameless, l.RowHeight, l.DisableTypeAhead = true, 64, true
	l.RowPaint = thisRef.paintExplore
	l.SetAccessibleName("Channels to browse")
	thisRef.exploreNone = widgets.NewLabel("")
	thisRef.exploreNone.Tone, thisRef.exploreNone.Wrap = widgets.ToneMuted, true
	thisRef.exploreJoin = widgets.NewButton("Join", nil)
	thisRef.exploreJoin.Primary = true
	thisRef.exploreHover = newExploreList(thisRef)
	top := widgets.NewColumn(thisRef.exploreQuery, widgets.NewRow(thisRef.exploreShow), thisRef.exploreNone).WithGap(10).WithPadding(18, 14, 18, 8)
	body := widgets.NewColumn(top).WithGap(0)
	body.AddFlex(thisRef.exploreHover, 1)
	thisRef.exploreView = widgets.NewColumn(header).WithGap(0)
	thisRef.exploreView.AddFlex(widgets.NewBox(widgets.BackgroundField, body), 1)
	return thisRef.exploreView
}

// openExplore puts Browse channels in the conversation's place.
func (thisRef *GUI) openExplore() {
	if !thisRef.state.Known {
		return
	}
	thisRef.saveDraft()
	thisRef.showPanel(panelNone)
	thisRef.showView(viewExplore)
	thisRef.exploreQuery.SetText("")
	thisRef.drawExplore()
	go func() {
		entries, err := thisRef.client.Directory(thisRef.ctx, chatapi.DirectoryQuery{Archived: true, Limit: 1000})
		if err != nil {
			return
		}
		thisRef.post(func() {
			thisRef.directory = map[string]chatapi.DirectoryEntry{}
			for _, e := range entries {
				thisRef.directory[e.Channel.ID] = e
			}
			thisRef.exploreList.Invalidate()
		})
	}()
	thisRef.drawSidebar()
	thisRef.focus(thisRef.exploreQuery)
}

func (thisRef *GUI) drawExplore() {
	query := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(thisRef.exploreQuery.Text, "#")))
	show := thisRef.exploreShow.Selected
	thisRef.exploreRows = thisRef.exploreRows[:0]
	for i := range thisRef.state.Channels {
		c := &thisRef.state.Channels[i]
		if c.Direct || c.Private && !c.Member {
			continue
		}
		switch {
		case show == 0 && c.Archived, show == 1 && (c.Member || c.Archived), show == 2 && (!c.Member || c.Archived), show == 3 && !c.Archived:
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(c.Name+" "+c.Purpose), query) {
			continue
		}
		thisRef.exploreRows = append(thisRef.exploreRows, c)
	}
	slices.SortFunc(thisRef.exploreRows, func(a, b *clientapi.Channel) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	l := thisRef.exploreList
	l.Count = len(thisRef.exploreRows)
	l.Selected = min(max(l.Selected, 0), l.Count-1)
	none := ""
	if l.Count == 0 {
		none = "No channels here."
		if query != "" {
			none = "No channels match “" + query + "”. New channel (+ in the sidebar, Ctrl+N) makes #" + channelSlug(query) + "."
		}
	}
	thisRef.exploreNone.SetText(none)
	thisRef.exploreNone.SetVisible(none != "")
	l.RequestLayout()
	l.Invalidate()
	thisRef.exploreHover.place()
}

func (thisRef *GUI) exploreText(i int) string {
	if i >= len(thisRef.exploreRows) {
		return ""
	}
	c := thisRef.exploreRows[i]
	text := "# " + c.Name
	if c.Purpose != "" {
		text += ", " + c.Purpose
	}
	if c.Member {
		text += ", joined"
	}
	return text
}

// exploreOpen previews a channel (or opens one the user is in).
func (thisRef *GUI) exploreOpen(i int) {
	if i < 0 || i >= len(thisRef.exploreRows) {
		return
	}
	thisRef.openChannel(thisRef.exploreRows[i].ID)
	thisRef.composer.RequestFocus()
}

func (thisRef *GUI) paintExplore(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.exploreRows) {
		return true
	}
	c := thisRef.exploreRows[i]
	lk := thisRef.exploreList.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	card := paint2d.XYWH(b.Min.X+d(18), b.Min.Y+d(4), b.Dx()-d(36), b.Dy()-d(8))
	fill := palette.Field
	if st.Hovered() || st.Checked() {
		fill = palette.Field.Lerp(palette.Accent, 0.06)
	}
	ctx.DrawRoundRect(card, d(8), d(8), paint2d.Fill(fill))
	ctx.DrawRoundRect(card.Inset(d(0.5)), d(8), d(8), paint2d.StrokePaint(palette.Border, d(1)))
	name, small := face(lk, style.WeightBold, 1.02), face(lk, style.WeightRegular, 0.88)
	x, right := card.Min.X+d(14), card.Max.X-d(110)
	top := card.Min.Y + (card.Dy()-name.Height()-small.Height()-d(3))/2
	title := "# " + c.Name
	if c.Private {
		title = "🔒 " + c.Name
	}
	name.Draw(ctx, name.Fit(title, right-x), paint2d.Pt(x, top), palette.Text)
	var line []string
	if c.Purpose != "" {
		line = append(line, c.Purpose)
	}
	n := len(c.Members)
	if e, ok := thisRef.directory[c.ID]; ok {
		n = e.Members
	}
	if n > 0 {
		line = append(line, fmt.Sprintf("%d %s", n, plural(n, "member", "members")))
	}
	if e, ok := thisRef.directory[c.ID]; ok && !e.LastActive.IsZero() {
		line = append(line, "active "+live.Ago(e.LastActive, time.Now()))
	}
	if g := thisRef.groupName(c.GroupID); g != "" {
		line = append(line, g)
	}
	if c.Topics == chatapi.TopicsRequired {
		line = append(line, "topics")
	}
	if c.Bridge != "" {
		line = append(line, "⇄ "+platformName(c.Bridge))
	}
	small.Draw(ctx, small.Fit(strings.Join(line, " · "), right-x), paint2d.Pt(x, top+name.Height()+d(3)), palette.TextMuted)
	if c.Member && i != thisRef.exploreHover.row {
		tag := face(lk, style.WeightBold, 0.86)
		text := "Joined ✓"
		tag.Draw(ctx, text, paint2d.Pt(card.Max.X-d(14)-tag.Advance(text), card.Min.Y+(card.Dy()-tag.Height())/2), palette.Success)
	}
	return true
}

func (thisRef *GUI) groupName(id string) string {
	for _, g := range thisRef.state.Groups {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

// exploreList is Browse's list with a Join (or Open) button over the card
// under the pointer, else the one selected.
type exploreList struct {
	widget.Base
	gui    *GUI
	button *widgets.Button
	row    int
}

func newExploreList(g *GUI) *exploreList {
	e := &exploreList{gui: g, row: -1}
	e.Init(e)
	e.Add(g.exploreList)
	e.button = g.exploreJoin
	e.Add(e.button)
	g.exploreList.OnHover = func(int) { e.place() }
	g.exploreList.OnSelect = func(int) { e.place() }
	e.button.OnClick = e.press
	return e
}

func (thisRef *exploreList) place() {
	if b := thisRef.Bounds(); !b.Empty() {
		thisRef.Arrange(b)
	}
	thisRef.Invalidate()
}

func (thisRef *exploreList) press() {
	g := thisRef.gui
	if thisRef.row < 0 || thisRef.row >= len(g.exploreRows) {
		return
	}
	c := g.exploreRows[thisRef.row]
	if c.Member {
		g.openChannel(c.ID)
		return
	}
	id, name := c.ID, c.Name
	go func() {
		err := g.client.JoinChannel(g.ctx, id)
		g.post(func() {
			if err != nil {
				g.toast("Not joined: " + reason(err))
				return
			}
			g.reloadUntil(g.known(id, true), func() { g.openChannel(id); g.told("You joined #" + name + "."); g.composer.RequestFocus() })
		})
	}()
}

func (thisRef *exploreList) Measure(c layout.Constraints) paint2d.Point {
	return thisRef.gui.exploreList.Measure(c)
}

func (thisRef *exploreList) Arrange(b paint2d.Rect) {
	thisRef.SetBounds(b)
	g := thisRef.gui
	g.exploreList.Arrange(paint2d.XYWH(0, 0, b.Dx(), b.Dy()))
	row := g.exploreList.HoverIndex()
	if row < 0 && thisRef.button.Hovered() {
		row = thisRef.row
	}
	if row < 0 {
		row = g.exploreList.Selected
	}
	r := g.exploreList.RowRect(row)
	thisRef.row = -1
	if row < 0 || row >= len(g.exploreRows) || r.Empty() {
		thisRef.button.SetVisible(false)
		thisRef.button.Arrange(paint2d.Rect{})
		return
	}
	thisRef.row = row
	c := g.exploreRows[row]
	thisRef.button.Text = "Join"
	thisRef.button.Tip = "Join #" + c.Name
	if c.Member {
		thisRef.button.Text, thisRef.button.Tip = "Open", "Open #"+c.Name
	}
	thisRef.button.SetAccessibleName(thisRef.button.Tip)
	size := thisRef.button.Measure(layout.Loose(r.Dx(), r.Dy()))
	thisRef.button.SetVisible(true)
	thisRef.button.Arrange(paint2d.XYWH(r.Max.X-size.X-dip(thisRef, 32), r.Min.Y+(r.Dy()-size.Y)/2, size.X, size.Y))
}

func (thisRef *exploreList) Paint(*paint2d.Context) {}

// --- direct messages

// newDirect opens New message: the people to write to, the org's people
// listed (with their presence) and found as typed; Open goes to the
// conversation with them, made when it is new.
func (thisRef *GUI) newDirect() {
	if !thisRef.state.Known {
		return
	}
	thisRef.pickPeople("New message", "Open", nil, thisRef.openDirect)
}

// pickPeople asks for people: a field of handles, and the org's people
// (those keep says, all when nil) under it, filtered as typed; a click on
// one adds them. then is given their IDs.
func (thisRef *GUI) pickPeople(title, action string, keep func(chatapi.User) bool, then func([]string)) {
	field := widgets.NewTokenField("@handle, @handle", nil)
	field.SetAccessibleName("People")
	field.Suggest = func(typed string) []widgets.Suggestion { return thisRef.suggestPeople(typed, keep) }
	var shown []chatapi.User
	list := newClickList(func(i int) string {
		if i < len(shown) {
			return nameOf(shown[i]) + ", @" + shown[i].Handle + ", " + live.Words(thisRef.presence[shown[i].ID])
		}
		return ""
	}, nil)
	list.Frameless, list.RowHeight = true, 44
	list.RowPaint = func(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
		if i < len(shown) {
			thisRef.paintPerson(ctx, list.Look(), b, shown[i], st)
		}
		return true
	}
	list.SetAccessibleName("People of the org")
	fill := func() {
		typed := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(field.Pending()), "@"))
		shown = shown[:0]
		for _, u := range thisRef.people() {
			if keep != nil && !keep(u) || slices.ContainsFunc(field.Tokens(), func(t string) bool { return strings.EqualFold(strings.TrimPrefix(t, "@"), u.Handle) }) {
				continue
			}
			if typed == "" || strings.Contains(strings.ToLower(nameOf(u)+" "+u.Handle), typed) {
				shown = append(shown, u)
			}
		}
		list.Count, list.Selected = len(shown), -1
		list.RequestLayout()
		list.Invalidate()
	}
	field.Editor().OnChange = func(string) { fill() }
	field.OnChange = func([]string) { fill() }
	list.OnActivate = func(i int) {
		if i >= 0 && i < len(shown) {
			field.Editor().SetText("")
			field.AddToken("@" + shown[i].Handle)
			thisRef.focus(field.Editor())
		}
	}
	start := func() {
		ids, unknown := thisRef.handlesToIDs(append(field.Tokens(), field.Pending()))
		if len(unknown) > 0 {
			thisRef.toast("No one is " + strings.Join(unknown, ", "))
			return
		}
		if len(ids) == 0 {
			return
		}
		thisRef.close()
		then(ids)
	}
	field.OnSubmit = start
	fill()
	note := widgets.NewLabel("Type a name or handle; Return opens.")
	note.Tone, note.Scale = widgets.ToneMuted, 0.9
	body := widgets.NewColumn(field, note, widgets.NewHeightBox(260, list)).WithGap(8)
	open := widgets.NewButton(action, start)
	open.Primary = true
	thisRef.dialog(title, widgets.NewWidthBox(440, body), field.Editor(), widgets.NewButton("Cancel", thisRef.close), open)
}

// openDirect opens the direct conversation with people, made when new.
func (thisRef *GUI) openDirect(ids []string) {
	go func() {
		channel, err := thisRef.client.OpenDirect(thisRef.ctx, ids)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Not opened: " + reason(err))
				return
			}
			thisRef.reloadUntil(thisRef.known(channel.ID, false), func() { thisRef.openChannel(channel.ID); thisRef.composer.RequestFocus() })
		})
	}()
}

var _ = context.Background

// suggestPeople are the people whose name or handle has what is typed, for
// a people field's drop-down (goframework R272): their handle, name and
// presence.
func (thisRef *GUI) suggestPeople(typed string, keep func(chatapi.User) bool) []widgets.Suggestion {
	typed = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(typed), "@"))
	if typed == "" {
		return nil
	}
	var out []widgets.Suggestion
	for _, u := range thisRef.people() {
		if keep != nil && !keep(u) || !strings.Contains(strings.ToLower(nameOf(u)+" "+u.Handle), typed) {
			continue
		}
		out = append(out, widgets.Suggestion{Text: "@" + u.Handle, Label: nameOf(u), Detail: "@" + u.Handle + " · " + live.Words(thisRef.presence[u.ID]), Icon: style.IconUser})
		if len(out) == 8 {
			break
		}
	}
	return out
}
