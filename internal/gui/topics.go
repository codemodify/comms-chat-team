package gui

import (
	"fmt"
	"slices"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// A channel that keeps every message in a topic opens on its topic list
// (the owner, 2026-11-15): each topic's title, its messages and when it was
// last active, a ✓ once resolved, bold while unread; Open, Resolved or All;
// New topic in the header.

func (thisRef *GUI) buildTopicList() {
	thisRef.topicShow = widgets.NewSegmented([]string{"Open", "Resolved", "All"}, 0, func(int) { thisRef.drawTopicList() })
	thisRef.topicShow.SetAccessibleName("Show topics")
	thisRef.topicList = newClickList(thisRef.topicText, func(i int) {
		if i >= 0 && i < len(thisRef.topicShown) {
			thisRef.openTopic(thisRef.topicShown[i])
			thisRef.composer.RequestFocus()
		}
	})
	l := thisRef.topicList
	l.RowHeight = 58
	l.RowPaint = thisRef.paintTopic
	l.SetAccessibleName("Topics")
	bar := widgets.NewRow(thisRef.topicShow).WithPadding(18, 12, 18, 6)
	thisRef.topicEmpty = widgets.NewLabel("")
	thisRef.topicEmpty.Tone, thisRef.topicEmpty.Wrap = widgets.ToneMuted, true
	thisRef.topicsView = widgets.NewColumn(bar, widgets.NewColumn(thisRef.topicEmpty).WithPadding(22, 10, 22, 0)).WithGap(0)
	thisRef.topicsView.AddFlex(l, 1)
}

// topicsOf are a channel's topics as a list shows them: the named ones
// (threads are a message's), newest activity first, filtered by show (0
// open, 1 resolved, 2 all).
func (thisRef *GUI) topicsOf(show int, threads bool) []string {
	var topics []chatapi.Topic
	for _, t := range thisRef.topics {
		if (t.RootID != "") != threads {
			continue
		}
		if show == 0 && t.Resolved || show == 1 && !t.Resolved {
			continue
		}
		topics = append(topics, t)
	}
	slices.SortFunc(topics, func(a, b chatapi.Topic) int { return b.LastActive.Compare(a.LastActive) })
	ids := make([]string, len(topics))
	for i, t := range topics {
		ids[i] = t.ID
	}
	return ids
}

func (thisRef *GUI) drawTopicList() {
	thisRef.topicShown = thisRef.topicsOf(thisRef.topicShow.Selected, false)
	l := thisRef.topicList
	l.Count, l.Selected = len(thisRef.topicShown), -1
	if thisRef.panel == panelThread {
		l.Selected = slices.Index(thisRef.topicShown, thisRef.threadTopic) // the topic open on the right
	}
	thisRef.topicEmpty.SetText(emptyTopics(thisRef.topicShow.Selected))
	thisRef.topicEmpty.SetVisible(l.Count == 0)
	l.RequestLayout()
	l.Invalidate()
}

func (thisRef *GUI) topicText(i int) string {
	if i >= len(thisRef.topicShown) {
		return ""
	}
	t := thisRef.topicByID(thisRef.topicShown[i])
	if t == nil {
		return ""
	}
	text := fmt.Sprintf("%s, %d %s, active %s", t.Title, t.Replies, plural(t.Replies, "message", "messages"), live.Ago(t.LastActive, time.Now()))
	if t.Resolved {
		text += ", resolved"
	}
	if thisRef.state.Unread(*t) {
		text += ", unread"
	}
	return text
}

// paintTopic draws a topic's row: the title (bold while unread, ✓ when
// resolved), under it its messages and when it was last active and who
// started it, its unread mark at the end.
func (thisRef *GUI) paintTopic(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.topicShown) {
		return true
	}
	t := thisRef.topicByID(thisRef.topicShown[i])
	if t == nil {
		return true
	}
	lk := thisRef.topicList.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	plate := paint2d.XYWH(b.Min.X+d(10), b.Min.Y+d(2), b.Dx()-d(20), b.Dy()-d(4))
	switch {
	case st.Checked():
		ctx.DrawRoundRect(plate, d(6), d(6), paint2d.Fill(palette.Accent.WithAlpha(0.14)))
	case st.Hovered():
		ctx.DrawRoundRect(plate, d(6), d(6), paint2d.Fill(palette.Text.WithAlpha(0.05)))
	}
	ctx.DrawRect(paint2d.XYWH(b.Min.X+d(18), b.Max.Y-d(0.5), b.Dx()-d(36), d(1)), paint2d.Fill(palette.Divider))
	unread := thisRef.state.Unread(*t)
	weight := style.WeightRegular
	if unread {
		weight = style.WeightBold
	}
	title, small := face(lk, weight, 1.05), face(lk, style.WeightRegular, 0.88)
	x := b.Min.X + d(22)
	right := b.Max.X - d(24)
	top := b.Min.Y + (b.Dy()-title.Height()-small.Height()-d(3))/2
	if unread {
		right -= drawPill(ctx, lk, right, b.Min.Y+b.Dy()/2, "new", true) + d(8)
	}
	ink := palette.Text
	if t.Resolved {
		check := face(lk, style.WeightBold, 1.05)
		check.Draw(ctx, "✓", paint2d.Pt(x, top), palette.Success)
		x += check.Advance("✓") + d(6)
		ink = palette.TextMuted
	}
	title.Draw(ctx, title.Fit(t.Title, right-x), paint2d.Pt(x, top), ink)
	line := fmt.Sprintf("%d %s · active %s · started by %s", t.Replies, plural(t.Replies, "message", "messages"), live.Ago(t.LastActive, time.Now()),
		nameOf(thisRef.handles[t.CreatedBy]))
	small.Draw(ctx, small.Fit(line, right-b.Min.X-d(22)), paint2d.Pt(b.Min.X+d(22), top+title.Height()+d(3)), palette.TextMuted)
	return true
}

// emptyTopics is the topic list's line while it has nothing to show.
func emptyTopics(show int) string {
	return [...]string{"No open topics. Start one with New topic (Ctrl+T).", "No resolved topics yet.", "No topics yet. Start one with New topic (Ctrl+T)."}[show]
}
