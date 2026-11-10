package gui

import (
	"strings"

	widgets "goframework.io/desktop-ui-widgets"
	wtranscript "goframework.io/desktop-ui-widgets/transcript"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// entry is one row of the transcript: a message, a message on its way,
// or a line of the transcript's own.
type entry struct {
	id     string // the message's, to select it; "" for a row that cannot be
	key    string // a message on its way's: "outbox:" and its client ID
	author string
	color  string // the avatar's, "#rrggbb"
	meta   string // after the name: "@handle · 15:04"
	tag    string // a topic's title, beside the name
	text   string
	// markdown: the text is read as Markdown (bold, code, links, quotes,
	// lists); else drawn as it is.
	markdown bool
	suffix   string // muted after the name, or under a grouped text: "  (edited)"
	muted    bool   // a pending or deleted message
	note     string // under the text: "↳ 2 replies", "Not sent: …"
	noteBad  bool
	grouped  bool // the author's previous message is just above: no header
	root     bool // a thread's first message, drawn with a rule under it
	mention  bool // it mentions the user: marked at its side
}

// transcript shows a conversation's messages as chat apps do:
// desktop-ui-widgets' Transcript, an entry a message, an avatar and a name
// over each author's run of messages. With the focus, Up and Down select
// a message and Return opens its thread; a link clicked is followed.
type transcript struct {
	*wtranscript.Transcript
	entries []entry
	byKey   map[string]entry // what Paint draws beside each, by its key
}

// Design lengths, at 1x; style.Dip scales them.
const (
	markWidth  = 3  // a mention's mark, at the gutter's left
	markGap    = 7  // between it and the avatar
	avatarSize = 34 // the avatar, a rounded square
	avatarGap  = 10 // between it and the text
	rowGap     = 14 // above an author's run of messages
	groupedGap = 3  // above a message of the run
	ruleGap    = 6  // between a thread's first message and its rule
)

func newTranscript() *transcript {
	t := &transcript{Transcript: wtranscript.NewTranscript(), byKey: map[string]entry{}}
	t.HeaderAbove = true
	t.MarkdownBreaks = true // a message's lines as they were typed
	t.Gutter = markWidth + markGap + avatarSize + avatarGap
	t.EntryPaint = t.paintEntry
	return t
}

func (thisRef *transcript) setEntries(entries []entry, empty string) {
	thisRef.entries, thisRef.Empty = entries, empty
	clear(thisRef.byKey)
	shown := make([]wtranscript.TranscriptEntry, 0, len(entries))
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
func (thisRef *transcript) entryOf(e entry, first bool) wtranscript.TranscriptEntry {
	shown := wtranscript.TranscriptEntry{Key: keyOf(e), Space: rowGap}
	if first {
		shown.Space = 0
	}
	var notes []string
	if e.grouped {
		shown.Space = groupedGap
		if e.suffix != "" {
			notes = append(notes, strings.TrimSpace(e.suffix))
		}
	} else if e.author != "" {
		shown.Header = []wtranscript.TranscriptSpan{{Text: e.author, Bold: true}, {Text: "  " + e.meta, Tone: widgets.ToneMuted}}
		if e.tag != "" {
			shown.Header = append(shown.Header, wtranscript.TranscriptSpan{Text: "  ‹" + e.tag + "›", Tone: widgets.ToneMuted})
		}
		if e.suffix != "" {
			shown.Header = append(shown.Header, wtranscript.TranscriptSpan{Text: e.suffix, Tone: widgets.ToneMuted})
		}
	}
	tone := widgets.ToneNormal
	if e.muted {
		tone = widgets.ToneMuted
	}
	if e.markdown {
		shown.Markdown, shown.MarkdownStyle = e.text, wtranscript.TranscriptSpan{Tone: tone}
	} else if e.text != "" {
		shown.Body = wtranscript.TranscriptText(e.text, tone)
	}
	if e.note != "" {
		notes = append(notes, e.note)
	}
	noteTone := widgets.ToneMuted
	if e.noteBad {
		noteTone = widgets.ToneDanger
	}
	for _, note := range notes {
		shown.Notes = append(shown.Notes, wtranscript.TranscriptText(note, noteTone)...)
	}
	if e.root {
		shown.Notes = append(shown.Notes, wtranscript.TranscriptLine{}) // room for the rule under it
	}
	return shown
}

// paintEntry draws beside an entry's text: a mention's mark down its
// side, the author's avatar by the header, a rule under a thread's first
// message.
func (thisRef *transcript) paintEntry(ctx *paint2d.Context, shown wtranscript.TranscriptEntry, box paint2d.Rect, _ bool) {
	e, ok := thisRef.byKey[shown.Key]
	if !ok {
		return
	}
	lk := thisRef.Look()
	palette := lk.Palette()
	if e.mention {
		ctx.DrawRect(paint2d.XYWH(box.Min.X, box.Min.Y, style.Dip(lk, markWidth), box.Dy()), paint2d.Fill(palette.Warning))
	}
	if len(shown.Header) > 0 {
		av := style.Dip(lk, avatarSize)
		circle := paint2d.XYWH(box.Min.X+style.Dip(lk, markWidth+markGap), box.Min.Y+style.Dip(lk, 2), av, av)
		ctx.DrawRoundRect(circle, style.Dip(lk, 6), style.Dip(lk, 6), paint2d.Fill(parseColor(e.color, palette.Accent)))
		bold := lk.BoldFont()
		mark := initials(e.author)
		bold.Draw(ctx, mark, paint2d.Pt(circle.Min.X+(av-bold.Advance(mark))/2, circle.Min.Y+(av-bold.Height())/2), palette.TextOnAccent)
	}
	if e.root {
		y := box.Max.Y - style.Dip(lk, ruleGap)
		ctx.DrawRect(paint2d.XYWH(box.Min.X, y, box.Dx(), style.Dip(lk, 1)), paint2d.Fill(palette.Border))
	}
}

// selectedID is the message selected, or "".
func (thisRef *transcript) selectedID() string {
	if e, ok := thisRef.byKey[thisRef.Selected()]; ok {
		return e.id
	}
	return ""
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
