package gui

import (
	"testing"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// TestConfirmsDefaultToCancel (R211, the owner 2026-11-20): a question
// before something is lost or can't be taken back opens with Cancel the
// default, drawn so and with the focus, the action beside it plain; Return
// there answers no. A message's Delete for everyone (the popover every
// confirm of the GUI is) and Sign this device out (a dialog).
func TestConfirmsDefaultToCancel(t *testing.T) {
	s := newStack(t)
	w := open(t, s)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	w.typeAndSend("a message to keep")
	w.waitFor("the message", w.shows("a message to keep"))
	id := w.messageID("a message to keep")

	focusedButton := func(what string) *widgets.Button {
		t.Helper()
		var b *widgets.Button
		w.waitFor(what+", the focus on a button", func() bool {
			b, _ = w.session.Host.Focus().(*widgets.Button)
			return b != nil
		})
		return b
	}
	buttonIn := func(root widget.Component, text string) *widgets.Button {
		var found *widgets.Button
		widget.Walk(root, func(c widget.Component) {
			if b, ok := c.(*widgets.Button); ok && b.Text == text {
				found = b
			}
		})
		return found
	}

	// opened after the pointer, as the gate's press opens it: the ring
	// shows (R346; uitest's host draws a focused button's ring whatever
	// the last input was, so the gate's picture is the real check)
	w.session.MousePress(paint2d.Pt(600, 650), platform.ButtonLeft)
	w.session.MouseRelease(paint2d.Pt(600, 650))
	w.gui.confirmDelete(id, paint2d.XYWH(400, 300, 20, 20))
	w.waitFor("the question", func() bool { return w.session.Host.Popup() != nil })
	cancel := focusedButton("Delete for everyone?")
	if cancel.Text != "Cancel" || !cancel.Default() {
		t.Fatalf("the focus on %q (default %v), not Cancel the default", cancel.Text, cancel.Default())
	}
	if w.session.Layout(); cancel.State()&style.StateFocused == 0 {
		t.Fatalf("Cancel draws no focus ring (R346): %v", cancel.State())
	}
	if do := buttonIn(w.gui.pop.Popover, "Delete"); do == nil || do.Default() || !do.Primary {
		t.Fatalf("Delete missing, the default, or without its accent (the owner, 2026-11-20): %v", do)
	}
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the question gone", func() bool { return w.session.Host.Popup() == nil })
	w.typeAndSend("a message after")
	w.waitFor("the next message", w.shows("a message after"))
	if !w.shows("a message to keep")() {
		t.Fatal("Return on the question deleted the message")
	}

	w.gui.confirmSignOut()
	cancel = focusedButton("Sign this device out?")
	if cancel.Text != "Cancel" || !cancel.Default() {
		t.Fatalf("the focus on %q (default %v), not Cancel the default", cancel.Text, cancel.Default())
	}
	if w.session.Layout(); cancel.State()&style.StateFocused == 0 {
		t.Fatalf("Sign out's Cancel draws no focus ring (R346): %v", cancel.State())
	}
	var card widget.Component = cancel
	for card.Parent() != nil {
		card = card.Parent()
	}
	if out := buttonIn(card, "Sign out"); out == nil || out.Default() || !out.Primary {
		t.Fatalf("Sign out missing or the default: %v", out)
	}
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the dialog gone", func() bool { return cancel.Parent() == nil || w.session.Host.Focus() != widget.Component(cancel) })
	if w.gui.signingIn {
		t.Fatal("Return signed the device out")
	}
}

// TestAdminSignOutAsksFirst (the owner, 2026-11-20): an admin's Sign out
// of someone's device asks first, beside the button, on Cancel; Return
// there signs nothing out.
func TestAdminSignOutAsksFirst(t *testing.T) {
	s := newStack(t)
	w := open(t, s)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	people, err := w.gui.client.People(w.gui.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range people {
		if p.Handle == "bob" {
			w.gui.personDrawer(p)
		}
	}
	var out *widgets.Button
	w.waitFor("bob's phone listed", func() bool {
		widget.Walk(w.session.Host.Overlay(), func(c widget.Component) {
			if b, ok := c.(*widgets.Button); ok && b.Text == "Sign out" {
				out = b
			}
		})
		return out != nil
	})
	out.OnClick()
	w.waitFor("the question", func() bool { return w.session.Host.Popup() != nil })
	cancel, _ := w.session.Host.Focus().(*widgets.Button)
	if cancel == nil || cancel.Text != "Cancel" || !cancel.Default() {
		t.Fatalf("the focus on %v, not Cancel the default", w.session.Host.Focus())
	}
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the question gone", func() bool { return w.session.Host.Popup() == nil })
	devices, err := w.gui.client.UserDevices(w.gui.ctx, s.bob.UserID)
	if err != nil || len(devices) != 1 {
		t.Fatalf("bob's devices after Return: %v, %v", devices, err)
	}
}
