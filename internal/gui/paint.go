package gui

import (
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// What the window paints itself, from the look's palette and faces, so a
// change of theme changes it too: avatars with a presence dot, count pills,
// the small capitals of a section's title.

// faces holds the faces the window bakes beyond the look's own, by family,
// weight and size: the look hands out its body, bold and title faces only.
var faces = map[faceKey]*style.Font{}

type faceKey struct {
	family string
	weight style.Weight
	size   float32
}

// face is the look's body face at scale times its size, in weight. Called
// on the UI thread only.
func face(lk style.LookAndFeel, weight style.Weight, scale float32) *style.Font {
	base := lk.Font()
	if base == nil {
		return lk.BoldFont()
	}
	key := faceKey{base.Family, weight, base.Size * scale}
	if f, ok := faces[key]; ok {
		return f
	}
	f := style.BakeFamily(base.Family, weight, key.size, base.Color)
	if f == nil {
		f = base
	}
	faces[key] = f
	return f
}

// presenceColor is the dot of a presence state, and whether it is filled
// (offline is a ring).
func presenceColor(p style.Palette, state chatapi.PresenceState) (paint2d.Color, bool) {
	switch state {
	case chatapi.PresenceOnline:
		return p.Success, true
	case chatapi.PresenceAway:
		return paint2d.RGB(0.965, 0.765, 0.263), true
	case chatapi.PresenceBusy:
		return p.Danger, true
	}
	return p.TextMuted, false
}

// drawAvatar paints a round avatar of initials on the user's colour in box,
// with a presence dot at its lower right when state is known ("" draws
// none); ground is what the dot's ring is cut from.
func drawAvatar(ctx *paint2d.Context, lk style.LookAndFeel, box paint2d.Rect, name, colour string, state chatapi.PresenceState, ground paint2d.Color) {
	palette := lk.Palette()
	r := box.Dx() / 2
	centre := paint2d.Pt(box.Min.X+r, box.Min.Y+r)
	ctx.DrawCircle(centre, r, paint2d.Fill(parseColor(colour, palette.Accent)))
	f := face(lk, style.WeightBold, max(0.62, box.Dx()/style.Dip(lk, 46)))
	mark := initials(name)
	f.Draw(ctx, mark, paint2d.Pt(centre.X-f.Advance(mark)/2, centre.Y-f.Height()/2), paint2d.RGB(1, 1, 1))
	if state == "" {
		return
	}
	dot := max(style.Dip(lk, 4), box.Dx()*0.18)
	at := paint2d.Pt(box.Max.X-dot*0.8, box.Max.Y-dot*0.8)
	ctx.DrawCircle(at, dot+style.Dip(lk, 1.5), paint2d.Fill(ground))
	ink, filled := presenceColor(palette, state)
	if filled {
		ctx.DrawCircle(at, dot, paint2d.Fill(ink))
		return
	}
	ctx.DrawCircle(at, dot, paint2d.Fill(ground))
	ctx.DrawCircle(at, dot-style.Dip(lk, 0.75), paint2d.StrokePaint(ink, style.Dip(lk, 1.5)))
}

// drawPill paints a count's pill ending at right, centred on mid: filled
// with the accent for a mention, a quiet one else. It returns its width.
func drawPill(ctx *paint2d.Context, lk style.LookAndFeel, right, mid float32, text string, strong bool) float32 {
	palette := lk.Palette()
	f := face(lk, style.WeightBold, 0.82)
	h := style.Dip(lk, 18)
	w := max(h, f.Advance(text)+style.Dip(lk, 12))
	box := paint2d.XYWH(right-w, mid-h/2, w, h)
	fill, ink := palette.Accent, palette.TextOnAccent
	if !strong {
		fill, ink = palette.Text.WithAlpha(0.1), palette.TextMuted
	}
	ctx.DrawRoundRect(box, h/2, h/2, paint2d.Fill(fill))
	f.Draw(ctx, text, paint2d.Pt(box.Min.X+(w-f.Advance(text))/2, mid-f.Height()/2), ink)
	return w
}

// initials is the one or two letters drawn in an avatar.
func initials(name string) string {
	fields := strings.Fields(strings.TrimPrefix(name, "@"))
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

// inset is r with dx taken off each side and dy off the top and bottom.
func inset(r paint2d.Rect, dx, dy float32) paint2d.Rect {
	return paint2d.XYWH(r.Min.X+dx, r.Min.Y+dy, r.Dx()-dx*2, r.Dy()-dy*2)
}

// clickList is a list whose rows open with one click, as a chat app's
// lists do (results, topics, channels to browse, people); the keyboard
// still only moves the selection, Return opens.
type clickList struct {
	*widgets.ListView
	pressed int
}

func newClickList(text func(int) string, open func(int)) *clickList {
	l := &clickList{ListView: widgets.NewListView(0, text, nil), pressed: -1}
	l.Init(l) // the window gives the pointer to this type
	l.SetWantsFocus(true)
	l.OnActivate = open
	l.Frameless, l.DisableTypeAhead = true, true
	return l
}

func (thisRef *clickList) MousePress(e widget.MouseEvent) bool {
	thisRef.pressed = -1
	if e.Button == platform.ButtonLeft {
		thisRef.pressed = thisRef.RowAt(e.Pos)
	}
	return thisRef.ListView.MousePress(e)
}

func (thisRef *clickList) MouseRelease(e widget.MouseEvent) bool {
	taken := thisRef.ListView.MouseRelease(e)
	if row := thisRef.RowAt(e.Pos); e.Button == platform.ButtonLeft && row >= 0 && row == thisRef.pressed && thisRef.OnActivate != nil {
		thisRef.pressed = -1
		thisRef.OnActivate(row)
	}
	return taken
}

// drawCard paints a floating card in b, the look's field colour and its border
// (the hover bar, the popovers).
func drawCard(ctx *paint2d.Context, lk style.LookAndFeel, b paint2d.Rect) {
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	r := d(8)
	ctx.DrawRoundRect(b, r, r, paint2d.Fill(palette.Field))
	ctx.DrawRoundRect(inset(b, d(0.5), d(0.5)), r, r, paint2d.StrokePaint(palette.Border.Lerp(palette.Text, 0.18), d(1)))
}
