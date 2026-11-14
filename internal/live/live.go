// Package live holds what the desktop and terminal UIs say alike of who
// is there, who is typing, how the user hears of a channel, and
// do-not-disturb: the words and marks, worked out once.
package live

import (
	"fmt"
	"slices"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// PresenceOf is a presence list by user.
func PresenceOf(list []chatapi.Presence) map[string]chatapi.PresenceState {
	states := make(map[string]chatapi.PresenceState, len(list))
	for _, presence := range list {
		states[presence.UserID] = presence.State
	}
	return states
}

// Mark is a presence state's mark: ● online, ◐ away, ⊘ busy
// (do-not-disturb), ○ not connected.
func Mark(state chatapi.PresenceState) string {
	switch state {
	case chatapi.PresenceOnline:
		return "●"
	case chatapi.PresenceAway:
		return "◐"
	case chatapi.PresenceBusy:
		return "⊘"
	}
	return "○"
}

// Words is a presence state in words.
func Words(state chatapi.PresenceState) string {
	switch state {
	case chatapi.PresenceOnline:
		return "online"
	case chatapi.PresenceAway:
		return "away"
	case chatapi.PresenceBusy:
		return "do not disturb"
	}
	return "offline"
}

// TypingLine says who is typing in a conversation: a channel (topic ""
// covers its topics too), or one of its topics; "" when nobody is.
func TypingLine(typing []chatapi.Typing, channelID, topicID string, name func(userID string) string) string {
	var who []string
	for _, t := range typing {
		if t.ChannelID != channelID || topicID != "" && t.TopicID != topicID {
			continue
		}
		if n := name(t.UserID); !slices.Contains(who, n) {
			who = append(who, n)
		}
	}
	switch len(who) {
	case 0:
		return ""
	case 1:
		return who[0] + " is typing…"
	case 2:
		return who[0] + " and " + who[1] + " are typing…"
	case 3:
		return who[0] + ", " + who[1] + " and " + who[2] + " are typing…"
	}
	return fmt.Sprintf("%d people are typing…", len(who))
}

// Levels are the notification levels a UI offers, in order, with their
// words.
var Levels = []struct {
	Level chatapi.NotifyLevel
	Words string
}{
	{chatapi.NotifyDefault, "Default: mentions and direct messages"},
	{chatapi.NotifyAll, "Every message"},
	{chatapi.NotifyMentions, "Mentions only"},
	{chatapi.NotifyNone, "Nothing (muted)"},
}

// LevelIndex is a level's place in Levels.
func LevelIndex(level chatapi.NotifyLevel) int {
	for i, l := range Levels {
		if l.Level == level {
			return i
		}
	}
	return 0
}

// QuietFor are the lengths of do-not-disturb a UI offers, with their
// words; 0 lasts until switched off.
var QuietFor = []struct {
	For   time.Duration
	Words string
}{
	{30 * time.Minute, "For 30 minutes"},
	{time.Hour, "For an hour"},
	{8 * time.Hour, "For 8 hours"},
	{0, "Until I turn it off"},
}

// Quiet is do-not-disturb for a length QuietFor offers, from now.
func Quiet(length time.Duration, now time.Time) chatapi.DoNotDisturb {
	if length <= 0 {
		return chatapi.DoNotDisturb{On: true}
	}
	return chatapi.DoNotDisturb{On: true, Until: now.Add(length)}
}

// QuietWords says how do-not-disturb stands: "" when off.
func QuietWords(prefs chatapi.Prefs, now time.Time) string {
	if !prefs.Quiet(now) {
		return ""
	}
	if prefs.DoNotDisturb.Until.IsZero() {
		return "do not disturb"
	}
	return "do not disturb until " + prefs.DoNotDisturb.Until.Local().Format("15:04")
}

// Ago says when, roughly: "just now", "5 minutes ago", "2 hours ago", a date.
func Ago(at, now time.Time) string {
	if at.IsZero() {
		return "never"
	}
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute") + " ago"
	case d < 24*time.Hour:
		return plural(int(d/time.Hour), "hour") + " ago"
	}
	return at.Local().Format("2006-01-02")
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
