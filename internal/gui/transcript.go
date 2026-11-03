package gui

import (
	"strings"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// entry is one row of the transcript: a message, a message on its way,
// or a line of the transcript's own.
type entry struct {
	id      string // the message's, to select it; "" for a row that cannot be
	author  string
	color   string // the avatar's, "#rrggbb"
	meta    string // after the name: "@handle · 15:04"
	tag     string // a topic's title, before the text
	text    string
	muted   bool   // a pending or deleted message
	note    string // under the text: "↳ 2 replies", "Not sent: …"
	noteBad bool
	grouped bool // the author's previous message is just above: no header
	root    bool // a thread's first message, drawn with a rule under it
	mention bool // it mentions the user: marked at its side
}

// transcript shows a conversation's messages, wrapped, as chat apps do:
// an avatar and a name over each author's run of messages. It lives in a
// ScrollView, which scrolls it; it only says how tall it is. With the
// focus, Up and Down select a message and Return opens its thread.
type transcript struct {
	widget.Base

	entries  []entry
	selected int
	empty    string
	activate func(id string)

	scroll *widgets.ScrollView // the view it is in

	rows    []transcriptRow
	laidFor float32
	total   float32
	// afterLayout runs once after the next layout: the window pins a
	// conversation to its newest message, which needs the height first.
	afterLayout func()
}

type transcriptRow struct {
	lines []string
	note  []string
	top   float32
	h     float32
}

// Design lengths, at 1x; style.Dip scales them.
const (
	gutter     = 16
	avatarSize = 34
	avatarGap  = 10
	headerLine = 22
	rowGap     = 14
	groupedGap = 3
)

func newTranscript() *transcript {
	t := &transcript{selected: -1}
	t.Init(t)
	t.SetWantsFocus(true)
	t.SetAccessibleName("Messages")
	return t
}

func (thisRef *transcript) setEntries(entries []entry, empty string) {
	thisRef.entries, thisRef.empty = entries, empty
	if thisRef.selected >= len(entries) {
		thisRef.selected = -1
	}
	thisRef.laidFor = 0
	thisRef.RequestLayout()
	thisRef.Invalidate()
}

func (thisRef *transcript) Measure(c layout.Constraints) paint2d.Point {
	w := c.MaxW
	if !c.HasMaxW() || w <= 0 {
		w = 640
	}
	thisRef.relayout(w)
	return paint2d.Pt(w, max(thisRef.total, c.MinH))
}

func (thisRef *transcript) Arrange(r paint2d.Rect) {
	thisRef.SetBounds(r)
	thisRef.relayout(r.Dx())
	if run := thisRef.afterLayout; run != nil {
		thisRef.afterLayout = nil
		run()
	}
}

// relayout wraps every entry for a width, once per width.
func (thisRef *transcript) relayout(w float32) {
	if w <= 0 || (w == thisRef.laidFor && len(thisRef.rows) == len(thisRef.entries)) {
		return
	}
	lk := thisRef.Look()
	body, muted := lk.Font(), lk.MutedFont()
	textW := max(w-style.Dip(lk, gutter*2+avatarSize+avatarGap), style.Dip(lk, 80))
	thisRef.rows = thisRef.rows[:0]
	y := style.Dip(lk, 8)
	for _, e := range thisRef.entries {
		text := e.text
		if e.tag != "" {
			text = "‹" + e.tag + "›  " + text
		}
		var lines []string
		if strings.TrimSpace(text) != "" {
			lines = body.Wrap(text, textW)
		}
		if len(lines) == 0 && e.note == "" {
			lines = []string{""}
		}
		var note []string
		if e.note != "" {
			note = muted.Wrap(e.note, textW)
		}
		h := body.Height()*float32(len(lines)) + muted.Height()*float32(len(note)) + thisRef.before(e, len(thisRef.rows) == 0)
		if e.root {
			h += style.Dip(lk, 12)
		}
		thisRef.rows = append(thisRef.rows, transcriptRow{lines: lines, note: note, top: y, h: h})
		y += h
	}
	thisRef.total = y + style.Dip(lk, 8)
	thisRef.laidFor = w
}

// before is the room above an entry: a gap and its header, or a small gap
// under the same author's message before.
func (thisRef *transcript) before(e entry, first bool) float32 {
	lk := thisRef.Look()
	if e.grouped {
		return style.Dip(lk, groupedGap)
	}
	if first {
		return style.Dip(lk, headerLine)
	}
	return style.Dip(lk, rowGap+headerLine)
}

func (thisRef *transcript) Paint(ctx *paint2d.Context) {
	lk := thisRef.Look()
	palette := lk.Palette()
	b := thisRef.LocalBounds()
	thisRef.relayout(b.Dx())
	ctx.DrawRect(b, paint2d.Fill(palette.Field)) // the ground lists and fields draw on
	body, bold, muted := lk.Font(), lk.BoldFont(), lk.MutedFont()
	pad, av, gap := style.Dip(lk, gutter), style.Dip(lk, avatarSize), style.Dip(lk, avatarGap)

	if len(thisRef.entries) == 0 {
		muted.Draw(ctx, thisRef.empty, paint2d.Pt(b.Min.X+pad, b.Min.Y+pad), palette.TextMuted)
	}
	for i, row := range thisRef.rows {
		e := thisRef.entries[i]
		top := b.Min.Y + row.top
		if top > b.Max.Y || top+row.h < b.Min.Y {
			continue
		}
		if i == thisRef.selected {
			ctx.DrawRect(paint2d.XYWH(b.Min.X, top-style.Dip(lk, 2), b.Dx(), row.h), paint2d.Fill(palette.Selection))
		}
		if e.mention {
			start := top + thisRef.before(e, i == 0)
			if !e.grouped {
				start -= style.Dip(lk, headerLine)
			}
			ctx.DrawRect(paint2d.XYWH(b.Min.X+style.Dip(lk, 4), start, style.Dip(lk, 3), top+row.h-start), paint2d.Fill(palette.Warning))
		}
		x := b.Min.X + pad + av + gap
		y := top + thisRef.before(e, i == 0)
		if !e.grouped {
			head := y - style.Dip(lk, headerLine)
			circle := paint2d.XYWH(b.Min.X+pad, head+style.Dip(lk, 2), av, av)
			ctx.DrawRoundRect(circle, style.Dip(lk, 6), style.Dip(lk, 6), paint2d.Fill(parseColor(e.color, palette.Accent)))
			mark := initials(e.author)
			bold.Draw(ctx, mark, paint2d.Pt(circle.Min.X+(av-bold.Advance(mark))/2, circle.Min.Y+(av-bold.Height())/2), palette.TextOnAccent)
			bold.Draw(ctx, e.author, paint2d.Pt(x, head), palette.Text)
			muted.Draw(ctx, e.meta, paint2d.Pt(x+bold.Advance(e.author)+style.Dip(lk, 8), head+style.Dip(lk, 1)), palette.TextMuted)
		}
		color := palette.Text
		if e.muted {
			color = palette.TextMuted
		}
		for _, line := range row.lines {
			body.Draw(ctx, line, paint2d.Pt(x, y), color)
			y += body.Height()
		}
		// Muted, which every look makes readable on its ground (an accent
		// may be as dark as the ground, or the selection's own colour).
		noteColor := palette.TextMuted
		switch {
		case e.noteBad:
			noteColor = palette.Danger
		case i == thisRef.selected:
			noteColor = palette.Text
		}
		for _, line := range row.note {
			muted.Draw(ctx, line, paint2d.Pt(x, y), noteColor)
			y += muted.Height()
		}
		if e.root {
			ctx.DrawRect(paint2d.XYWH(b.Min.X+pad, y+style.Dip(lk, 4), b.Dx()-pad*2, style.Dip(lk, 1)), paint2d.Fill(palette.Border))
		}
	}
	if thisRef.Focused() {
		lk.DrawFocusRing(ctx, b)
	}
}

func (thisRef *transcript) KeyPress(e widget.KeyEvent) bool {
	switch e.Key {
	case platform.KeyUp:
		return thisRef.move(-1)
	case platform.KeyDown:
		return thisRef.move(1)
	case platform.KeyReturn:
		if thisRef.selected >= 0 && thisRef.activate != nil && thisRef.entries[thisRef.selected].id != "" {
			thisRef.activate(thisRef.entries[thisRef.selected].id)
			return true
		}
	}
	return false
}

// move selects the next message up (-1) or down (1), the newest first
// when none is.
func (thisRef *transcript) move(step int) bool {
	at := thisRef.selected
	if at < 0 {
		at = len(thisRef.entries)
	}
	for next := at + step; next >= 0 && next < len(thisRef.entries); next += step {
		if thisRef.entries[next].id != "" {
			thisRef.selected = next
			thisRef.reveal(next)
			thisRef.Invalidate()
			return true
		}
	}
	return false
}

// reveal scrolls the selected row into the enclosing scroll view.
func (thisRef *transcript) reveal(i int) {
	if i < 0 || i >= len(thisRef.rows) {
		return
	}
	widget.RevealFocus(thisRef)
	if thisRef.scroll == nil {
		return
	}
	row := thisRef.rows[i]
	view := thisRef.scroll.Bounds().Dy()
	if row.top < thisRef.scroll.OffsetY || row.top+row.h > thisRef.scroll.OffsetY+view {
		thisRef.scroll.ScrollTo(max(row.top+row.h-view, 0))
	}
}

// MousePress selects the message under the pointer; Return then opens
// its thread.
func (thisRef *transcript) MousePress(e widget.MouseEvent) bool {
	thisRef.RequestFocus()
	for i, row := range thisRef.rows {
		if e.Pos.Y >= row.top && e.Pos.Y < row.top+row.h && thisRef.entries[i].id != "" {
			thisRef.selected = i
			thisRef.Invalidate()
			return true
		}
	}
	return true
}

// selectedID is the message selected, or "".
func (thisRef *transcript) selectedID() string {
	if thisRef.selected < 0 || thisRef.selected >= len(thisRef.entries) {
		return ""
	}
	return thisRef.entries[thisRef.selected].id
}

// initials is the one or two letters drawn in the avatar.
func initials(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return "?"
	}
	out := strings.ToUpper(string([]rune(fields[0])[:1]))
	if len(fields) > 1 {
		out += strings.ToUpper(string([]rune(fields[1])[:1]))
	}
	return out
}

func parseColor(hex string, fallback paint2d.Color) paint2d.Color {
	if len(hex) != 7 || hex[0] != '#' {
		return fallback
	}
	var rgb [3]float32
	for i := range rgb {
		var v int
		for _, c := range hex[1+2*i : 3+2*i] {
			v *= 16
			switch {
			case c >= '0' && c <= '9':
				v += int(c - '0')
			case c >= 'a' && c <= 'f':
				v += int(c-'a') + 10
			default:
				return fallback
			}
		}
		rgb[i] = float32(v) / 255
	}
	return paint2d.RGB(rgb[0], rgb[1], rgb[2])
}

var avatarColors = []string{"#e01e5a", "#2eb67d", "#c48a1a", "#1e88c7", "#4a154b", "#1264a3", "#d4691e", "#5b9a68"}

// avatarColor is a user's colour: the same on every machine, from the ID.
func avatarColor(id string) string {
	var sum uint32
	for _, c := range id {
		sum = sum*31 + uint32(c)
	}
	return avatarColors[sum%uint32(len(avatarColors))]
}
