package gui

import (
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
)

// Startup is the window's content before the org shows: the client daemon
// being reached or started (goframework's app-plugin/client/ensure, R114),
// or why it could not be, with Retry. The window is up from the start, so
// a failure is said in it, never only on standard error.
func Startup(status string) widget.Component {
	title := widgets.NewLabel("comms-chat-team")
	title.Bold = true
	message := widgets.NewLabel(status)
	message.Wrap = true
	return widgets.NewColumn(title, message).WithGap(10).WithPadding(24, 24, 24, 24)
}

// StartupFailed is Startup saying why the client daemon could not be
// reached or started (the sentence ensure or the connection gave), with
// Retry, and what to do by hand.
func StartupFailed(reason string, retry func()) widget.Component {
	title := widgets.NewLabel("comms-chat-team cannot reach its client daemon")
	title.Bold = true
	message := widgets.NewLabel(reason)
	message.Wrap = true
	help := widgets.NewLabel("comms-chat-teamd runs the client side: it is started next to this program or from PATH, or as your user service. To set it up by hand: comms-chat-teamd setup --server <address> --handle <you>, then comms-chat-teamd serve.")
	help.Wrap = true
	column := widgets.NewColumn(title, message, help).WithGap(10).WithPadding(24, 24, 24, 24)
	if retry != nil {
		column.Add(widgets.NewButton("Retry", retry))
	}
	return column
}
