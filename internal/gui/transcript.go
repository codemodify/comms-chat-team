package gui

import (
	"strings"

	"github.com/codemodify/comms-chat-team/internal/mdlines"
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
	id     string // the message's, to select it; "" for a row that cannot be
	author string
	color  string // the avatar's, "#rrggbb"
	meta   string // after the name: "@handle · 15:04"
	tag    string // a topic's title, before the text
	text   string
	// markdown: the text is read as Markdown (bold, code, links, quotes,
	// lists); else drawn as it is.
	markdown bool
	suffix   string // drawn muted after the text: "  (edited)"
	muted    bool   // a pending or deleted message
	note     string // under the text: "↳ 2 replies", "Not sent: …"
	noteBad  bool
	grouped  bool // the author's previous message is just above: no header
	root     bool // a thread's first message, drawn with a rule under it
	mention  bool // it mentions the user: marked at its side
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
	// openLink follows a link clicked in a message.
	openLink func(url string)

	scroll *widgets.ScrollView // the view it is in

	rows    []transcriptRow
	laidFor float32
	total   float32
	// afterLayout runs once after the next layout: the window pins a
	// conversation to its newest message, which needs the height first.
	afterLayout func()
}

type transcriptRow struct {
	lines [][]mdlines.Run // the text's rows, their marks (bullets, bars) in them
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
		lines := thisRef.wrapText(e, textW)
		if len(lines) == 0 && e.note == "" {
			lines = [][]mdlines.Run{nil}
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

// wrapText lays an entry's text (its tag before it, its suffix after)
// out in rows w wide.
func (thisRef *transcript) wrapText(e entry, w float32) [][]mdlines.Run {
	if strings.TrimSpace(e.text) == "" && e.tag == "" {
		return nil
	}
	logical := mdlines.Plain(e.text)
	if e.markdown {
		logical = mdlines.Lines(e.text)
	}
	if e.tag != "" {
		logical[0].First = append([]mdlines.Run{{Text: "‹" + e.tag + "›  ", Muted: true}}, logical[0].First...)
	}
	if e.suffix != "" {
		last := &logical[len(logical)-1]
		last.Runs = append(last.Runs, mdlines.Run{Text: e.suffix, Muted: true})
	}
	measure := func(run mdlines.Run, text string) float32 { return thisRef.fontOf(run).Advance(text) }
	var rows [][]mdlines.Run
	for _, line := range logical {
		wrapped := mdlines.Wrap(line.Runs, measure, max(w-mdlines.Measure(line.First, measure), 1), max(w-mdlines.Measure(line.Rest, measure), 1))
		for i, row := range wrapped {
			prefix := line.Rest
			if i == 0 {
				prefix = line.First
			}
			rows = append(rows, append(append([]mdlines.Run{}, prefix...), row...))
		}
	}
	return rows
}

// fontOf is the face a run is drawn in: code monospaced, strong text
// bold, the rest the body's.
func (thisRef *transcript) fontOf(run mdlines.Run) *style.Font {
	lk := thisRef.Look()
	switch {
	case run.Code:
		if mono := lk.MonoFont(); mono != nil {
			return mono
		}
	case run.Bold:
		return lk.BoldFont()
	case run.Muted:
		return lk.MutedFont()
	}
	return lk.Font()
}

// drawRuns draws a row of runs from origin (its top left): emphasis
// slanted (no italic face is bundled; slanted about the baseline, as
// desktop-ui-richtext does), links in the accent and underlined, struck
// text struck, code on a faint ground.
func (thisRef *transcript) drawRuns(ctx *paint2d.Context, runs []mdlines.Run, origin paint2d.Point, color paint2d.Color) {
	lk := thisRef.Look()
	palette := lk.Palette()
	body := lk.Font()
	x := origin.X
	for _, run := range runs {
		font := thisRef.fontOf(run)
		w := font.Advance(run.Text)
		tint := color
		switch {
		case run.Muted:
			tint = palette.TextMuted
		case run.Link != "":
			// The accent, made readable on the transcript's ground.
			tint = style.ReadableOn(palette.Field, 4.5, palette.Accent, paint2d.RGB(0.1, 0.2, 0.55), paint2d.RGB(0.55, 0.75, 1))
		}
		if run.Bar {
			// A line, which every face can draw.
			middle := x + font.Advance(strings.TrimRight(run.Text, " "))/2
			if strings.HasPrefix(run.Text, " ") {
				middle = x + w/2
			}
			ctx.DrawRect(paint2d.XYWH(middle-1, origin.Y, max(2, body.Size/8), body.Height()), paint2d.Fill(palette.TextMuted.WithAlpha(0.6)))
			x += w
			continue
		}
		// Faces of other heights sit on the body's baseline.
		top := origin.Y + body.Ascent - font.Ascent
		if run.Code {
			ctx.DrawRoundRect(paint2d.XYWH(x-1, origin.Y, w+2, body.Height()), 3, 3, paint2d.Fill(palette.Border.WithAlpha(0.35)))
		}
		if run.Italic {
			ctx.Save()
			k := float32(0.2)
			ctx.Transform(paint2d.Matrix{A: 1, C: -k, D: 1, E: k * (origin.Y + body.Ascent)})
			font.Draw(ctx, run.Text, paint2d.Pt(x, top), tint)
			ctx.Restore()
		} else {
			font.Draw(ctx, run.Text, paint2d.Pt(x, top), tint)
		}
		line := max(1, body.Size/14)
		if run.Link != "" && !run.Muted {
			ctx.DrawRect(paint2d.XYWH(x, origin.Y+body.Ascent+line, w, line), paint2d.Fill(tint))
		}
		if run.Strike {
			ctx.DrawRect(paint2d.XYWH(x, origin.Y+body.Ascent*0.62, w, line), paint2d.Fill(tint))
		}
		x += w
	}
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
			thisRef.drawRuns(ctx, line, paint2d.Pt(x, y), color)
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
	if link := thisRef.linkAt(e.Pos); link != "" && thisRef.openLink != nil {
		thisRef.openLink(link)
		return true
	}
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
// linkAt is the link under a point of the transcript, as Paint lays the
// text out; "" for none.
func (thisRef *transcript) linkAt(at paint2d.Point) string {
	lk := thisRef.Look()
	b := thisRef.LocalBounds()
	body := lk.Font()
	x0 := b.Min.X + style.Dip(lk, gutter) + style.Dip(lk, avatarSize) + style.Dip(lk, avatarGap)
	for i, row := range thisRef.rows {
		y := b.Min.Y + row.top + thisRef.before(thisRef.entries[i], i == 0)
		for _, line := range row.lines {
			if at.Y >= y && at.Y < y+body.Height() {
				x := x0
				for _, run := range line {
					w := thisRef.fontOf(run).Advance(run.Text)
					if at.X >= x && at.X < x+w && run.Link != "" {
						return run.Link
					}
					x += w
				}
				return ""
			}
			y += body.Height()
		}
	}
	return ""
}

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
