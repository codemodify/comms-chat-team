package gui

import (
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// popover is content anchored to a control: desktop-ui-widgets' Popover
// (goframework R270; non-modal, Escape or a press outside takes it down,
// the keyboard back where it was).
type popover struct{ *widgets.Popover }

// showPopover shows content under (or over) anchor, a rectangle in window
// coordinates, with the keyboard on focus (nil: the content's first
// control). It returns the popover, to close it.
func (thisRef *GUI) showPopover(anchor paint2d.Rect, content, focus widget.Component) *popover {
	widget.DismissPopup(thisRef.root)
	p := &popover{widgets.NewPopover(content)}
	p.InitialFocus = focus // the keyboard there as it opens, its ring shown (R350)
	if !p.ShowAt(thisRef.root, anchor) {
		return p
	}
	thisRef.pop = p
	return p
}

// anchorOf is c's rectangle in window coordinates, for a popover.
func anchorOf(c widget.Component) paint2d.Rect {
	o := widget.DeviceOrigin(c)
	b := c.LocalBounds()
	return paint2d.XYWH(o.X, o.Y, b.Dx(), b.Dy())
}

func (thisRef *popover) close() {
	if thisRef.IsOpen() {
		thisRef.Close()
	}
}
