package tui

import (
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/transcript"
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
	// suffix is shown muted after the header: "(edited)".
	suffix string
	// tone and bold are the text's: muted for a pending message, bold in
	// the warning's tone for one mentioning me.
	tone    widgets.LabelTone
	bold    bool
	note    string // under the text: "↳ 3 replies", "✗ refused: …"
	noteBad bool
	// link makes the suffix ("(edited)": its earlier texts) a link, and
	// threadLink the thread's line under it ("↳ 3 replies": the thread).
	link, threadLink string
	thread           string // the thread's line, after note
	// bar is the GUI's hover bar, under the message selected: links a
	// click follows (TUI.followLink).
	bar []transcript.Span
}

// messagePane shows items from the oldest at the top to the newest at the
// bottom, wrapped to its width, following the newest until scrolled up:
// goframework.io's Transcript, an item an entry. With the focus, Up and
// Down select a message (a click too), Enter opens its thread; the GUI's
// keys act on the one selected (New), and the GUI's hover bar shows under
// it.
type messagePane struct {
	*transcript.Transcript
	selected func(key string) // told each selection, the program's too
}

// SetSelected selects a message (or none, ""), and tells it as a click
// would.
func (thisRef *messagePane) SetSelected(key string) {
	thisRef.Transcript.SetSelected(key)
	if thisRef.selected != nil {
		thisRef.selected(key)
	}
}

func newMessagePane() *messagePane {
	pane := &messagePane{Transcript: transcript.New()}
	pane.SetMarkdownBreaks(true) // a message's lines as they were typed
	return pane
}

// setItems replaces what the pane shows; it stays where it was scrolled,
// on the message it was.
func (thisRef *messagePane) setItems(items []item) {
	entries := make([]transcript.Entry, len(items))
	for i, it := range items {
		entries[i] = entryOf(it)
	}
	thisRef.SetEntries(entries)
}

// entryOf is an item as the transcript's entry: "15:04 @handle ‹tag›" its
// header, the text beside it and under it, IRC-like, its note under that.
func entryOf(it item) transcript.Entry {
	entry := transcript.Entry{Key: it.id}
	if it.time != "" || it.author != "" {
		entry.Header = append(entry.Header, transcript.Span{Text: it.time + " ", Tone: widgets.ToneMuted},
			transcript.Span{Text: it.author + " ", Tone: widgets.ToneAccent, Bold: true})
		entry.Indent = cells.Width(it.time+" ") + cells.Width(it.author+" ")
	}
	if it.tag != "" {
		entry.Header = append(entry.Header, transcript.Span{Text: "‹" + it.tag + "› ", Tone: widgets.ToneMuted})
	}
	if it.suffix != "" {
		entry.Header = append(entry.Header, transcript.Span{Text: it.suffix, Tone: widgets.ToneMuted, Link: it.link}, transcript.Span{Text: " "})
	}
	if it.markdown {
		entry.Markdown = it.text
		entry.MarkdownStyle = transcript.Span{Tone: it.tone, Bold: it.bold}
	} else {
		entry.Body = transcript.Text(it.text, it.tone)
		for i := range entry.Body {
			for j := range entry.Body[i].Spans {
				entry.Body[i].Spans[j].Bold = it.bold
			}
		}
	}
	if it.note != "" || it.thread != "" {
		tone := widgets.ToneMuted
		if it.noteBad {
			tone = widgets.ToneDanger
		}
		line := transcript.Line{}
		if it.note != "" {
			line.Spans = append(line.Spans, transcript.Span{Text: it.note, Tone: tone})
		}
		if it.thread != "" {
			if it.note != "" {
				line.Spans = append(line.Spans, transcript.Span{Text: "   "})
			}
			line.Spans = append(line.Spans, transcript.Span{Text: it.thread, Tone: widgets.ToneMuted, Link: it.threadLink})
		}
		entry.Notes = append(entry.Notes, line)
	}
	if len(it.bar) > 0 {
		entry.Notes = append(entry.Notes, transcript.Line{Spans: it.bar})
	}
	return entry
}

// reset shows the newest, nothing selected: a new conversation.
func (thisRef *messagePane) reset() {
	thisRef.SetSelected("")
	thisRef.End()
}

// following reports whether the newest message is in sight.
func (thisRef *messagePane) following() bool { return thisRef.Following() }

func bold(style ui.Style) ui.Style {
	style.Attributes |= colors.Bold
	return style
}
