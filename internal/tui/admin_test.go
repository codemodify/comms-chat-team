package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/terminal-ui/uitest"
)

var inviteCode = regexp.MustCompile(`cct-inv-[a-z2-7]{26}`)

// adminSection opens one of Admin's pages from Settings (Ctrl+,).
func adminSection(t *testing.T, driver *uitest.Driver, section string) {
	t.Helper()
	driver.Press("ctrl+,")
	driver.Wait(shows(driver, "Settings", "Account", "Admin", "Bridges…", "Server…"))
	clickOn(t, driver, section+"…")
}

// TestAdmin: the terminal's Admin, over a real stack: an invite made (its
// code shown once), the grant asked once and kept, a bridge added over the
// fake connector, paused and removed, an agent's token with its claude
// line, a role changed, a channel deleted with its name typed back.
func TestAdmin(t *testing.T) {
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

	// Invites: one made, its code shown once, then listed.
	adminSection(t, driver, "Invites")
	driver.Wait(shows(driver, "No invites yet.", "Create invite…"))
	clickOn(t, driver, "Create invite…")
	driver.Wait(shows(driver, "Create an invite", "Good for"))
	clickLast(t, driver, "Create")
	driver.Wait(func() bool { return inviteCode.MatchString(driver.Screen()) })
	code := inviteCode.FindString(driver.Screen())
	t.Logf("the code shown:\n%s", strings.ReplaceAll(driver.Screen(), code, "<code>"))
	driver.Press("escape")
	if invites, _ := s.core.Invites(ctx, s.ana); len(invites) != 1 || invites[0].Role != chatapi.RoleMember {
		t.Fatalf("invites: %+v", invites)
	}

	// People: bob made an admin (asks the password: the grant).
	adminSection(t, driver, "People")
	driver.Wait(shows(driver, "@bob", "Manage…"))
	lines := driver.Lines()
	for y, line := range lines {
		if strings.Contains(line, "@bob") && strings.Contains(line, "Manage…") {
			x := strings.Index(line, "Manage…")
			driver.Click(len([]rune(line[:x]))+2, y)
			break
		}
	}
	driver.Wait(shows(driver, "Role", "Save role", "Set a password…", "Deactivate…"))
	clickOn(t, driver, "( ) Admin")
	driver.Wait(shows(driver, "(•) Admin"))
	clickOn(t, driver, "Save role")
	driver.Wait(shows(driver, "Confirm it's you"))
	driver.Type("correct horse")
	driver.Press("enter")
	driver.Wait(func() bool {
		people, _ := s.core.People(ctx, s.ana)
		for _, p := range people {
			if p.Handle == "bob" {
				return p.Role == chatapi.RoleAdmin
			}
		}
		return false
	})
	driver.Wait(shows(driver, "@bob · bob · Admin")) // People again, bob an admin
	driver.Press("escape")

	// Agents: a bot and its token, the claude line beside it; the grant
	// is kept: no password asked.
	adminSection(t, driver, "Agents")
	driver.Wait(shows(driver, "No agents yet.", "New agent…"))
	clickOn(t, driver, "New agent…")
	driver.Wait(shows(driver, "New agent"))
	driver.Type("helper")
	clickLast(t, driver, "Create")
	driver.Wait(shows(driver, "Token for @helper", "claude mcp add --transport http chat http://127.0.0.1:7483/mcp"))
	driver.Press("escape")

	// Bridges: one over the fake connector, to a new channel; paused;
	// removed.
	folder := t.TempDir()
	adminSection(t, driver, "Bridges")
	driver.Wait(shows(driver, "No bridges yet.", "New bridge…"))
	clickOn(t, driver, "New bridge…")
	driver.Wait(shows(driver, "New bridge: the platform", "Fake (development)"))
	clickOn(t, driver, "Next")
	driver.Wait(shows(driver, "Folder *", "Replies by default"))
	driver.Type(folder)
	clickOn(t, driver, "new channel's name")
	driver.Type("news")
	clickOn(t, driver, "Save")
	driver.Wait(func() bool { b, _ := s.core.Bridges(ctx, s.ana); return len(b) == 1 })
	driver.Wait(shows(driver, "#news ⇄ fake", "Pause"))
	clickOn(t, driver, "Pause")
	driver.Wait(func() bool {
		b, _ := s.core.Bridges(ctx, s.ana)
		return len(b) == 1 && b[0].State == chatapi.BridgePaused
	})
	driver.Wait(shows(driver, "paused", "Resume"))
	clickOn(t, driver, "Edit…")
	driver.Wait(shows(driver, "Bridge of #news", "Remove…"))
	clickOn(t, driver, "Remove…")
	driver.Wait(shows(driver, "Remove the bridge?"))
	driver.Press("enter") // Cancel is the default (R211): the bridge stays
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "Remove the bridge?") })
	if b, _ := s.core.Bridges(ctx, s.ana); len(b) != 1 {
		t.Fatalf("Enter on Remove the bridge? removed it: %d bridges", len(b))
	}
	adminSection(t, driver, "Bridges")
	driver.Wait(shows(driver, "#news ⇄ fake", "Edit…"))
	clickOn(t, driver, "Edit…")
	driver.Wait(shows(driver, "Bridge of #news", "Remove…"))
	clickOn(t, driver, "Remove…")
	driver.Wait(shows(driver, "Remove the bridge?"))
	driver.Press("tab", "enter")
	driver.Wait(func() bool { b, _ := s.core.Bridges(ctx, s.ana); return len(b) == 0 })
	driver.Wait(shows(driver, "No bridges yet.")) // the list again
	driver.Press("escape")

	// Channels: #support deleted, its name typed back (the grant still holds).
	adminSection(t, driver, "Channels")
	driver.Wait(shows(driver, "#support ·", "Delete…"))
	if strings.Contains(lineWith(driver, "#general"), "Delete…") {
		t.Fatal("#general offers Delete")
	}
	for y, line := range driver.Lines() {
		if strings.Contains(line, "#support ·") && strings.Contains(line, "Delete…") {
			x := strings.Index(line, "Delete…")
			driver.Click(len([]rune(line[:x]))+2, y)
			break
		}
	}
	driver.Wait(shows(driver, "Delete #support?", "Type its name"))
	driver.Type("support")
	driver.Press("enter")
	driver.Wait(func() bool { _, err := s.core.ChannelNamed(ctx, "support"); return err != nil })
	driver.Wait(func() bool {
		return shows(driver, "#general ·")() && !strings.Contains(driver.Screen(), "#support ·")
	}) // Channels again
	driver.Press("escape")

	// Server: the facts from the settings file.
	adminSection(t, driver, "Server")
	driver.Wait(shows(driver, "Org name", "Version: test", "Connectors: bridge-fake"))
}

// clickLast clicks the middle of the last text on the screen (a dialog's
// button, under a title that says the same).
func clickLast(t *testing.T, driver *uitest.Driver, text string) {
	t.Helper()
	lines := driver.Lines()
	for y := len(lines) - 1; y >= 0; y-- {
		if x := strings.LastIndex(lines[y], text); x >= 0 {
			driver.Click(len([]rune(lines[y][:x]))+len([]rune(text))/2, y)
			return
		}
	}
	t.Fatalf("no %q on the screen", text)
}

func lineWith(driver *uitest.Driver, text string) string {
	for _, line := range driver.Lines() {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

// TestSignInWithAnInvite: on the sign-in screen, I have an invite… makes
// the person's account and signs it in.
func TestSignInWithAnInvite(t *testing.T) {
	s := newStackWith(t, true)
	ctx := context.Background()
	created, err := s.core.CreateInvite(ctx, s.ana, chatapi.NewInvite{Role: chatapi.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	driver := uitest.NewDriver(t, uitest.Size(120, 40))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", strings.ReplaceAll(driver.Screen(), created.Code, "<code>"))
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "Sign in to comms-chat-team", "I have an invite…"))
	clickOn(t, driver, "I have an invite…")
	driver.Wait(shows(driver, "Make my account"))
	for _, typed := range []string{created.Code, "dee", "Dee", "dee's password", "dee's password"} {
		driver.Type(typed)
		driver.Press("enter")
	}
	driver.Wait(func() bool {
		state, _ := s.daemon.State(ctx)
		return state.Connection.State == clientapi.Online && state.Me.Handle == "dee"
	})
	driver.Wait(shows(driver, "Acme", "● online"))
	_ = time.Second
}

// TestAdminByKeys: Admin by the keyboard alone, as the VM's gate drives
// it: Settings (Alt+M), Tab to a page (Name…, Password…, Two-step…,
// Devices…, Do not disturb…, Sign out…, then People… Invites… Roles…
// Groups… Channels…), Enter; Enter, Enter an invite; a channel deleted from
// Channels' first row. Members see no Admin in Settings.
func TestAdminByKeys(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "archive-me"}); err != nil {
		t.Fatal(err)
	}
	driver := uitest.NewDriver(t, uitest.Size(140, 44))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", inviteCode.ReplaceAllString(driver.Screen(), "<code>"))
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "#general", "#archive-me", "● online"))
	page := func(tabs int, shown string) {
		t.Helper()
		driver.Press("ctrl+,")
		driver.Wait(shows(driver, "Settings", "Admin", "People…"))
		for i := 0; i < tabs; i++ {
			driver.Press("tab")
		}
		driver.Press("enter")
		driver.Wait(shows(driver, shown))
	}
	page(7, "Create invite…")
	driver.Press("enter")
	driver.Wait(shows(driver, "Create an invite"))
	driver.Press("enter")
	driver.Wait(func() bool { return inviteCode.MatchString(driver.Screen()) })
	driver.Press("escape")
	// Channels: Delete… on its first row (#archive-me) has the focus.
	page(10, "#archive-me ·")
	driver.Wait(shows(driver, "Delete…"))
	driver.Press("enter")
	driver.Wait(shows(driver, "Delete #archive-me?"))
	driver.Type("archive-me")
	driver.Press("enter")
	driver.Wait(shows(driver, "Confirm it's you"))
	driver.Type("correct horse")
	driver.Press("enter")
	driver.Wait(func() bool { _, err := s.core.ChannelNamed(ctx, "archive-me"); return err != nil })
}

// TestSettingsWithoutAdmin: a member's Settings has the account, and no
// Admin.
func TestSettingsWithoutAdmin(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	member := chatapi.RoleMember
	// ana a member: an owner made of bob first, so the last owner stays.
	ownerRole := chatapi.RoleOwner
	if _, err := s.core.UpdateUser(ctx, mustLocal(t, s), chatapi.UserUpdate{ID: s.bob.UserID, Role: &ownerRole}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.UpdateUser(ctx, mustLocal(t, s), chatapi.UserUpdate{ID: s.ana.UserID, Role: &member}); err != nil {
		t.Fatal(err)
	}
	driver := uitest.NewDriver(t, uitest.Size(140, 44))
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "#general", "● online"))
	driver.Wait(func() bool { return view.state.Me.Role == chatapi.RoleMember })
	driver.Press("ctrl+,")
	driver.Wait(shows(driver, "Settings", "Account", "Devices…"))
	if strings.Contains(driver.Screen(), "People…") || strings.Contains(driver.Screen(), "Bridges…") {
		t.Fatalf("a member's Settings shows Admin:\n%s", driver.Screen())
	}
}

func mustLocal(t *testing.T, s *stack) core.Actor {
	t.Helper()
	owner, err := s.core.Owner(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return owner
}
