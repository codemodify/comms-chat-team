package gui

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// Search: the title bar's field (Ctrl+F puts the keyboard in it); Return
// shows the results in the conversation's place, newest first, each with
// its conversation, author and time, the words found in bold; a click opens
// the message where it is. Escape, or ×, goes back.

type searchState struct {
	searchTitle *widgets.Label
	searchNote  *widgets.Label
	searchList  *clickList
	searchHits  []chatapi.SearchHit
	searchQuery string
	recentList  *clickList
	ui          uiState
}

func (thisRef *GUI) buildSearch() widget.Component {
	thisRef.searchTitle = widgets.NewTitle("Search")
	thisRef.searchTitle.Truncate = widgets.TruncateEnd
	closeButton := widgets.NewFlatIconButton(style.IconClose, "Back to the conversation (Escape)", func() { thisRef.back() })
	closeButton.SetFocusOnClick(false)
	head := widgets.NewRow().WithGap(8).WithAlign(layout.AlignCenter)
	head.AddFlex(thisRef.searchTitle, 1)
	head.Add(closeButton)
	header := widgets.NewBox(widgets.BackgroundField, widgets.NewHeightBox(52, head)).WithPadding(18, 0, 10, 0).WithRules(style.EdgeBottom)
	thisRef.searchNote = widgets.NewLabel("")
	thisRef.searchNote.Tone, thisRef.searchNote.Wrap = widgets.ToneMuted, true
	thisRef.searchList = newClickList(thisRef.hitText, thisRef.openHit)
	l := thisRef.searchList
	l.Frameless, l.RowHeight, l.DisableTypeAhead = true, 64, true
	l.RowPaint = thisRef.paintHit
	l.SetAccessibleName("Messages found")
	help := widgets.NewLabel("Words, and from:@handle, in:#channel, topic:title, before:2026-11-03, after:2026-11-01.")
	help.Tone, help.Scale, help.Wrap = widgets.ToneMuted, 0.88, true
	top := widgets.NewColumn(thisRef.searchNote, help).WithGap(4).WithPadding(18, 12, 18, 6)
	body := widgets.NewColumn(top).WithGap(0)
	body.AddFlex(l, 1)
	view := widgets.NewColumn(header).WithGap(0)
	view.AddFlex(widgets.NewBox(widgets.BackgroundField, body), 1)
	return view
}

// focusSearch shows the rail's search pane and puts the keyboard in its
// field (Ctrl+F).
func (thisRef *GUI) focusSearch() {
	thisRef.showPane(paneSearch)
	thisRef.focus(thisRef.search)
	thisRef.search.SelectAll()
}

// runSearch finds the messages a query matches and shows them.
func (thisRef *GUI) runSearch(query string) {
	query = strings.TrimSpace(query)
	if query == "" || !thisRef.state.Known {
		return
	}
	thisRef.saveDraft()
	thisRef.noteSearch(query)
	thisRef.searchQuery = query
	thisRef.searchTitle.SetText("Results for “" + query + "”")
	thisRef.searchNote.SetText("Searching…")
	thisRef.searchHits = nil
	thisRef.searchList.Count = 0
	thisRef.showPanel(panelNone)
	thisRef.showView(viewSearch)
	thisRef.drawSidebar()
	go func() {
		results, err := thisRef.client.Search(thisRef.ctx, chatapi.SearchQuery{Query: query, Limit: 100})
		thisRef.post(func() {
			if query != thisRef.searchQuery {
				return
			}
			if err != nil {
				thisRef.searchNote.SetText("Not searched: " + reason(err))
				return
			}
			thisRef.searchHits = results.Hits
			l := thisRef.searchList
			l.Count, l.Selected = len(results.Hits), 0
			l.RequestLayout()
			l.Invalidate()
			switch {
			case len(results.Hits) == 0:
				thisRef.searchNote.SetText("Nothing found for “" + query + "”.")
			case results.More:
				thisRef.searchNote.SetText(fmt.Sprintf("The newest %d found; other words find the rest.", len(results.Hits)))
			default:
				thisRef.searchNote.SetText(fmt.Sprintf("%d found.", len(results.Hits)))
			}
			thisRef.focus(l)
		})
	}()
}

func (thisRef *GUI) hitWhere(hit chatapi.SearchHit) string {
	c := channelIn(thisRef.state, hit.Message.ChannelID)
	where := "#" + channelName(thisRef.state, hit.Message.ChannelID)
	if c != nil && c.Direct {
		where = thisRef.directName(c)
	}
	if t := thisRef.topicByID(hit.Message.TopicID); t != nil {
		where += " › " + t.Title
	}
	return where
}

func (thisRef *GUI) hitText(i int) string {
	if i >= len(thisRef.searchHits) {
		return ""
	}
	hit := thisRef.searchHits[i]
	snippet := strings.NewReplacer("\x02", "", "\x03", "", "\n", " ").Replace(hit.Snippet)
	return thisRef.hitWhere(hit) + "  " + nameOf(thisRef.handles[hit.Message.AuthorID]) + ":  " + snippet
}

// openHit opens a message found where it is.
func (thisRef *GUI) openHit(i int) {
	if i < 0 || i >= len(thisRef.searchHits) {
		return
	}
	m := thisRef.searchHits[i].Message
	thisRef.search.SetText("")
	thisRef.openMessage(m)
	thisRef.composer.RequestFocus()
}

// paintHit draws a result: where and who and when above, the words around
// what was found under, those found in bold.
func (thisRef *GUI) paintHit(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
	if i >= len(thisRef.searchHits) {
		return true
	}
	hit := thisRef.searchHits[i]
	lk := thisRef.searchList.Look()
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	plate := paint2d.XYWH(b.Min.X+d(10), b.Min.Y+d(2), b.Dx()-d(20), b.Dy()-d(4))
	switch {
	case st.Checked():
		ctx.DrawRoundRect(plate, d(6), d(6), paint2d.Fill(palette.Accent.WithAlpha(0.14)))
	case st.Hovered():
		ctx.DrawRoundRect(plate, d(6), d(6), paint2d.Fill(palette.Text.WithAlpha(0.05)))
	}
	head, bold, plain := face(lk, style.WeightRegular, 0.88), face(lk, style.WeightBold, 1), face(lk, style.WeightRegular, 1)
	x, right := b.Min.X+d(22), b.Max.X-d(22)
	top := b.Min.Y + (b.Dy()-head.Height()-plain.Height()-d(4))/2
	line := thisRef.hitWhere(hit) + " · " + nameOf(thisRef.handles[hit.Message.AuthorID]) + " · " + timeWords(hit.Message.Created)
	head.Draw(ctx, head.Fit(line, right-x), paint2d.Pt(x, top), palette.TextMuted)
	// the snippet, its marked words (between \x02 and \x03) in bold
	y := top + head.Height() + d(4)
	text := strings.ReplaceAll(hit.Snippet, "\n", " ")
	marked := false
	for len(text) > 0 && x < right {
		cut := strings.IndexAny(text, "\x02\x03")
		part := text
		if cut >= 0 {
			part = text[:cut]
		}
		f := plain
		if marked {
			f = bold
		}
		fitted := f.Fit(part, right-x)
		f.Draw(ctx, fitted, paint2d.Pt(x, y), palette.Text)
		x += f.Advance(fitted)
		if fitted != part || cut < 0 {
			break
		}
		marked = text[cut] == '\x02'
		text = text[cut+1:]
	}
	return true
}
