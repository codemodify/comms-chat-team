package gui

import (
	widgets "goframework.io/desktop-ui-widgets"
	"testing"
	"time"

	ui "goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
)

// TestNewChannelInAWindow: Ctrl+N, a name typed and Return make the channel
// in a real (offscreen) window, as the keys reach it on a desktop.
func TestNewChannelInAWindow(t *testing.T) {
	s := newStack(t)
	app := ui.New(ui.Options{Headless: true, DisableLookWatch: true, AppID: "comms-chat-team-test"})
	win, err := app.NewWindow(platform.WindowOptions{Title: "t", Width: 1200, Height: 700})
	if err != nil {
		t.Fatal(err)
	}
	c, following := s.connect(t)
	g := New(c, app.Post)
	g.SetWindow(win)
	following.Set(g)
	t.Cleanup(g.Close)
	win.SetContent(g.Root())
	g.Start()
	wait := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			app.PumpOnce()
			app.DrainPosted()
			if done() {
				return
			}
		}
		t.Fatalf("waited too long for %s (title %q)", what, g.title.Text)
	}
	wait("the org", g.Ready)
	win.Inject(platform.Event{Kind: platform.EventKeyDown, Key: platform.KeyN, Rune: 'n', Mods: platform.ModCtrl})
	win.Inject(platform.Event{Kind: platform.EventKeyUp, Key: platform.KeyN, Rune: 'n', Mods: platform.ModCtrl})
	app.DrainPosted()
	frame := func() { app.PumpOnce(); app.DrainPosted(); win.WritePNG(t.TempDir() + "/frame.png") }
	frame()
	win.Inject(platform.Event{Kind: platform.EventText, Text: "design"})
	frame()
	if tf, ok := win.Focus().(*widgets.TextField); !ok || tf.AccessibleName() != "Channel name" || tf.Text != "design" {
		t.Fatalf("the keyboard is not in the name field holding the name: %T", win.Focus())
	}
	win.Inject(platform.Event{Kind: platform.EventKeyDown, Key: platform.KeyReturn})
	win.Inject(platform.Event{Kind: platform.EventKeyUp, Key: platform.KeyReturn})
	frame()
	wait("#design made and open", func() bool { return g.title.Text == "# design" })
}
