package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/terminal-ui/uitest"
)

// TestParityWithTheGUI: what the terminal UI took over from the desktop UI
// the owner signed off (2026-11-16), over a real stack: Ctrl+K finds people;
// r offers the quick reactions; a deleted message leaves nothing, a deleted
// thread's first message one line; the channel dialog (Alt+C) moves the
// message selected into a topic, deletes that topic, lists the members
// (Remove…) and the files, and deletes a channel (its name typed back, the
// password asked); search keeps the recent searches; New channel has the
// GUI's fields; Settings has Privacy and About.
func TestParityWithTheGUI(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	driver := uitest.NewDriver(t, uitest.Size(140, 44))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", driver.Screen())
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	state := filepath.Join(t.TempDir(), "comms-chat-team-tui-state.json")
	view.SetStateFile(state)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "#general", "hello from bob"))
	selectMessage := func(text string) chatapi.Message {
		t.Helper()
		view.pane.Focus()
		for _, m := range view.messages {
			if m.Text == text {
				view.pane.SetSelected(m.ID)
				return m
			}
		}
		t.Fatalf("no message %q", text)
		return chatapi.Message{}
	}
	history := func(channel string) []chatapi.Message {
		page, err := s.core.History(ctx, s.ana, chatapi.HistoryQuery{ChannelID: channel})
		if err != nil {
			t.Fatal(err)
		}
		return page.Messages
	}

	// Ctrl+K: channels and people; bob has no direct conversation yet.
	driver.Press("ctrl+k")
	driver.Type("bo")
	driver.Wait(shows(driver, "@bob", "new direct message"))
	driver.Press("escape")
	view.composer.Focus()

	// r: the quick reactions first (👍 👀 ✅ 🔥); the fourth taken.
	selectMessage("hello from bob")
	driver.Press("r")
	driver.Wait(shows(driver, "React", "👍", "👀", "✅", "🔥", "another emoji"))
	driver.Press("tab", "tab", "tab", "enter")
	driver.Wait(func() bool {
		for _, m := range history(s.general.ID) {
			if m.Text == "hello from bob" && slices.ContainsFunc(m.Reactions, func(r chatapi.Reactions) bool { return r.Emoji == "🔥" }) {
				return true
			}
		}
		return false
	})

	// A deleted message leaves nothing; a deleted thread's first message
	// keeps one line, its replies reachable.
	gone, _ := s.core.Send(ctx, s.ana, chatapi.Outgoing{ChannelID: s.general.ID, Text: "soon gone", ClientMsgID: "a1"})
	root, _ := s.core.Send(ctx, s.ana, chatapi.Outgoing{ChannelID: s.general.ID, Text: "a root to delete", ClientMsgID: "a2"})
	if _, err := s.core.Send(ctx, s.bob, chatapi.Outgoing{ChannelID: s.general.ID, ThreadOf: root.ID, Text: "a reply that stays", ClientMsgID: "b9"}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "soon gone", "a root to delete", "↳ 1 reply"))
	s.core.Delete(ctx, s.ana, gone.ID)
	s.core.Delete(ctx, s.ana, root.ID)
	driver.Wait(func() bool {
		screen := driver.Screen()
		return !strings.Contains(screen, "soon gone") && // (the thread keeps its title in the threads' list)
			strings.Contains(screen, "Deleted; its thread stays.") && strings.Contains(screen, "↳ 1 reply") && !strings.Contains(screen, "(deleted)")
	})

	// Alt+C › Move to topic…: bob's message into a topic of #support.
	selectMessage("hello from bob")
	driver.Press("alt+c")
	driver.Wait(shows(driver, "The message selected", "Move to topic…", "Members…", "Files…", "Conversations", "Group"))
	clickOn(t, driver, "Move to topic…")
	driver.Wait(shows(driver, "Move to a topic", "To the channel", "#support", "As the topic", "hello from bob"))
	clickLast(t, driver, "Move")
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 1 && topics[0].Title == "hello from bob"
	})
	driver.Wait(shows(driver, "Moved to #support", "Reply in the topic hello from bob"))

	// Alt+C › Delete topic…: asked, then gone.
	driver.Press("alt+c")
	driver.Wait(shows(driver, "The topic hello from bob", "Rename topic…", "Delete topic…"))
	clickOn(t, driver, "Delete topic…")
	driver.Wait(shows(driver, "Delete “hello from bob”?", "can't be undone"))
	driver.Press("enter")
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 0
	})

	// Back in #general: Members… (Remove…, asked), Files….
	driver.Press("ctrl+k")
	driver.Type("general")
	driver.Press("enter")
	driver.Wait(shows(driver, "Message #general"))
	driver.Press("alt+c")
	driver.Wait(shows(driver, "Members…"))
	clickOn(t, driver, "Members…")
	driver.Wait(shows(driver, "Members · 2", "@bob", "(you)", "Remove…", "Message", "Back to the channel"))
	clickOn(t, driver, "Remove…")
	driver.Wait(shows(driver, "from #general?", "They can be added again."))
	driver.Press("enter")
	driver.Wait(func() bool {
		state, _ := s.daemon.State(ctx)
		channel := channelIn(state, s.general.ID)
		return channel != nil && !slices.Contains(channel.Members, s.bob.UserID)
	})
	driver.Press("alt+c")
	driver.Wait(shows(driver, "Files…"))
	clickOn(t, driver, "Files…")
	driver.Wait(shows(driver, "Newest first.", "No files in this channel yet."))
	driver.Press("escape")

	// Alt+C › Delete channel…: its name typed back, the password asked.
	scratch, err := s.core.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "scratch"})
	if err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "#scratch")) // in the sidebar, so the switcher has it
	driver.Press("ctrl+k")
	driver.Type("scratch")
	driver.Wait(shows(driver, "Switch to"))
	driver.Press("enter")
	driver.Wait(shows(driver, "Message #scratch"))
	driver.Press("alt+c")
	driver.Wait(shows(driver, "Delete channel…"))
	clickOn(t, driver, "Delete channel…")
	driver.Wait(shows(driver, "Delete #scratch?", "Type its name to confirm"))
	driver.Type("scratch")
	driver.Press("enter")
	driver.Wait(shows(driver, "Confirm it's you"))
	driver.Type("correct horse")
	driver.Press("enter")
	driver.Wait(func() bool {
		state, _ := s.daemon.State(ctx)
		return channelIn(state, scratch.ID) == nil
	})
	driver.Wait(shows(driver, "Message #general"))

	// Search keeps its recent searches, in its file too.
	driver.Press("ctrl+f")
	driver.Type("invoice")
	driver.Press("enter")
	driver.Wait(shows(driver, "Nothing found."))
	driver.Press("escape")
	driver.Press("ctrl+f")
	driver.Wait(shows(driver, "Recent", "↺ invoice"))
	driver.Press("escape")
	if kept, err := os.ReadFile(state); err != nil || !strings.Contains(string(kept), "invoice") {
		t.Fatalf("the state file: %q %v", kept, err)
	}

	// New channel: the GUI's fields; the name made a slug.
	driver.Press("ctrl+n")
	driver.Wait(shows(driver, "New channel", "Purpose", "Who can find it", "Conversations", "Group", "Add people"))
	driver.Type("Release Notes")
	driver.Wait(shows(driver, "#release-notes"))
	driver.Press("enter")
	driver.Wait(shows(driver, "Message #release-notes"))

	// Settings: Privacy and About after the account (and Admin).
	driver.Press("alt+m")
	driver.Wait(shows(driver, "Privacy", "Read receipts: on", "About", "comms-chat-team-tui"))
	driver.Press("escape")
}

// TestChannelDialogByKeys: the channel dialog by keys alone, as the gate
// drives it in the VM (e2e/smoke/vm.py): from the composer, Shift+Tab to
// the messages and Up selects the newest; in Alt+C (an admin, in a channel
// they did not make, a message selected) Files… is 9 Tabs from the name,
// Move to topic… 11; in the topics channel they made, the topic open,
// Delete channel… is 11 and Delete topic… 14.
func TestChannelDialogByKeys(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	driver := uitest.NewDriver(t, uitest.Size(140, 44))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", driver.Screen())
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "#general", "hello from bob"))
	tabs := func(n int) {
		for i := 0; i < n; i++ {
			driver.Press("tab")
		}
		driver.Press("enter")
	}

	driver.Press("alt+c")
	driver.Wait(shows(driver, "Files…"))
	tabs(9)
	driver.Wait(shows(driver, "Newest first."))
	driver.Press("escape")

	driver.Type("moving this from the terminal")
	driver.Press("enter")
	driver.Wait(shows(driver, "moving this from the terminal"))
	driver.Press("shift+tab", "up")
	driver.Press("alt+c")
	driver.Wait(shows(driver, "Move to topic…"))
	tabs(11)
	driver.Wait(shows(driver, "Move to a topic", "(•) #support"))
	driver.Press("tab", "tab", "enter")
	driver.Wait(shows(driver, "Moved to #support", "Reply in the topic moving this from the terminal"))

	driver.Press("alt+c")
	driver.Wait(shows(driver, "Delete topic…"))
	tabs(14)
	driver.Wait(shows(driver, "Delete “moving this from the terminal”?"))
	driver.Press("enter")
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 0
	})
	driver.Wait(shows(driver, "Message #support"))

	driver.Press("alt+c")
	driver.Wait(shows(driver, "Delete channel…"))
	tabs(11)
	driver.Wait(shows(driver, "Delete #support?"))
	driver.Type("support")
	driver.Press("enter")
	driver.Wait(shows(driver, "Confirm it's you"))
	driver.Type("correct horse")
	driver.Press("enter")
	driver.Wait(func() bool {
		state, _ := s.daemon.State(ctx)
		return channelIn(state, s.help.ID) == nil
	})
	driver.Wait(shows(driver, "Message #general"))
}
