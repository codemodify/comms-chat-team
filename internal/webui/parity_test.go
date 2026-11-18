package webui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// TestThePageFollowsTheDesktopUI: the embedded page has the desktop UI's
// shape (signed off 2026-11-16, internal/gui) in its own look: the top bar
// with the avatar's popover, Admin and Settings; the problem strip; the rail
// (direct messages, channels, search with the recent searches); Browse
// channels; the conversation's header buttons; the details panel (thread,
// threads, members, files, About with Delete channel) beside a divider; the
// hover bar (quick reactions, more, reply, edit, move, delete, save,
// approve); Move to topic; a topic's delete; Settings' sections; the
// composer's keys (Shift+Enter sends). Its styles are in index.html. The
// page itself runs in the VM's browser (e2e/smoke/vm.py).
func TestThePageFollowsTheDesktopUI(t *testing.T) {
	index, err := fsReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".topbar", ".problem", ".rail-button", ".side-row .bell", ".divider", ".work.with-panel", ".panel-head", ".message .tools",
		".popover", ".emoji-grid", ".topic-list", ".explore-row", ".settings-nav", ".setting {", `:root[data-theme="dark"]`, ".message.selected", ".explore-row.selected"} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html has no %s", want)
		}
	}
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// the top bar, the avatar's popover, the problem strip
		`"account"`, `"admin"`, `"settings"`, "Settings (Ctrl+,)", "Do not disturb", "30 min", "1 hour", "8 hours", "Until I turn it off", "Turn it off",
		"Account and security…", "Sign out of this device…", "Reconnecting to comms-chat-teamd…", "Can't reach ", " · trying again", "Catching up…", " will send when ",
		// the rail, the sidebar, search
		"rail-", "Direct messages", "Channels", "Search (Ctrl+F)", "RECENT", "search-field", "recent-searches",
		"Words, and from:@handle, in:#channel, topic:title, before:2026-11-03, after:2026-11-01.", "Start a conversation with +",
		"New direct message (Ctrl+O)", "Browse channels (Ctrl+Shift+J)", "New channel in ", ": no notifications, dimmed in the list", "Unmute ", "Results for “",
		// Browse
		"Browse channels", "Find a channel by its name or purpose", "Not joined", "Joined", "Archived", "Joined ✓", "You joined #",
		// the header and the details panel
		"header-members", "header-threads", "header-files", "header-about", "About this channel (Ctrl+I)", "About this conversation (Ctrl+I)", "+ New topic",
		"panel-title", "panel-close", "Close (Escape)", "thread-composer", "Reply in ", "Replies to a message show here: “Reply in thread” on its bar.",
		"Find a member", "+ Add people…", "Remove from channel", " from #", "Newest first. A click saves one.", "See all", "No purpose yet.",
		"Default: direct messages and mentions.", "Read receipts in this channel", "Threads: messages flow, any can start a thread.", "Leave channel",
		"You can join again from Browse channels.", "Archive channel", "Archived · read-only", "Unarchive", "Delete channel…", "about-delete",
		"A bridged channel is deleted once its bridge is removed (Admin › Bridges).", "Type the channel's name to confirm", "Archive keeps it read-only instead.",
		"Rename the topic", "Resolve the topic", "Reopen the topic", "Delete the topic…", " and their files go from the server for everyone; it can't be undone.",
		"divider", "The details panel's width",
		// messages
		"Deleted; its thread stays.", "React with ", "👍", "👀", "✅", "🔥", "More reactions…", "Reply in thread", "Edit", "Move to topic…: the message and its thread",
		"Delete", "Save its files", "Approve: send it publicly", "Delete for everyone?", "Send publicly to ", "Shift+Enter saves · Escape cancels",
		"Edited: click for the earlier texts", "Earlier texts", "No earlier text kept.", " · last ", " · new", "Not sent: ", "Retry", "Discard", "Send it again (Alt+R)",
		"Drop it (Escape twice)", " · Press Escape again to discard", "discard-hint",
		"Find an emoji", "Recently used",
		// Move to topic
		"Move to a topic", "move-target", "move-new-channel", "move-title", "A new channel…", "To the channel", "As the topic", "Moved to #",
		" into a topic of the channel chosen, which keeps every message in a topic.",
		// the composer, making and finding
		"Send (Shift+Enter)", "Insert an emoji", "Attach a file (Ctrl+U)", "Topic: what is it about?", "The topic's first message",
		"Internal note", "Public on ", "New channel", " exists: Browse channels opens it.", "Public: anyone in the org can browse and join it.",
		"Private: only the people added see it.", "Every message belongs to a named topic, like a ticket.", "Add people (optional)", "New message",
		"Type a name or handle; Return opens.", "Jump to a channel or a person", " · new direct message",
		// Settings
		"Profile", "Sign-in and security", "Devices", "Notifications", "Privacy", "Appearance", "About", "Sign out…", "Your handle: people mention you with it.",
		"Two-step sign-in", "Add a passkey…", "Send and see read receipts", "How this page looks, in this browser.", "theme-", `"Light"`, `"Dark"`, "comms-chat-team-wui",
		"The org on this server.", "Sign this device out?",
		// the calls behind them
		".MoveToTopic(", ".DeleteChannel(", ".DeleteTopic(", ".EditHistory(", ".ChannelFiles(", ".Directory(", ".RemoveMembers(", ".UpdateTopic(", ".SendReceipts(",
		".Reauthenticate(", ".OpenDirect(", ".CreateChannel(", ".Retry(", ".Discard(", ".BeginPasskey(",
	} {
		if !strings.Contains(script, bundled(want)) {
			t.Errorf("app.js has no %q", want)
		}
	}
	// Shift+Enter sends, in the composer and the thread's; Enter alone starts a line.
	if n := len(shiftEnterSends.FindAllString(script, -1)); n < 2 {
		t.Errorf("app.js sends on Shift+Enter in %d composers, want the conversation's and the thread's", n)
	}
	// The message selected (Up and Down in the messages) and the GUI's keys
	// on it: Ctrl+R, Ctrl+Shift+Y/R/E/D/A/S (the owner, 2026-11-18).
	for _, want := range []string{"Select a message first: click it, or Up and Down in the messages.", `y:"thumbsup"`, `r:"react"`, `e:"edit"`, `d:"delete"`,
		`a:"approve"`, `s:"save"`} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js has no %q", want)
		}
	}
	// The page's own choices gone, done as the GUI does (the owner,
	// 2026-11-18): no browser notifications row (its words), no double
	// click on a member, no prefers-color-scheme (Light, the default, or
	// Dark). Settings › Notifications has the one button the owner asked
	// for (round 3): Let this browser show notifications.
	if !strings.Contains(script, "Let this browser show notifications") || !strings.Contains(script, "allow-notifications") {
		t.Error("app.js has no Let this browser show notifications button")
	}
	for _, gone := range []string{"This browser's notifications", "ondblclick", "Double-click: a direct message",
		"Ctrl+K switches"} { // the composer's key hints line: the window has none
		if strings.Contains(script, gone) {
			t.Errorf("app.js still has %q", gone)
		}
	}
	// Discard moved from Alt+X to Escape twice (the owner, 2026-11-18): the
	// page binds no Alt+X.
	if altX.MatchString(script) || strings.Contains(script, "(Alt+X)") {
		t.Error("app.js still takes Alt+X")
	}
	if strings.Contains(index, "prefers-color-scheme") {
		t.Error("index.html follows the browser's light or dark")
	}
	// The keys a browser keeps are not taken: Ctrl+N, Ctrl+T.
	for _, kept := range []string{`==="n")`, `==="t")`} {
		if strings.Contains(script, kept) {
			t.Errorf("app.js takes a key the browser keeps (%s)", kept)
		}
	}
	// What moved into Settings and the problem strip left the sidebar.
	for _, gone := range []string{"receipts on", "+ passkey", "Search (Ctrl+F)\",onkeydown", "Make a channel to start"} {
		if strings.Contains(script, bundled(gone)) {
			t.Errorf("app.js still has %q", gone)
		}
	}
}

// shiftEnterSends is a composer's key handler in the minified app.js:
// Enter with Shift (and neither Ctrl nor Alt) sends.
var shiftEnterSends = regexp.MustCompile(`([\w$]+)\.key==="Enter"&&([\w$]+)\.shiftKey&&!([\w$]+)\.ctrlKey&&!([\w$]+)\.altKey`)

// altX is the bundled test for Alt+X: altKey, and the key "x".
var altX = regexp.MustCompile(`altKey&&[^?:;]{0,20}==="x"`)

// bundled is text as esbuild writes it in app.js: ASCII, anything else
// escaped (\xHH, \uHHHH, \u{HHHHH} for an astral character).
func bundled(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02X`, r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			fmt.Fprintf(&b, `\u{%X}`, r)
		}
	}
	return b.String()
}
