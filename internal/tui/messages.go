package tui

import (
	"strings"

	"github.com/codemodify/comms-chat-team/internal/mdlines"

	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	"goframework.io/terminal/cells"
)

// item is one thing the message pane shows: a message, a note under it
// (a thread's replies), a message on its way, or a line of the pane's own.
type item struct {
	// id is the message's, for selecting it; empty for a line that cannot
	// be selected.
	id     string
	time   string
	author string
	// tag is shown before the text: a topic's title.
	tag  string
	text string
	// markdown: the text is read as Markdown; else drawn as it is.
	markdown bool
	// suffix is drawn muted after the text: " (edited)".
	suffix string
	// style is the text's: muted for a pending message, the error's for a
	// failed one.
	style   func(*ui.Theme) ui.Style
	note    string // under the text: "↳ 3 replies", "✗ refused: …"
	noteBad bool
}

// line is one row of the pane: a piece of an item, wrapped.
type line struct {
	item  int // the item it is of
	spans []ui.Span
}

// messagePane shows items from the oldest at the top to the newest at the
// bottom, wrapped to its width, following the newest until scrolled up.
// With the focus, Up and Down select a message.
type messagePane struct {
	ui.Node
	items    []item
	lines    []line
	width    int // the width lines were wrapped to
	model    cells.Model
	fromEnd  int    // rows scrolled up from the bottom; 0 follows the newest
	selected string // the message selected, with the focus
	empty    string // shown with no items
	atTop    func() // asked when scrolled to the top: older messages
	activate func(id string)
	// act runs an action on the message selected: "react", "thumbsup",
	// "edit", "delete", "save", "approve".
	act func(action, id string)
}

func newMessagePane() *messagePane {
	pane := &messagePane{}
	pane.SetFocusable(true)
	pane.AddCommand(ui.Command{Name: "messages.up", Title: "Older", Keys: []string{"up", "k"}, Run: func() { pane.move(-1) }})
	pane.AddCommand(ui.Command{Name: "messages.down", Title: "Newer", Keys: []string{"down", "j"}, Run: func() { pane.move(1) }})
	pane.AddCommand(ui.Command{Name: "messages.pageUp", Title: "Page up", Keys: []string{"pgup"}, Run: func() { pane.scroll(pane.Content().Height - 1) }})
	pane.AddCommand(ui.Command{Name: "messages.pageDown", Title: "Page down", Keys: []string{"pgdown"}, Run: func() { pane.scroll(-(pane.Content().Height - 1)) }})
	pane.AddCommand(ui.Command{Name: "messages.end", Title: "Newest", Keys: []string{"end", "G"}, Run: func() { pane.fromEnd, pane.selected = 0, ""; pane.Invalidate() }})
	pane.AddCommand(ui.Command{Name: "messages.thread", Title: "Thread", Keys: []string{"enter", "t"}, Handle: func() bool {
		if pane.selected == "" || pane.activate == nil {
			return false
		}
		pane.activate(pane.selected)
		return true
	}})
	for _, action := range []struct{ name, title, key string }{
		{"thumbsup", "👍", "+"}, {"react", "React", "r"}, {"edit", "Edit", "e"}, {"delete", "Delete", "delete"}, {"save", "Save files", "s"},
		{"approve", "Approve", "a"},
	} {
		pane.AddCommand(ui.Command{Name: "messages." + action.name, Title: action.title, Keys: []string{action.key}, Handle: func() bool {
			if pane.selected == "" || pane.act == nil {
				return false
			}
			pane.act(action.name, pane.selected)
			return true
		}})
	}
	return pane
}

// setItems replaces what the pane shows; it stays where it was scrolled.
func (thisRef *messagePane) setItems(items []item) {
	thisRef.items = items
	thisRef.width = 0 // wrap again at the next paint
	thisRef.Invalidate()
}

// reset shows the newest, nothing selected: a new conversation.
func (thisRef *messagePane) reset() {
	thisRef.fromEnd, thisRef.selected = 0, ""
	thisRef.Invalidate()
}

// following reports whether the newest message is in sight.
func (thisRef *messagePane) following() bool { return thisRef.fromEnd == 0 }

func (thisRef *messagePane) Measure(constraints ui.Constraints) ui.Size {
	return constraints.Constrain(ui.Size{Width: 40, Height: 5})
}

func (thisRef *messagePane) Paint(painter *ui.Painter) {
	size := painter.Size()
	theme := painter.Theme()
	painter.FillAll(theme.Text)
	if len(thisRef.items) == 0 {
		painter.Text(1, size.Height/2, thisRef.empty, theme.Muted)
		return
	}
	if thisRef.width != size.Width || thisRef.model != painter.Model() {
		thisRef.model = painter.Model()
		thisRef.wrap(size.Width-1, theme)
		thisRef.width = size.Width
	}
	thisRef.fromEnd = min(thisRef.fromEnd, max(len(thisRef.lines)-size.Height, 0))
	first := max(len(thisRef.lines)-size.Height-thisRef.fromEnd, 0)
	if first == 0 && thisRef.atTop != nil && len(thisRef.lines) > size.Height {
		thisRef.atTop()
	}
	// Short of a screen, the lines sit at the bottom, as a chat's do.
	y := max(size.Height-(len(thisRef.lines)-first), 0)
	for index := first; index < len(thisRef.lines) && y < size.Height; index, y = index+1, y+1 {
		line := thisRef.lines[index]
		row := painter.Area(ui.Rect{Y: y, Width: size.Width, Height: 1})
		if id := thisRef.items[line.item].id; id != "" && id == thisRef.selected && thisRef.Focused() {
			row.FillAll(theme.SelectionFocused)
			spans := make([]ui.Span, len(line.spans))
			for i, span := range line.spans {
				spans[i] = ui.Span{Text: span.Text, Style: theme.SelectionFocused, Link: span.Link}
			}
			row.Spans(0, 0, spans...)
			continue
		}
		row.Spans(0, 0, line.spans...)
	}
	if thisRef.fromEnd > 0 {
		marker := " ↓ newer "
		painter.Text(size.Width-painter.Width(marker)-1, size.Height-1, marker, theme.Accent)
	}
}

// wrap lays the items out in lines of width cells: "15:04 @handle text",
// the text's next lines under the text.
func (thisRef *messagePane) wrap(width int, theme *ui.Theme) {
	thisRef.lines = thisRef.lines[:0]
	width = max(width, 20)
	for index, it := range thisRef.items {
		head := []ui.Span{}
		indent := 0
		if it.time != "" || it.author != "" {
			head = append(head, ui.Span{Text: it.time + " ", Style: theme.Muted}, ui.Span{Text: it.author + " ", Style: bold(theme.Accent)})
			indent = thisRef.model.Width(it.time+" ") + thisRef.model.Width(it.author+" ")
		}
		if it.tag != "" {
			head = append(head, ui.Span{Text: "‹" + it.tag + "› ", Style: theme.Muted})
		}
		style := theme.Text
		if it.style != nil {
			style = it.style(theme)
		}
		used := 0
		for _, span := range head {
			used += thisRef.model.Width(span.Text)
		}
		indent = min(indent, width/2)
		logical := mdlines.Plain(it.text)
		if it.markdown {
			logical = mdlines.Lines(it.text)
		}
		if it.suffix != "" {
			last := &logical[len(logical)-1]
			last.Runs = append(last.Runs, mdlines.Run{Text: it.suffix, Muted: true})
		}
		measure := cellWidth(thisRef.model)
		for number, ml := range logical {
			firstWidth := width - indent - int(mdlines.Measure(ml.First, measure))
			if number == 0 {
				firstWidth = width - used - int(mdlines.Measure(ml.First, measure))
			}
			restWidth := width - indent - int(mdlines.Measure(ml.Rest, measure))
			rows := mdlines.Wrap(ml.Runs, measure, float32(max(firstWidth, 1)), float32(max(restWidth, 1)))
			for i, row := range rows {
				spans := []ui.Span{}
				if number == 0 && i == 0 {
					spans = append(spans, head...)
				} else {
					spans = append(spans, ui.Span{Text: strings.Repeat(" ", indent)})
				}
				if i == 0 {
					spans = append(spans, spansOf(ml.First, style, theme)...)
				} else {
					spans = append(spans, spansOf(ml.Rest, style, theme)...)
				}
				spans = append(spans, spansOf(row, style, theme)...)
				thisRef.lines = append(thisRef.lines, line{item: index, spans: spans})
			}
		}
		if it.note != "" {
			noteStyle := theme.Muted
			if it.noteBad {
				noteStyle = theme.Error
			}
			for _, row := range wrapText(thisRef.model, it.note, width-indent, width-indent) {
				thisRef.lines = append(thisRef.lines, line{item: index, spans: []ui.Span{{Text: strings.Repeat(" ", indent)}, {Text: row, Style: noteStyle}}})
			}
		}
	}
}

// wrapText breaks text into rows, the first first cells wide, the others
// rest wide, at spaces where it can, inside a word where it must.
func wrapText(model cells.Model, text string, first, rest int) []string {
	first, rest = max(first, 1), max(rest, 1)
	var rows []string
	for _, paragraph := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		width := first
		if len(rows) > 0 {
			width = rest
		}
		current, used := "", 0
		for _, word := range strings.SplitAfter(paragraph, " ") {
			wordWidth := model.Width(word)
			for wordWidth > width && current == "" {
				// A word longer than a row: cut it.
				cut, cutWidth := "", 0
				for cluster, w := range model.Clusters(word) {
					if cutWidth+w > width {
						break
					}
					cut, cutWidth = cut+cluster, cutWidth+w
				}
				if cut == "" {
					break
				}
				rows = append(rows, cut)
				word, wordWidth, width = word[len(cut):], wordWidth-cutWidth, rest
			}
			if used+model.Width(strings.TrimRight(word, " ")) > width && current != "" {
				rows = append(rows, strings.TrimRight(current, " "))
				current, used, width = "", 0, rest
			}
			current, used = current+word, used+wordWidth
		}
		rows = append(rows, strings.TrimRight(current, " "))
	}
	return rows
}

// move selects the message before (-1) or after (1) the one selected,
// scrolling it into sight.
func (thisRef *messagePane) move(step int) {
	var ids []string
	for _, it := range thisRef.items {
		if it.id != "" {
			ids = append(ids, it.id)
		}
	}
	if len(ids) == 0 {
		return
	}
	at := len(ids) // past the newest
	for i, id := range ids {
		if id == thisRef.selected {
			at = i
		}
	}
	at = min(max(at+step, 0), len(ids))
	if at == len(ids) {
		thisRef.selected, thisRef.fromEnd = "", 0
	} else {
		thisRef.selected = ids[at]
		thisRef.reveal()
	}
	thisRef.Invalidate()
}

// reveal scrolls the selected message into sight.
func (thisRef *messagePane) reveal() {
	height := thisRef.Content().Height
	if height <= 0 || len(thisRef.lines) == 0 {
		return
	}
	firstLine, lastLine := -1, -1
	for index, line := range thisRef.lines {
		if thisRef.items[line.item].id == thisRef.selected {
			if firstLine < 0 {
				firstLine = index
			}
			lastLine = index
		}
	}
	if firstLine < 0 {
		return
	}
	top := len(thisRef.lines) - height - thisRef.fromEnd
	switch {
	case firstLine < top:
		thisRef.fromEnd = len(thisRef.lines) - height - firstLine
	case lastLine >= top+height:
		thisRef.fromEnd = max(len(thisRef.lines)-lastLine-1, 0)
	}
}

func (thisRef *messagePane) scroll(rows int) {
	thisRef.fromEnd = max(thisRef.fromEnd+rows, 0)
	thisRef.Invalidate()
}

func (thisRef *messagePane) Handle(event ui.Event) bool {
	mouse, ok := event.(ui.Mouse)
	if !ok {
		return false
	}
	switch mouse.Button {
	case ui.MouseWheelUp:
		thisRef.scroll(3)
	case ui.MouseWheelDown:
		thisRef.scroll(-3)
	default:
		return false
	}
	return true
}

func bold(style ui.Style) ui.Style {
	style.Attributes |= colors.Bold
	return style
}
