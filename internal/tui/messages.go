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
}

// messagePane shows items from the oldest at the top to the newest at the
// bottom, wrapped to its width, following the newest until scrolled up:
// goframework.io's Transcript, an item an entry. With the focus, Up and
// Down select a message, Enter opens its thread, and the keys below act
// on it.
type messagePane struct {
	*transcript.Transcript
	// act runs an action on the message selected: "react", "thumbsup",
	// "edit", "delete", "save", "approve".
	act func(action, id string)
}

func newMessagePane() *messagePane {
	pane := &messagePane{Transcript: transcript.NewTranscript()}
	pane.SetMarkdownBreaks(true) // a message's lines as they were typed
	for _, action := range []struct{ name, title, key string }{
		{"thumbsup", "👍", "+"}, {"react", "React", "r"}, {"edit", "Edit", "e"}, {"delete", "Delete", "delete"}, {"save", "Save files", "s"},
		{"approve", "Approve", "a"},
	} {
		pane.AddCommand(ui.Command{Name: "messages." + action.name, Title: action.title, Keys: []string{action.key}, Handle: func() bool {
			if pane.Selected() == "" || pane.act == nil {
				return false
			}
			pane.act(action.name, pane.Selected())
			return true
		}})
	}
	return pane
}

// setItems replaces what the pane shows; it stays where it was scrolled,
// on the message it was.
func (thisRef *messagePane) setItems(items []item) {
	entries := make([]transcript.TranscriptEntry, len(items))
	for i, it := range items {
		entries[i] = entryOf(it)
	}
	thisRef.SetEntries(entries)
}

// entryOf is an item as the transcript's entry: "15:04 @handle ‹tag›" its
// header, the text beside it and under it, IRC-like, its note under that.
func entryOf(it item) transcript.TranscriptEntry {
	entry := transcript.TranscriptEntry{Key: it.id}
	if it.time != "" || it.author != "" {
		entry.Header = append(entry.Header, transcript.TranscriptSpan{Text: it.time + " ", Tone: widgets.ToneMuted},
			transcript.TranscriptSpan{Text: it.author + " ", Tone: widgets.ToneAccent, Bold: true})
		entry.Indent = cells.Width(it.time+" ") + cells.Width(it.author+" ")
	}
	if it.tag != "" {
		entry.Header = append(entry.Header, transcript.TranscriptSpan{Text: "‹" + it.tag + "› ", Tone: widgets.ToneMuted})
	}
	if it.suffix != "" {
		entry.Header = append(entry.Header, transcript.TranscriptSpan{Text: it.suffix + " ", Tone: widgets.ToneMuted})
	}
	if it.markdown {
		entry.Markdown = it.text
		entry.MarkdownStyle = transcript.TranscriptSpan{Tone: it.tone, Bold: it.bold}
	} else {
		entry.Body = transcript.TranscriptText(it.text, it.tone)
		for i := range entry.Body {
			for j := range entry.Body[i].Spans {
				entry.Body[i].Spans[j].Bold = it.bold
			}
		}
	}
	if it.note != "" {
		tone := widgets.ToneMuted
		if it.noteBad {
			tone = widgets.ToneDanger
		}
		entry.Notes = transcript.TranscriptText(it.note, tone)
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
