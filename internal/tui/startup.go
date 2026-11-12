package tui

import (
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// Host is the screen's root: the startup screen while the client daemon is
// reached or started (goframework's app-plugin/client/ensure, R115), why
// it could not be, with Retry, then the view. The screen is up from the
// start, so a failure is said on it, never only on standard error.
type Host struct {
	root    *ui.Flex
	current ui.Widget
}

// NewHost is a host showing status.
func NewHost(status string) *Host {
	host := &Host{root: ui.Column()}
	host.Starting(status)
	return host
}

// Root is the widget the app runs.
func (thisRef *Host) Root() ui.Widget { return thisRef.root }

// show puts w in place of what was shown, filling the screen.
func (thisRef *Host) show(w ui.Widget) {
	if thisRef.current != nil {
		thisRef.root.Remove(thisRef.current)
	}
	if sized, ok := w.(interface{ SetHeight(ui.Dimension) }); ok {
		sized.SetHeight(ui.Fill(1))
	}
	thisRef.current = w
	thisRef.root.Add(w)
}

// Starting shows status: the daemon being reached or started.
func (thisRef *Host) Starting(status string) {
	message := widgets.NewLabel(status)
	message.SetWrap(true)
	screen := ui.Column(widgets.NewLabel("comms-chat-team"), message)
	screen.SetGap(1)
	thisRef.show(screen)
}

// Failed shows why the daemon could not be reached or started, what to do
// by hand, and Retry (focused), when retry is given.
func (thisRef *Host) Failed(reason string, retry func()) {
	message := widgets.NewLabel(reason)
	message.SetWrap(true)
	help := widgets.NewLabel("comms-chat-teamd runs the client side: it is started next to this program or from PATH, or as your user service. To set it up by hand: comms-chat-teamd setup --server <address> --handle <you>, then comms-chat-teamd serve. Ctrl+C quits.")
	help.SetWrap(true)
	screen := ui.Column(widgets.NewLabel("comms-chat-team cannot reach its client daemon"), message, help)
	screen.SetGap(1)
	thisRef.show(screen)
	if retry != nil {
		button := widgets.NewButton("Retry", retry)
		screen.Add(button)
		button.Focus()
	}
}

// Show shows the view.
func (thisRef *Host) Show(view ui.Widget) { thisRef.show(view) }
