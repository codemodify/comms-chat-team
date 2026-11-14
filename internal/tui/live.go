package tui

import (
	"context"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/live"
)

var _ interface {
	Presence([]chatapi.Presence)
	Typing([]chatapi.Typing)
} = (*TUI)(nil)

// Presence is told who is there (clientapi.LiveUI): the sidebar's direct
// conversations and the status bar show it.
func (thisRef *TUI) Presence(list []chatapi.Presence) {
	thisRef.app.Do(func() {
		thisRef.presence = live.PresenceOf(list)
		thisRef.sidebar.Invalidate()
		thisRef.showStatus()
	})
}

// Typing is told who is typing (clientapi.LiveUI): the line above the
// composer says it for the conversation open.
func (thisRef *TUI) Typing(list []chatapi.Typing) {
	thisRef.app.Do(func() {
		thisRef.typing = list
		thisRef.showTyping()
	})
}

// showTyping says who is typing in the conversation open.
func (thisRef *TUI) showTyping() {
	text := live.TypingLine(thisRef.typing, thisRef.channel, thisRef.topic, func(id string) string { return "@" + thisRef.handles[id] })
	thisRef.typingLine.SetText(text)
	thisRef.typingLine.SetHidden(text == "")
}

// typed tells the daemon the user is typing in the conversation open, every
// half of chatapi.TypingFor at most while they type.
func (thisRef *TUI) typed(text string) {
	channel := thisRef.current()
	if text == "" || channel == nil || !channel.Member || time.Since(thisRef.lastTyping) < chatapi.TypingFor/2 {
		return
	}
	thisRef.lastTyping = time.Now()
	typing := chatapi.Typing{ChannelID: channel.ID, TopicID: thisRef.topic}
	client := thisRef.client
	thisRef.app.Go(func(ctx context.Context) { client.Typing(ctx, typing) })
}

// presenceMark is how a direct conversation's other person is there: ●
// online, ◐ away, ⊘ busy (do-not-disturb), ○ not connected.
func (thisRef *TUI) presenceMark(userID string) string {
	return live.Mark(thisRef.presence[userID])
}
