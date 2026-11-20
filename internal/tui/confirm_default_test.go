package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/clientapi"
	"goframework.io/terminal-ui/uitest"
)

// TestConfirmsDefaultToCancel (R211, the owner 2026-11-20): a question
// before something is lost or taken away opens on Cancel, so an Enter
// there does nothing (Delete for everyone and Approve ask the same way,
// in TestTUI); Tab, Enter does it. An import's
// question loses nothing: its action stays the default.
func TestConfirmsDefaultToCancel(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	driver := uitest.NewDriver(t, uitest.Size(120, 30))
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
	driver.Wait(shows(driver, "Acme", "#general", "● online"))
	gone := func(text string) func() bool {
		return func() bool { return !strings.Contains(driver.Screen(), text) }
	}

	ran := 0
	view.confirmAction("Leave #support?", "You can join again (Ctrl+J).", "Leave", func() { ran++ })
	driver.Wait(shows(driver, "Leave #support?"))
	driver.Press("enter")
	driver.Wait(gone("Leave #support?"))
	if ran != 0 {
		t.Fatal("Enter on Leave #support? left")
	}
	view.confirmAction("Leave #support?", "You can join again (Ctrl+J).", "Leave", func() { ran++ })
	driver.Wait(shows(driver, "Leave #support?"))
	driver.Press("tab", "enter")
	driver.Wait(gone("Leave #support?"))
	if ran != 1 {
		t.Fatalf("Tab, Enter ran it %d times", ran)
	}

	view.proceed("Import acme.zip?", "Running it again imports nothing twice.", "Import", func() { ran++ })
	driver.Wait(shows(driver, "Import acme.zip?"))
	driver.Press("enter")
	driver.Wait(gone("Import acme.zip?"))
	if ran != 2 {
		t.Fatal("Enter on an import's question did not import")
	}

	// an admin's Sign out of someone's device asks first (the owner,
	// 2026-11-20): Enter there signs nothing out
	adminSection(t, driver, "People")
	driver.Wait(shows(driver, "@bob", "Manage…"))
	for y, line := range driver.Lines() {
		if strings.Contains(line, "@bob") && strings.Contains(line, "Manage…") {
			driver.Click(len([]rune(line[:strings.Index(line, "Manage…")]))+2, y)
			break
		}
	}
	driver.Wait(shows(driver, "phone · signed in", "Sign out"))
	clickOn(t, driver, "Sign out")
	driver.Wait(shows(driver, "Sign phone out?", "It needs to sign in again."))
	driver.Press("enter")
	driver.Wait(gone("Sign phone out?"))
	if devices, err := s.core.UserDevices(ctx, s.ana, s.bob.UserID); err != nil || len(devices) != 1 {
		t.Fatalf("Enter on Sign phone out? signed it out: %v %v", devices, err)
	}

	view.confirmSignOut()
	driver.Wait(shows(driver, "Sign this device out?"))
	driver.Press("enter")
	driver.Wait(gone("Sign this device out?"))
	if state, err := s.daemon.State(ctx); err != nil || state.Connection.State == clientapi.SignedOut {
		t.Fatalf("Enter on Sign out signed out: %v %v", state.Connection.State, err)
	}
}
