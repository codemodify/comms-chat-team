package clientapi

import (
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestUnread(t *testing.T) {
	state := State{
		Channels: []Channel{{Channel: chatapi.Channel{ID: "c1"}, Member: true}, {Channel: chatapi.Channel{ID: "c2"}}},
		Reads:    []chatapi.ReadState{{ChannelID: "c1", LastReadSeq: 5}, {ChannelID: "c1", TopicID: "t2", LastReadSeq: 9}},
	}
	for _, c := range []struct {
		topic  chatapi.Topic
		unread bool
	}{
		{chatapi.Topic{ID: "t1", ChannelID: "c1", LastSeq: 5}, false}, // read in the channel
		{chatapi.Topic{ID: "t1", ChannelID: "c1", LastSeq: 7}, true},  // after it
		{chatapi.Topic{ID: "t2", ChannelID: "c1", LastSeq: 9}, false}, // read in the topic
		{chatapi.Topic{ID: "t3", ChannelID: "c2", LastSeq: 3}, false}, // not a member
	} {
		if got := state.Unread(c.topic); got != c.unread {
			t.Errorf("%+v: unread %v", c.topic, got)
		}
	}
}
