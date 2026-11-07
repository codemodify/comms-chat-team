package clientapi

import (
	"strings"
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

func TestKeepOlder(t *testing.T) {
	messages := func(ids ...string) []chatapi.Message {
		var out []chatapi.Message
		for _, id := range ids {
			out = append(out, chatapi.Message{ID: id})
		}
		return out
	}
	ids := func(page chatapi.HistoryPage) (out []string) {
		for _, m := range page.Messages {
			out = append(out, m.ID)
		}
		return out
	}
	shown := messages("a", "b", "c", "d")
	for _, c := range []struct {
		page chatapi.HistoryPage
		want string
		more bool
	}{
		{chatapi.HistoryPage{Messages: messages("c", "d", "e"), More: true}, "a b c d e", false},   // the older kept, their more
		{chatapi.HistoryPage{Messages: messages("a", "b", "c", "d"), More: true}, "a b c d", true}, // nothing older shown
		{chatapi.HistoryPage{Messages: messages("x", "y"), More: true}, "x y", true},               // not reaching them
		{chatapi.HistoryPage{}, "", false},
	} {
		got := KeepOlder(shown, false, c.page)
		if strings.Join(ids(got), " ") != c.want || got.More != c.more {
			t.Errorf("%v: %v more %v", ids(c.page), ids(got), got.More)
		}
	}
}
