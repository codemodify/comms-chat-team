package tui

import (
	"strings"
	"testing"

	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui/uitest"
)

// The screen before the view: a step, then a failure with its reason and
// Retry, focused, which Enter presses; then the view in its place
// (goframework R114).
func TestHost(t *testing.T) {
	driver := uitest.NewDriver(t, uitest.Size(100, 20))
	host := NewHost("Connecting to comms-chat-teamd…")
	driver.Start(host.Root())
	driver.Wait(shows(driver, "comms-chat-team", "Connecting to comms-chat-teamd…"))

	retried := 0
	driver.App.Do(func() {
		host.Failed("comms-chat-teamd not found next to this program or on PATH", func() { retried++ })
	})
	driver.Wait(shows(driver, "cannot reach its client daemon", "not found next to this program or on PATH", "Retry"))
	driver.Press("enter")
	driver.Wait(func() bool { return retried == 1 })

	driver.App.Do(func() { host.Show(widgets.NewLabel("the view")) })
	driver.Wait(shows(driver, "the view"))
	if screen := driver.Screen(); strings.Contains(screen, "Retry") {
		t.Fatalf("the failure stays:\n%s", screen)
	}
}
