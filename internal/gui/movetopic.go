package gui

import (
	"context"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// runMove moves a message (and its thread) into a topic of channelID, or of
// a new channel named name (topics required), titled title: the server's
// MoveToTopic (clientapi 0.5.0). The topic opens on the right in its
// channel once moved; the message leaves where it was.
func (thisRef *GUI) runMove(messageID, channelID, name, title string) {
	c := thisRef.current()
	if c == nil {
		return
	}
	move := chatapi.TopicMove{ChannelID: c.ID, MessageID: messageID, TargetID: channelID, Title: title}
	if channelID == "" {
		move.NewChannel = &chatapi.NewChannel{Name: name, Topics: chatapi.TopicsRequired}
	}
	go func() {
		topic, err := thisRef.client.MoveToTopic(context.Background(), move)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Not moved: " + reason(err))
				return
			}
			thisRef.reloadUntil(thisRef.known(topic.ChannelID, true), func() {
				thisRef.openChannel(topic.ChannelID)
				thisRef.reloadUntil(func() bool { return thisRef.topicByID(topic.ID) != nil }, func() { thisRef.openTopic(topic.ID) })
				thisRef.told("Moved to #" + channelName(thisRef.state, topic.ChannelID) + " › " + topic.Title + ".")
			})
		})
	}()
}
