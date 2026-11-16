package gui

import (
	"fmt"
	"slices"
	"strings"

	widgets "goframework.io/desktop-ui-widgets"
	wtranscript "goframework.io/desktop-ui-widgets/transcript"
	"goframework.io/desktop-ui/a11y"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// entry is one row of the transcript: a message, a message on its way,
// or a line of the transcript's own.
type entry struct {
	id     string // the message's, to select it; "" for a row that cannot be
	key    string // a message on its way's: "outbox:" and its client ID
	userID string // the author's, for the avatar's colour
	author string
	meta   string // after the name: "@handle · 15:04"
	tag    string // a topic's title, beside the name
	text   string
	// markdown: the text is read as Markdown (bold, code, links, quotes,
	// lists); else drawn as it is.
	markdown bool
	edited   bool // "(edited)", a link to the earlier texts
	muted    bool // a pending or deleted message
	public   bool // sent to a bridged platform: an orange edge
	notes    []wtranscript.Line
	tail     []wtranscript.Line // notes under the reactions: a thread's replies, who has seen it
	grouped  bool               // the author's previous message is just above: no header
	root     bool               // a thread's first message, drawn with a rule under it
	mention  bool               // it mentions the user: marked at its side
	// reactions are drawn as chips on a line of their own under the
	// notes: a click toggles one, + adds another.
	reactions []reactionChip
}

// reactionChip is an emoji on a message, how many reacted with it, whether
// the user did, and who did (its tooltip).
type reactionChip struct {
	emoji string
	count int
	mine  bool
	who   string
}

// chipBox is where a chip was drawn, in the transcript's coordinates.
type chipBox struct {
	box   paint2d.Rect
	emoji string // "" for the + chip
	tip   string
}

// note is the entry's notes as plain text (for tests and screen readers).
func (thisRef entry) note() string {
	var lines []string
	for _, line := range append(slices.Clone(thisRef.notes), thisRef.tail...) {
		var words []string
		for _, span := range line.Spans {
			words = append(words, span.Text)
		}
		lines = append(lines, strings.TrimSpace(strings.Join(words, "")))
	}
	return strings.Join(lines, "\n")
}

// transcript shows a conversation's messages as chat apps do:
// desktop-ui-widgets' Transcript, an entry a message, an avatar and a name
// over each author's run of messages. With the focus, Up and Down select
// a message and Return opens its thread; a link clicked is followed. It
// keeps where it drew each entry and which is under the pointer, for the
// hover bar (the app-side stand-in for the redesign's F1 request).
type transcript struct {
	*wtranscript.Transcript
	entries []entry
	byKey   map[string]entry
	boxes   map[string]paint2d.Rect // where each entry in sight was drawn, in the transcript's coordinates
	hover   string                  // the entry under the pointer
	onHover func()
	tip     func(link string) string
	chips   map[string][]chipBox // each entry's reaction chips, where drawn
	chipAt  *chipBox             // the chip under the pointer
	pressed *chipBox
	onChip  func(key, emoji string, anchor paint2d.Rect)
}

// Design lengths, at 1x; style.Dip scales them.
const (
	markWidth  = 3  // a mention's mark, at the gutter's left
	markGap    = 13 // between it and the avatar
	avatarSize = 36 // the avatar, a rounded square
	avatarGap  = 10 // between it and the text
	rowGap     = 14 // above an author's run of messages
	groupedGap = 2  // above a message of the run
	ruleGap    = 6  // between a thread's first message and its rule
)

func newTranscript() *transcript {
	t := &transcript{Transcript: wtranscript.New(), byKey: map[string]entry{}, boxes: map[string]paint2d.Rect{}, chips: map[string][]chipBox{}}
	t.Init(t) // the window asks this type for the pointer and the tips
	t.HeaderAbove = true
	t.MarkdownBreaks = true // a message's lines as they were typed
	t.Gutter = markWidth + markGap + avatarSize + avatarGap
	t.EntryPaint = t.paintEntry
	return t
}

func (thisRef *transcript) setEntries(entries []entry, empty string) {
	thisRef.entries, thisRef.Empty = entries, empty
	clear(thisRef.byKey)
	shown := make([]wtranscript.Entry, 0, len(entries))
	for i, e := range entries {
		shown = append(shown, thisRef.entryOf(e, i == 0))
		if key := keyOf(e); key != "" {
			thisRef.byKey[key] = e
		}
	}
	thisRef.SetEntries(shown)
}

func keyOf(e entry) string {
	if e.id != "" {
		return e.id
	}
	return e.key
}

// entryOf is an entry as the Transcript shows it: its header (name, meta,
// tag, "(edited)") above its text, its notes under it.
func (thisRef *transcript) entryOf(e entry, first bool) wtranscript.Entry {
	shown := wtranscript.Entry{Key: keyOf(e), Space: rowGap}
	if first {
		shown.Space = 4
	}
	edited := wtranscript.Span{Text: "(edited)", Tone: widgets.ToneMuted, Link: "history:" + e.id}
	var notes []wtranscript.Line
	if e.grouped {
		shown.Space = groupedGap
		if e.edited {
			notes = append(notes, wtranscript.Line{Spans: []wtranscript.Span{edited}})
		}
	} else if e.author != "" {
		shown.Header = []wtranscript.Span{{Text: e.author, Bold: true}, {Text: "  " + e.meta, Tone: widgets.ToneMuted}}
		if e.tag != "" {
			shown.Header = append(shown.Header, wtranscript.Span{Text: "  in " + e.tag, Tone: widgets.ToneMuted, Italic: true})
		}
		if e.edited {
			shown.Header = append(shown.Header, wtranscript.Span{Text: "  "}, edited)
		}
	}
	tone := widgets.ToneNormal
	if e.muted {
		tone = widgets.ToneMuted
	}
	if e.markdown {
		shown.Markdown, shown.MarkdownStyle = e.text, wtranscript.Span{Tone: tone}
	} else if e.text != "" {
		shown.Body = wtranscript.Text(e.text, tone)
	}
	shown.Notes = append(notes, e.notes...)
	if len(e.reactions) > 0 {
		shown.Notes = append(shown.Notes, wtranscript.Line{Spans: []wtranscript.Span{{Text: " "}}}) // the chips' line
	}
	shown.Notes = append(shown.Notes, e.tail...)
	if e.root {
		shown.Notes = append(shown.Notes, wtranscript.Line{}) // room for the rule under it
	}
	return shown
}

// Paint draws the entries, noting where each was drawn.
func (thisRef *transcript) Paint(ctx *paint2d.Context) {
	clear(thisRef.boxes)
	clear(thisRef.chips)
	thisRef.Transcript.Paint(ctx)
}

// paintEntry draws beside an entry's text: a mention's mark down its
// side, the author's avatar by the header, a rule under a thread's first
// message.
func (thisRef *transcript) paintEntry(ctx *paint2d.Context, shown wtranscript.Entry, box paint2d.Rect, selected bool) {
	thisRef.boxes[shown.Key] = box
	e, ok := thisRef.byKey[shown.Key]
	if !ok {
		return
	}
	lk := thisRef.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	if shown.Key == thisRef.hover && !selected {
		ctx.DrawRect(paint2d.XYWH(box.Min.X, box.Min.Y-d(2), thisRef.LocalBounds().Dx(), box.Dy()+d(4)), paint2d.Fill(palette.Text.WithAlpha(0.035)))
	}
	switch {
	case e.mention:
		ctx.DrawRect(paint2d.XYWH(box.Min.X, box.Min.Y, d(markWidth), box.Dy()), paint2d.Fill(palette.Warning))
	case e.public:
		ctx.DrawRect(paint2d.XYWH(box.Min.X, box.Min.Y, d(markWidth), box.Dy()), paint2d.Fill(palette.Warning.WithAlpha(0.6)))
	}
	if len(shown.Header) > 0 {
		av := d(avatarSize)
		square := paint2d.XYWH(box.Min.X+d(markWidth+markGap), box.Min.Y+d(1), av, av)
		ctx.DrawRoundRect(square, d(8), d(8), paint2d.Fill(parseColor(avatarColor(e.userID), palette.Accent)))
		f := face(lk, style.WeightBold, 1.05)
		mark := initials(e.author)
		f.Draw(ctx, mark, paint2d.Pt(square.Min.X+(av-f.Advance(mark))/2, square.Min.Y+(av-f.Height())/2), paint2d.RGB(1, 1, 1))
	}
	if e.root {
		y := box.Max.Y - d(ruleGap)
		ctx.DrawRect(paint2d.XYWH(box.Min.X, y, box.Dx(), d(1)), paint2d.Fill(palette.Border))
	}
	if len(e.reactions) > 0 {
		thisRef.paintChips(ctx, shown.Key, e, box)
	}
}

// paintChips draws an entry's reactions on the line kept for them: a pill
// each (the user's in the accent), and + to add one.
func (thisRef *transcript) paintChips(ctx *paint2d.Context, key string, e entry, box paint2d.Rect) {
	lk := thisRef.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	lineH := max(lk.Font().Height(), lk.BoldFont().Height())
	bottom := box.Max.Y - float32(len(e.tail))*lineH
	if e.root {
		bottom -= lineH
	}
	h := lineH + d(4)
	y := bottom - lineH + (lineH-h)/2
	x := box.Min.X + thisRef.Gutter*style.LookScale(lk)
	f := face(lk, style.WeightRegular, 0.95)
	bold := face(lk, style.WeightBold, 0.95)
	chips := append(slices.Clone(e.reactions), reactionChip{})
	for _, c := range chips {
		text, tip := fmt.Sprintf("%s %d", c.emoji, c.count), c.who
		if c.emoji == "" {
			text, tip = "+", "Add a reaction"
		}
		ink, fill, edge := palette.TextMuted, palette.Text.WithAlpha(0.05), palette.Border
		use := f
		if c.mine {
			ink, fill, edge, use = palette.Accent, palette.Accent.WithAlpha(0.12), palette.Accent.WithAlpha(0.55), bold
		}
		w := use.Advance(text) + d(14)
		if c.emoji != "" {
			// an emoji drawn by a fallback face can be wider than the
			// face measures it
			w = max(use.Advance(c.emoji), use.Height()*1.15) + d(5) + use.Advance(fmt.Sprint(c.count)) + d(14)
		}
		r := paint2d.XYWH(x, y, w, h)
		if hot := thisRef.chipAt; hot != nil && hot.box == r {
			fill = fill.Lerp(palette.Text, 0.06)
		}
		ctx.DrawRoundRect(r, h/2, h/2, paint2d.Fill(fill))
		ctx.DrawRoundRect(inset(r, d(0.5), d(0.5)), h/2, h/2, paint2d.StrokePaint(edge, d(1)))
		if c.emoji == "" {
			use.Draw(ctx, text, paint2d.Pt(r.Min.X+d(7), r.Min.Y+(h-use.Height())/2), ink)
		} else {
			count := fmt.Sprint(c.count)
			use.Draw(ctx, c.emoji, paint2d.Pt(r.Min.X+d(7), r.Min.Y+(h-use.Height())/2), palette.Text)
			use.Draw(ctx, count, paint2d.Pt(r.Max.X-d(7)-use.Advance(count), r.Min.Y+(h-use.Height())/2), ink)
		}
		thisRef.chips[key] = append(thisRef.chips[key], chipBox{box: r, emoji: c.emoji, tip: tip})
		x += w + d(5)
	}
}

// chipUnder is the reaction chip at p, or nil.
func (thisRef *transcript) chipUnder(p paint2d.Point) *chipBox {
	for key := range thisRef.chips {
		for i := range thisRef.chips[key] {
			if c := &thisRef.chips[key][i]; c.box.Contains(p) {
				return c
			}
		}
	}
	return nil
}

func (thisRef *transcript) chipKey(c *chipBox) string {
	for key, chips := range thisRef.chips {
		for i := range chips {
			if &chips[i] == c {
				return key
			}
		}
	}
	return ""
}

func (thisRef *transcript) MousePress(e widget.MouseEvent) bool {
	if c := thisRef.chipUnder(e.Pos); c != nil && e.Button == platform.ButtonLeft {
		thisRef.pressed = c
		return true
	}
	thisRef.pressed = nil
	return thisRef.Transcript.MousePress(e)
}

func (thisRef *transcript) MouseRelease(e widget.MouseEvent) bool {
	if p := thisRef.pressed; p != nil {
		thisRef.pressed = nil
		if c := thisRef.chipUnder(e.Pos); c != nil && c.box == p.box && thisRef.onChip != nil {
			o := widget.DeviceOrigin(thisRef)
			thisRef.onChip(thisRef.chipKey(c), c.emoji, paint2d.XYWH(o.X+c.box.Min.X, o.Y+c.box.Min.Y, c.box.Dx(), c.box.Dy()))
		}
		return true
	}
	return thisRef.Transcript.MouseRelease(e)
}

func (thisRef *transcript) CursorAt(p paint2d.Point) platform.Cursor {
	if thisRef.chipUnder(p) != nil {
		return platform.CursorPointer
	}
	return thisRef.Transcript.CursorAt(p)
}

// keyAt is the entry drawn at p, or "".
func (thisRef *transcript) keyAt(p paint2d.Point) string {
	width := thisRef.LocalBounds().Dx()
	for key, box := range thisRef.boxes {
		if p.Y >= box.Min.Y-2 && p.Y < box.Max.Y+2 && p.X >= 0 && p.X < width {
			return key
		}
	}
	return ""
}

func (thisRef *transcript) setHover(key string) {
	if key == thisRef.hover {
		return
	}
	thisRef.hover = key
	thisRef.Invalidate()
	if thisRef.onHover != nil {
		thisRef.onHover()
	}
}

func (thisRef *transcript) MouseMove(e widget.MouseEvent) bool {
	taken := thisRef.Transcript.MouseMove(e)
	if c := thisRef.chipUnder(e.Pos); c != thisRef.chipAt {
		thisRef.chipAt = c
		thisRef.Invalidate()
	}
	thisRef.setHover(thisRef.keyAt(e.Pos))
	return taken
}

func (thisRef *transcript) MouseExit() {
	thisRef.Transcript.MouseExit()
	thisRef.chipAt = nil
	thisRef.setHover("")
}

func (thisRef *transcript) MouseWheel(e widget.MouseEvent) bool {
	taken := thisRef.Transcript.MouseWheel(e)
	thisRef.setHover("") // the bar comes back with the pointer's next move
	return taken
}

// Tooltip is what a link under the pointer does, in words.
func (thisRef *transcript) Tooltip() string {
	if thisRef.chipAt != nil {
		return thisRef.chipAt.tip
	}
	link := thisRef.Transcript.Tooltip()
	if thisRef.tip != nil && link != "" {
		return thisRef.tip(link)
	}
	return link
}

// AccessibleItems are the entries as a screen reader reads them, their
// reactions said too (they are drawn, not written).
func (thisRef *transcript) AccessibleItems() []*a11y.Node {
	items := thisRef.Transcript.AccessibleItems()
	for _, n := range items {
		if i := n.Index - 1; i >= 0 && i < len(thisRef.entries) && len(thisRef.entries[i].reactions) > 0 {
			var words []string
			for _, c := range thisRef.entries[i].reactions {
				words = append(words, fmt.Sprintf("%s %d", c.emoji, c.count))
			}
			n.Name += "\nReactions: " + strings.Join(words, ", ")
		}
	}
	return items
}

// selectedID is the message selected, or "".
func (thisRef *transcript) selectedID() string {
	if e, ok := thisRef.byKey[thisRef.Selected()]; ok {
		return e.id
	}
	return ""
}

// target is the message the hover bar is for: the one under the pointer,
// else the one selected.
func (thisRef *transcript) target() string {
	if e, ok := thisRef.byKey[thisRef.hover]; ok && e.id != "" {
		return e.id
	}
	return thisRef.selectedID()
}

// --- the hover bar

// barAction is a button of a message's hover bar: an emoji (a quick
// reaction) or an icon, its tip, what it does.
type barAction struct {
	emoji string
	icon  style.ToolIcon
	tip   string
	on    func(anchor widget.Component)
}

// messageView is a transcript with the hover bar over the message under the
// pointer (or the one selected): the buttons that apply to that message.
type messageView struct {
	widget.Base
	t       *transcript
	bar     *card
	row     *widgets.FlexBox
	barKey  string
	actions func(id string) []barAction
	post    func(func())
}

func newMessageView(t *transcript, actions func(id string) []barAction, post func(func())) *messageView {
	v := &messageView{t: t, actions: actions, post: post}
	v.Init(v)
	v.row = widgets.NewRow().WithGap(1).WithAlign(layout.AlignCenter)
	v.bar = newCard(v.row, 3)
	v.bar.SetVisible(false)
	v.Add(t)
	v.Add(v.bar)
	t.onHover = func() {
		if t.hover == "" {
			// the pointer may have gone onto the bar itself: looked at once
			// the move is handled
			post(func() {
				if t.hover == "" && !v.bar.hovered() {
					v.place()
				}
			})
			return
		}
		v.place()
	}
	t.OnSelect = func(string) { v.place() }
	return v
}

// refresh places the bar again after the messages changed: its buttons
// are made again only when what applies changed.
func (thisRef *messageView) refresh() { thisRef.place() }

// place puts the bar on the message it is for, its buttons that message's.
func (thisRef *messageView) place() {
	if b := thisRef.Bounds(); !b.Empty() {
		thisRef.Arrange(b)
	}
	thisRef.Invalidate()
}

func (thisRef *messageView) Measure(c layout.Constraints) paint2d.Point { return thisRef.t.Measure(c) }

func (thisRef *messageView) Arrange(b paint2d.Rect) {
	thisRef.SetBounds(b)
	thisRef.t.Arrange(paint2d.XYWH(0, 0, b.Dx(), b.Dy()))
	id := thisRef.t.target()
	box, drawn := thisRef.t.boxes[id]
	if id == "" || !drawn {
		thisRef.barKey = ""
		thisRef.bar.SetVisible(false)
		thisRef.bar.Arrange(paint2d.Rect{})
		return
	}
	actions := thisRef.actions(id)
	var tips []string
	for _, a := range actions {
		tips = append(tips, a.emoji+a.tip)
	}
	if sig := id + "\x00" + strings.Join(tips, "\x00"); sig != thisRef.barKey {
		thisRef.barKey = sig
		thisRef.row.ClearChildren()
		for _, a := range actions {
			on := a.on
			var button widget.Component
			if a.emoji != "" {
				eb := newEmojiButton(a.emoji, a.tip, nil)
				eb.on = func() { on(eb) }
				button = eb
			} else {
				ib := widgets.NewFlatIconButton(a.icon, a.tip, nil)
				ib.OnClick = func() { on(ib) }
				ib.SetFocusOnClick(false)
				button = ib
			}
			thisRef.row.Add(button)
		}
	}
	if len(thisRef.row.Children()) == 0 {
		thisRef.bar.SetVisible(false)
		return
	}
	size := thisRef.bar.Measure(layout.Loose(b.Dx(), b.Dy()))
	x := b.Dx() - size.X - dip(thisRef, 18)
	y := max(0, min(box.Min.Y-size.Y/2-dip(thisRef, 2), b.Dy()-size.Y))
	thisRef.bar.SetVisible(true)
	thisRef.bar.Arrange(paint2d.XYWH(x, y, size.X, size.Y))
}

func (thisRef *messageView) Paint(*paint2d.Context) {}

// --- small pieces

// card is a child on the look's popup frame: the hover bar's ground.
type card struct {
	widget.Base
	child widget.Component
	pad   float32
}

func newCard(child widget.Component, pad float32) *card {
	c := &card{child: child, pad: pad}
	c.Init(c)
	c.Add(child)
	return c
}

func (thisRef *card) hovered() bool {
	found := false
	widget.Walk(thisRef, func(c widget.Component) {
		if h, ok := c.(interface{ Hovered() bool }); ok && h.Hovered() {
			found = true
		}
	})
	return found
}

func (thisRef *card) Measure(c layout.Constraints) paint2d.Point {
	pad := dip(thisRef, thisRef.pad)
	size := thisRef.child.Measure(c.Inset(pad*2, pad*2))
	return paint2d.Pt(size.X+pad*2, size.Y+pad*2)
}

func (thisRef *card) Arrange(r paint2d.Rect) {
	thisRef.SetBounds(r)
	pad := dip(thisRef, thisRef.pad)
	thisRef.child.Arrange(paint2d.XYWH(pad, pad, r.Dx()-pad*2, r.Dy()-pad*2))
}

func (thisRef *card) Paint(ctx *paint2d.Context) {
	drawCard(ctx, thisRef.Look(), thisRef.LocalBounds())
}

// emojiButton is a flat button showing an emoji: a quick reaction, a pick
// of the emoji picker.
type emojiButton struct {
	widget.Base
	emoji   string
	tip     string
	on      func()
	hover   bool
	pressed bool
}

func newEmojiButton(emoji, tip string, on func()) *emojiButton {
	b := &emojiButton{emoji: emoji, tip: tip, on: on}
	b.Init(b)
	return b
}

func (thisRef *emojiButton) Hovered() bool { return thisRef.hover }

func (thisRef *emojiButton) Measure(c layout.Constraints) paint2d.Point {
	return paint2d.Pt(dip(thisRef, 30), dip(thisRef, 28))
}

func (thisRef *emojiButton) Arrange(r paint2d.Rect) { thisRef.SetBounds(r) }

func (thisRef *emojiButton) Paint(ctx *paint2d.Context) {
	lk := thisRef.Look()
	b := thisRef.LocalBounds()
	if thisRef.hover {
		ctx.DrawRoundRect(b, dip(thisRef, 6), dip(thisRef, 6), paint2d.Fill(lk.Palette().Text.WithAlpha(0.08)))
	}
	f := face(lk, style.WeightRegular, 1.25)
	f.Draw(ctx, thisRef.emoji, paint2d.Pt(b.Min.X+(b.Dx()-f.Advance(thisRef.emoji))/2, b.Min.Y+(b.Dy()-f.Height())/2), lk.Palette().Text)
}

func (thisRef *emojiButton) MouseMove(widget.MouseEvent) bool {
	if !thisRef.hover {
		thisRef.hover = true
		thisRef.Invalidate()
	}
	return true
}

func (thisRef *emojiButton) MouseExit() {
	thisRef.hover, thisRef.pressed = false, false
	thisRef.Invalidate()
}

func (thisRef *emojiButton) MousePress(e widget.MouseEvent) bool {
	thisRef.pressed = e.Button == platform.ButtonLeft
	return thisRef.pressed
}

func (thisRef *emojiButton) MouseRelease(widget.MouseEvent) bool {
	if thisRef.pressed && thisRef.on != nil {
		thisRef.pressed = false
		thisRef.on()
	}
	return true
}

func (thisRef *emojiButton) FocusOnClick() bool { return false }

func (thisRef *emojiButton) CursorAt(paint2d.Point) platform.Cursor { return platform.CursorPointer }

func (thisRef *emojiButton) Tooltip() string { return thisRef.tip }

func (thisRef *emojiButton) Describe(n *a11y.Node) {
	n.Role = a11y.RoleButton
	n.Name = thisRef.tip
	n.Actions = n.Actions.With(a11y.ActionDefault)
}

func (thisRef *emojiButton) AccessibleAction(_ int, a a11y.Action) bool {
	if a != a11y.ActionDefault || thisRef.on == nil {
		return false
	}
	thisRef.on()
	return true
}
