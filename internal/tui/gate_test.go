package tui

import (
	"testing"

	ui "goframework.io/terminal-ui"
	"goframework.io/terminal-ui/uitest"
)

// The pre-try gate's TUI faults (the owner, 2026-11-15): Ctrl+K, the key
// hints' "^K Switch", opens the switcher from the composer, which has the
// focus by default; at 80 to 100 columns the conversation has most of the
// width.
func TestSwitchFromTheComposerAndThePanes(t *testing.T) {
	s := newStack(t)
	driver := uitest.NewDriver(t, uitest.Size(100, 30))
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "#general", "hello from bob"))

	center := ui.NodeOf(view.pane).Bounds().Width
	if center < 100/2 {
		t.Errorf("at 100 columns the conversation has %d", center)
	}
	driver.Resize(80, 30)
	driver.Settle()
	if center := ui.NodeOf(view.pane).Bounds().Width; center < 80/2 {
		t.Errorf("at 80 columns the conversation has %d", center)
	}
	driver.Resize(200, 30)
	driver.Settle()
	if side, topics := ui.NodeOf(view.sidebar).Bounds().Width, ui.NodeOf(view.topicList).Bounds().Width; side != 28 || topics != 30 {
		t.Errorf("at 200 columns the side panes are %d and %d, want their old 28 and 30", side, topics)
	}
	for _, c := range []struct{ width, side, topics int }{{80, 16, 14}, {100, 20, 16}, {120, 24, 20}, {140, 28, 23}, {200, 28, 30}} {
		if side, topics := sidePanes(c.width); side != c.side || topics != c.topics {
			t.Errorf("sidePanes(%d) = %d, %d; want %d, %d", c.width, side, topics, c.side, c.topics)
		}
	}

	// the composer has the focus, with text in it: Ctrl+K switches, and
	// leaves the text
	driver.Type("draft")
	driver.Press("ctrl+k")
	driver.Wait(shows(driver, "Switch to"))
	driver.Press("escape")
	driver.Wait(func() bool { return view.composer.Text() == "draft" })
}
