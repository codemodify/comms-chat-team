package live

import (
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestTypingLine(t *testing.T) {
	typing := []chatapi.Typing{
		{ChannelID: "c", UserID: "ana"},
		{ChannelID: "c", TopicID: "t", UserID: "bob"},
		{ChannelID: "d", UserID: "cy"},
	}
	name := func(id string) string { return "@" + id }
	for _, check := range []struct{ channel, topic, want string }{
		{"c", "", "@ana and @bob are typing…"},
		{"c", "t", "@bob is typing…"},
		{"d", "", "@cy is typing…"},
		{"e", "", ""},
	} {
		if got := TypingLine(typing, check.channel, check.topic, name); got != check.want {
			t.Errorf("%s/%s: %q, want %q", check.channel, check.topic, got, check.want)
		}
	}
	many := []chatapi.Typing{{ChannelID: "c", UserID: "a"}, {ChannelID: "c", UserID: "b"}, {ChannelID: "c", UserID: "c"}, {ChannelID: "c", UserID: "d"}}
	if got := TypingLine(many, "c", "", name); got != "4 people are typing…" {
		t.Errorf("many: %q", got)
	}
}

func TestQuiet(t *testing.T) {
	now := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	if dnd := Quiet(time.Hour, now); !dnd.On || !dnd.Until.Equal(now.Add(time.Hour)) {
		t.Fatalf("an hour: %+v", dnd)
	}
	if dnd := Quiet(0, now); !dnd.On || !dnd.Until.IsZero() {
		t.Fatalf("until off: %+v", dnd)
	}
	if QuietWords(chatapi.Prefs{DoNotDisturb: chatapi.DoNotDisturb{On: true, Until: now.Add(-time.Minute)}}, now) != "" {
		t.Fatal("an ended do-not-disturb said")
	}
	if got := QuietWords(chatapi.Prefs{DoNotDisturb: chatapi.DoNotDisturb{On: true}}, now); got != "do not disturb" {
		t.Fatalf("%q", got)
	}
	if Ago(now.Add(-5*time.Minute), now) != "5 minutes ago" || Ago(time.Time{}, now) != "never" {
		t.Fatal("Ago")
	}
}
