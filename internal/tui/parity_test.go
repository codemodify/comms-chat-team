package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	ui "goframework.io/terminal-ui"
	"goframework.io/terminal-ui/uitest"
	"goframework.io/terminal/cells"
)

// TestParityWithTheGUI: what the terminal UI took over from the desktop UI
// the owner signed off (2026-11-16), over a real stack, with the GUI's keys
// (the owner, 2026-11-18): Ctrl+K finds people; Ctrl+Shift+R offers the
// quick reactions; a deleted message leaves nothing, a deleted thread's
// first message one line; the hover bar under the message selected moves
// it into a topic; About (Ctrl+I) deletes that topic, lists the members
// (Remove…) and the files, and deletes a channel (its name typed back, the
// password asked); the rail's panes, search's results in the
// conversation's place, the recent searches kept; Browse (Ctrl+Shift+J)
// joins a channel; New channel has the GUI's fields; Settings (Ctrl+,) has
// Privacy, Appearance (Light or Dark) and About.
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

	// Ctrl+Shift+R: the quick reactions first (👍 👀 ✅ 🔥); the fourth
	// taken.
	selectMessage("hello from bob")
	driver.Press("ctrl+shift+r")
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

	// About (Ctrl+I) holds the channel's; the message selected is moved
	// the GUI's way, from its hover bar: bob's message into a topic of
	// #support.
	view.pane.SetSelected("")
	driver.Press("ctrl+i")
	driver.Wait(shows(driver, "Members…", "Files…", "Conversations", "Group"))
	if strings.Contains(driver.Screen(), "Move to topic…") {
		t.Fatal("About offers Move to topic…: the hover bar has it")
	}
	driver.Press("escape")
	selectMessage("hello from bob")
	driver.Wait(shows(driver, "👍  👀  ✅  🔥  More reactions…  Reply  Move to topic…"))
	clickCell(t, driver, "Move to topic…")
	driver.Wait(shows(driver, "Move to a topic", "To the channel", "(•) #support", "As the topic", "hello from bob"))
	driver.Press("tab", "tab", "enter") // Move
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 1 && topics[0].Title == "hello from bob"
	})
	driver.Wait(shows(driver, "Moved to #support", "Reply in the topic hello from bob"))

	// About › Delete topic…: asked, then gone.
	driver.Press("ctrl+i")
	driver.Wait(shows(driver, "The topic hello from bob", "Rename topic…", "Delete topic…"))
	clickOn(t, driver, "Delete topic…")
	driver.Wait(shows(driver, "Delete “hello from bob”?", "can't be undone"))
	driver.Press("tab", "enter") // Cancel is the default (R211): Tab to Delete
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 0
	})

	// Back in #general: Members… (Remove…, asked), Files….
	driver.Press("ctrl+k")
	driver.Type("general")
	driver.Press("enter")
	driver.Wait(shows(driver, "Message #general"))
	driver.Press("ctrl+i")
	driver.Wait(shows(driver, "Members…"))
	clickOn(t, driver, "Members…")
	driver.Wait(shows(driver, "Members · 2", "@bob", "(you)", "Remove…", "Message", "Back to the channel"))
	clickOn(t, driver, "Remove…")
	driver.Wait(shows(driver, "from #general?", "They can be added again."))
	driver.Press("tab", "enter") // Cancel is the default (R211): Tab to Remove
	driver.Wait(func() bool {
		state, _ := s.daemon.State(ctx)
		channel := channelIn(state, s.general.ID)
		return channel != nil && !slices.Contains(channel.Members, s.bob.UserID)
	})
	driver.Press("ctrl+i")
	driver.Wait(shows(driver, "Files…"))
	clickOn(t, driver, "Files…")
	driver.Wait(shows(driver, "Newest first.", "No files in this channel yet."))
	driver.Press("escape")

	// About › Delete channel…: its name typed back, the password asked.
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
	driver.Press("ctrl+i")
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

	// The rail: Ctrl+F shows the search pane, its results take the
	// conversation's place (Escape goes back); it keeps the recent
	// searches and the pane, in its file too.
	driver.Press("ctrl+f")
	driver.Wait(shows(driver, "RECENT", "from:@handle"))
	driver.Type("invoice")
	driver.Press("enter")
	driver.Wait(shows(driver, "Results for “invoice”", "Nothing found for “invoice”."))
	driver.Press("escape")
	driver.Wait(shows(driver, "Message #general", "RECENT", "invoice"))
	if kept, err := os.ReadFile(state); err != nil || !strings.Contains(string(kept), "invoice") || !strings.Contains(string(kept), `"pane": "search"`) {
		t.Fatalf("the state file: %q %v", kept, err)
	}
	clickRail(driver, view, paneDirect)
	driver.Wait(shows(driver, "DIRECT MESSAGES", "Start a conversation"))
	clickRail(driver, view, paneChannels)
	driver.Wait(shows(driver, "CHANNELS", "Browse"))
	view.composer.Focus()

	// Browse channels (Ctrl+Shift+J) in the conversation's place: the
	// channels not joined, Join.
	if _, err := s.core.CreateChannel(ctx, s.bob, chatapi.NewChannel{Name: "random"}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(func() bool { state, _ := s.daemon.State(ctx); return channelNamed(state, "random") != nil })
	if strings.Contains(driver.Screen(), "#random") {
		t.Fatal("the sidebar lists a channel not joined")
	}
	driver.Press("ctrl+shift+j")
	driver.Wait(shows(driver, "Browse channels", "All", "Not joined", "Joined", "Archived", "# general", "Joined ✓"))
	driver.Type("random")
	driver.Wait(shows(driver, "# random", "Join"))
	clickLast(t, driver, "Join")
	driver.Wait(shows(driver, "You joined #random.", "Message #random"))
	driver.Press("escape") // the toast

	// New channel: the GUI's fields; the name made a slug.
	driver.Press("ctrl+n")
	driver.Wait(shows(driver, "New channel", "Purpose", "Who can find it", "Conversations", "Group", "Add people"))
	driver.Type("Release Notes")
	driver.Wait(shows(driver, "#release-notes"))
	driver.Press("enter")
	driver.Wait(shows(driver, "Message #release-notes"))

	// Settings (Ctrl+,): Privacy, Appearance (Light, the default, or
	// Dark, kept) and About after the account (and Admin).
	driver.Press("ctrl+,")
	driver.Wait(shows(driver, "Privacy", "Read receipts: on", "Appearance", "Light", "Dark", "About", "comms-chat-team-tui"))
	clickLast(t, driver, "Dark")
	driver.Wait(func() bool { kept, _ := os.ReadFile(state); return strings.Contains(string(kept), `"theme": "dark"`) })
	if name := driver.App.Theme().Name; name != "dark" {
		t.Fatalf("Dark picked, the theme is %q", name)
	}
	if StartTheme("", state) == nil || StartTheme("", filepath.Join(t.TempDir(), "none")) == nil {
		t.Fatal("no start theme")
	}
	driver.Press("escape")
}

// TestChannelDialogByKeys: the channel dialog by keys, as the gate drives
// it in the VM (e2e/smoke/vm.py): in About (Ctrl+I; an admin, in a channel
// they did not make) Files… is 9 Tabs from the name; from the composer,
// Shift+Tab to the messages and Up selects the newest, whose hover bar's
// Move to topic… is clicked; in the topics channel they made, the topic
// open, Delete channel… is 11 and Delete topic… 14.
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

	driver.Press("ctrl+i")
	driver.Wait(shows(driver, "Files…"))
	tabs(9)
	driver.Wait(shows(driver, "Newest first."))
	driver.Press("escape")

	driver.Type("moving this from the terminal")
	driver.Press("shift+enter")
	driver.Wait(shows(driver, "moving this from the terminal"))
	driver.Press("shift+tab", "up")
	driver.Wait(shows(driver, "Move to topic…"))
	clickCell(t, driver, "Move to topic…")
	driver.Wait(shows(driver, "Move to a topic", "(•) #support"))
	driver.Press("tab", "tab", "enter")
	driver.Wait(shows(driver, "Moved to #support", "Reply in the topic moving this from the terminal"))

	driver.Press("ctrl+i")
	driver.Wait(shows(driver, "Delete topic…"))
	tabs(14)
	driver.Wait(shows(driver, "Delete “moving this from the terminal”?"))
	driver.Press("tab", "enter") // Cancel is the default (R211): Tab to Delete
	driver.Wait(func() bool {
		topics, _ := s.core.Topics(ctx, s.ana, chatapi.TopicQuery{ChannelID: s.help.ID})
		return len(topics) == 0
	})
	driver.Wait(shows(driver, "Message #support"))

	driver.Press("ctrl+i")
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

// clickCell clicks the middle of the first text on the screen, counting
// the cells before it (an emoji takes two).
func clickCell(t *testing.T, driver *uitest.Driver, text string) {
	t.Helper()
	for y, line := range driver.Lines() {
		if x := strings.Index(line, text); x >= 0 {
			driver.Click(cells.Width(line[:x])+cells.Width(text)/2, y)
			return
		}
	}
	t.Fatalf("no %q on the screen", text)
}

func channelNamed(state clientapi.State, name string) *clientapi.Channel {
	for i := range state.Channels {
		if state.Channels[i].Name == name {
			return &state.Channels[i]
		}
	}
	return nil
}

// clickRail clicks a button of the rail.
func clickRail(driver *uitest.Driver, view *TUI, pane int) {
	var b ui.Rect
	driver.App.Do(func() { b = ui.NodeOf(view.rail[pane]).Bounds() })
	driver.Settle()
	driver.Click(b.X+b.Width/2, b.Y+b.Height/2)
}

// TestTheGUIsKeys: the keys are the GUI's (the owner, 2026-11-18). Under
// the kitty keyboard protocol: Shift+Enter sends and Enter starts a line,
// Ctrl+R replies in the selected message's thread, "(edited)" shows the
// earlier texts, no key hints. In an older terminal: Alt+Enter sends, the
// keys it cannot send are on Alt+ that key (Alt+Shift+J Browse, Alt+I
// About, Alt+, Settings, Alt+Shift+Y 👍), and the key hints line says so.
func TestTheGUIsKeys(t *testing.T) {
	start := func(t *testing.T, options ...uitest.Option) (*stack, *uitest.Driver, *TUI) {
		s := newStack(t)
		driver := uitest.NewDriver(t, append([]uitest.Option{uitest.Size(120, 34)}, options...)...)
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
		return s, driver, view
	}
	ctx := context.Background()

	t.Run("kitty", func(t *testing.T) {
		s, driver, view := start(t)
		if strings.Contains(driver.Screen(), "Send") || strings.Contains(driver.Screen(), "Alt+") {
			t.Fatal("key hints under the kitty protocol")
		}
		driver.Type("two")
		driver.Press("enter")
		driver.Type("lines")
		driver.Press("shift+enter")
		driver.Wait(func() bool { texts := s.texts(t, s.general.ID); return len(texts) == 2 && texts[1] == "two\nlines" })
		var sent chatapi.Message
		driver.Wait(func() bool {
			for _, m := range view.messages {
				if m.Text == "two\nlines" {
					sent = m
					return true
				}
			}
			return false
		})
		if _, err := s.core.Edit(ctx, s.ana, chatapi.MessageEdit{ID: sent.ID, Text: "two lines, edited"}); err != nil {
			t.Fatal(err)
		}
		driver.Wait(shows(driver, "(edited) two lines, edited"))
		clickCell(t, driver, "(edited)")
		driver.Wait(shows(driver, "Earlier texts", "Until "))
		driver.Press("escape")
		view.pane.Focus()
		driver.Press("up")
		driver.Press("ctrl+r")
		driver.Wait(shows(driver, "new thread", "Reply in a new thread"))
	})

	t.Run("older terminal", func(t *testing.T) {
		s, driver, view := start(t, uitest.Legacy())
		driver.Wait(shows(driver, "Alt+Shift+J Browse", "Alt+I About", "Alt+, Settings"))
		view.composer.Focus()
		driver.Type("from an old terminal")
		driver.Press("alt+enter")
		driver.Wait(func() bool {
			texts := s.texts(t, s.general.ID)
			return len(texts) == 2 && texts[1] == "from an old terminal"
		})
		driver.Wait(shows(driver, "@ana from an old terminal"))
		view.pane.Focus()
		driver.Press("up")
		driver.Press("alt+shift+y")
		driver.Wait(func() bool {
			page, _ := s.core.History(ctx, s.ana, chatapi.HistoryQuery{ChannelID: s.general.ID})
			for _, m := range page.Messages {
				if m.Text == "from an old terminal" {
					return len(m.Reactions) == 1 && m.Reactions[0].Emoji == "👍"
				}
			}
			return false
		})
		driver.Press("alt+shift+j")
		driver.Wait(shows(driver, "Browse channels", "Not joined"))
		driver.Press("escape")
		driver.Press("alt+i")
		driver.Wait(shows(driver, "Members…", "Files…"))
		driver.Press("escape")
		driver.Press("alt+,")
		driver.Wait(shows(driver, "Privacy", "Appearance"))
		driver.Press("escape")
	})
}

// TestNoTerminalOnlyKeys (the owner, 2026-11-18): the TUI has the GUI's
// keys only: Ctrl+C no longer quits, Ctrl+L and Ctrl+Z are not
// terminal-ui's redraw and suspend. The GUI's Discard moved from Alt+X to
// Escape twice: a message the server refused (over core.MaxText) says so;
// with nothing to step back from the first Escape only says "Press Escape
// again to discard" and keeps it, any other key takes that back, a second
// Escape straight after discards it. Then Alt+X quits, as in every suite
// TUI. (Wide, so that the note is one line.)
func TestNoTerminalOnlyKeys(t *testing.T) {
	s := newStack(t)
	driver := uitest.NewDriver(t, uitest.Size(220, 34))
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
	driver.Press("ctrl+c", "ctrl+l")
	driver.Settle()
	select {
	case <-driver.App.Done():
		t.Fatal("a terminal-only key quit")
	default:
	}
	for _, name := range []string{"app.redraw", "app.suspend"} {
		if command, ok := driver.App.Command(name); ok && len(command.Keys) > 0 {
			t.Errorf("%s still on %v", name, command.Keys)
		}
	}
	if command, ok := driver.App.Command("app.quit"); !ok || !slices.Equal(command.Keys, []string{"alt+x"}) {
		t.Errorf("app.quit: %+v, not Alt+X alone", command)
	}
	if _, ok := driver.App.Command("outbox.discard"); ok {
		t.Error("Discard still has a command of its own (Alt+X)")
	}

	ctx := context.Background()
	if _, err := c.Send(ctx, clientapi.Outgoing{ChannelID: s.general.ID, Text: strings.Repeat("x", core.MaxText+1)}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "✗ not sent: ", "Escape twice discards"))
	outboxLeft := func() int {
		state, _ := c.State(ctx)
		return len(state.Outbox)
	}
	view.composer.Focus()
	driver.Type("a draft")
	driver.Press("escape")
	driver.Wait(shows(driver, "Press Escape again to discard"))
	if outboxLeft() != 1 || !strings.Contains(driver.Screen(), "a draft") {
		t.Fatalf("the first Escape: outbox %d", outboxLeft())
	}
	driver.Press("left")
	driver.Wait(shows(driver, "Escape twice discards"))
	driver.Press("escape")
	driver.Wait(shows(driver, "Press Escape again to discard"))
	driver.Press("escape")
	driver.Wait(func() bool { return outboxLeft() == 0 && !strings.Contains(driver.Screen(), "not sent") })
	if !strings.Contains(driver.Screen(), "a draft") {
		t.Fatal("the draft went with it")
	}

	driver.Press("alt+x")
	select {
	case <-driver.App.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Alt+X did not quit")
	}
}
