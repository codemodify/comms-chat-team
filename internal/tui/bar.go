package tui

import (
	"context"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	open "goframework.io/system-open"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/transcript"
)

// linkPrefix starts the addresses of the message pane's own links: the
// hover bar's actions, "(edited)", a thread's line.
const linkPrefix = "comms-chat-team:"

// barOf is the GUI's hover bar for a message (the owner, 2026-11-15), shown
// under the message selected, each action a link a click follows: the
// quick reactions and more, reply in thread, edit, move to topic, delete,
// save its files, approve; the GUI's conditions for each.
func (thisRef *TUI) barOf(c *clientapi.Channel, m chatapi.Message) []transcript.Span {
	me := thisRef.state.Me
	member := c != nil && c.Member && !c.Archived
	thread := thisRef.topic != "" || thisRef.threadOf != "" || thisRef.newTopic != ""
	var out []transcript.Span
	add := func(text, action string) {
		if len(out) > 0 {
			out = append(out, transcript.Span{Text: "  "})
		}
		out = append(out, transcript.Span{Text: text, Tone: widgets.ToneAccent, Link: linkPrefix + "bar:" + action + ":" + m.ID})
	}
	if member {
		for _, emoji := range quickReactions {
			add(emoji, emoji)
		}
		add("More reactions…", "react")
	}
	if t := thisRef.topicByID(m.TopicID); !thread && (m.TopicID == "" || t != nil && t.RootID == m.ID) && c != nil && c.Topics != chatapi.TopicsRequired {
		add("Reply", "reply")
	}
	if m.AuthorID == me.ID && member {
		add("Edit", "edit")
	}
	if member && !thread && c.Topics != chatapi.TopicsRequired && !c.Direct && m.TopicID == "" {
		add("Move to topic…", "move")
	}
	if (m.AuthorID == me.ID || me.Role.Admin()) && member {
		add("Delete", "delete")
	}
	if len(m.Files) > 0 {
		add("Save files", "save")
	}
	if m.AwaitingApproval && member {
		add("Approve", "approve")
	}
	return out
}

// followLink does what a link of the message pane stands for: a bar's
// action, "(edited)" the earlier texts, a thread's line the thread.
// An address in a message opens with the system's handler, as the GUI's
// (goframework's system-open: web and mail addresses only).
func (thisRef *TUI) followLink(link string) {
	rest, ok := strings.CutPrefix(link, linkPrefix)
	if !ok {
		thisRef.app.Go(func(context.Context) {
			if err := open.URI(link); err != nil {
				thisRef.app.Do(func() { widgets.Notify(thisRef.app, "Not opened: "+err.Error(), widgets.Failure) })
			}
		})
		return
	}
	kind, rest, _ := strings.Cut(rest, ":")
	switch kind {
	case "bar":
		action, id, _ := strings.Cut(rest, ":")
		thisRef.act(action, id)
	case "history":
		thisRef.act("history", rest)
	case "thread":
		thisRef.openThread(rest)
	}
}
