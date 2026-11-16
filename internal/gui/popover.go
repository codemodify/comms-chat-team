package gui

import (
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// popover is content anchored to a control, on the window's popup layer:
// non-modal, taken down by Escape, a click outside or what it does, the
// keyboard handed back to where it was. The window's app-side stand-in for
// goframework's popover (app-requests: the comms-chat-team redesign's F3);
// built on widget.ShowPopup and PlacePopupForAnchor, as desktop-ui-widgets'
// own drop-downs are.
type popover struct {
	widget.Base
	content widget.Component
	back    widget.Component
	onClose func()
	closed  bool
}

// showPopover shows content under (or over) anchor, a rectangle in window
// coordinates, with the keyboard on focus (nil leaves it where it is). It
// returns the popover, to close it.
func (thisRef *GUI) showPopover(anchor paint2d.Rect, content, focus widget.Component) *popover {
	widget.DismissPopup(thisRef.root)
	p := &popover{content: content, back: thisRef.focused()}
	p.Init(p)
	p.Add(content)
	widget.PlacePopupForAnchor(thisRef.root, p, anchor, 0, 4)
	if !widget.ShowPopup(thisRef.root, p) {
		return p
	}
	thisRef.pop = p
	if focus != nil {
		thisRef.focus(focus)
	}
	return p
}

// anchorOf is c's rectangle in window coordinates, for a popover.
func anchorOf(c widget.Component) paint2d.Rect {
	o := widget.DeviceOrigin(c)
	b := c.LocalBounds()
	return paint2d.XYWH(o.X, o.Y, b.Dx(), b.Dy())
}

// close takes the popover down, once.
func (thisRef *popover) close() {
	if thisRef.closed {
		return
	}
	widget.DismissPopup(thisRef)
	thisRef.Dismissed()
}

func (thisRef *popover) pad() float32 { return dip(thisRef, 10) }

func (thisRef *popover) Measure(c layout.Constraints) paint2d.Point {
	pad := thisRef.pad()
	size := thisRef.content.Measure(c.Inset(pad*2, pad*2))
	return c.Constrain(paint2d.Pt(size.X+pad*2, size.Y+pad*2))
}

func (thisRef *popover) Arrange(r paint2d.Rect) {
	thisRef.SetBounds(r)
	pad := thisRef.pad()
	thisRef.content.Arrange(paint2d.XYWH(pad, pad, r.Dx()-pad*2, r.Dy()-pad*2))
}

func (thisRef *popover) Paint(ctx *paint2d.Context) {
	drawCard(ctx, thisRef.Look(), thisRef.LocalBounds())
}

func (thisRef *popover) KeyPress(e widget.KeyEvent) bool {
	if e.Key == platform.KeyEscape {
		thisRef.close()
		return true
	}
	return false
}

// Dismissed hands the keyboard back and tells the owner, once.
func (thisRef *popover) Dismissed() {
	if thisRef.closed {
		return
	}
	thisRef.closed = true
	if thisRef.onClose != nil {
		thisRef.onClose()
	}
	if thisRef.back != nil {
		widget.RestoreFocus(thisRef, thisRef.back, true)
	}
}
