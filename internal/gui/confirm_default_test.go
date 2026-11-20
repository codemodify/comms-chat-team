package gui

import (
	"testing"

	widgets "goframework.io/desktop-ui-widgets"
	paint2d "goframework.io/graphics-paint2d"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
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

	w.gui.confirmDelete(id, paint2d.XYWH(400, 300, 20, 20))
	w.waitFor("the question", func() bool { return w.session.Host.Popup() != nil })
	cancel := focusedButton("Delete for everyone?")
	if cancel.Text != "Cancel" || !cancel.Default() {
		t.Fatalf("the focus on %q (default %v), not Cancel the default", cancel.Text, cancel.Default())
	}
	if do := buttonIn(w.gui.pop.Popover, "Delete"); do == nil || do.Default() {
		t.Fatalf("Delete missing or the default: %v", do)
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
	var card widget.Component = cancel
	for card.Parent() != nil {
		card = card.Parent()
	}
	if out := buttonIn(card, "Sign out"); out == nil || out.Default() {
		t.Fatalf("Sign out missing or the default: %v", out)
	}
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the dialog gone", func() bool { return cancel.Parent() == nil || w.session.Host.Focus() != widget.Component(cancel) })
	if w.gui.signingIn {
		t.Fatal("Return signed the device out")
	}
}
