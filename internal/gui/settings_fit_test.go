package gui

import (
	"testing"

	widgets "goframework.io/desktop-ui-widgets"
	paint2d "goframework.io/graphics-paint2d"
	"goframework.io/desktop-ui/widget"
)

// TestSettingsFitsTheWindow (R253): Settings opens without its dialog
// having to scroll, at the GUI's first size and in the 1198x664 the desk
// VM's window settles to (a 520-pixel body did not fit there: the
// dialog's scroll view hid the foot of the page, the themes' last rows).
func TestSettingsFitsTheWindow(t *testing.T) {
	s := newStack(t)
	w := open(t, s)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	for _, size := range []paint2d.Rect{paint2d.XYWH(0, 0, 1200, 700), paint2d.XYWH(0, 0, 1198, 664)} {
		w.session.Relayout(size)
		w.gui.openSettings("appearance")
		w.session.Layout()
		var scroll *widgets.ScrollView
		widget.Walk(w.session.Host.Overlay(), func(c widget.Component) {
			if p, ok := c.(*widgets.Panel); ok && p.Title == "Settings" && scroll == nil {
				scroll = widgets.DialogScroll(p)
			}
		})
		if scroll == nil {
			t.Fatalf("%v: no Settings dialog", size)
		}
		if off := scroll.MaxOffset(); off > 0 {
			t.Errorf("%v: Settings' dialog scrolls %v pixels: its foot is hidden", size, off)
		}
		w.gui.settingsOpen = false
		w.gui.close()
	}
}
