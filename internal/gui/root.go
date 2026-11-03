package gui

import (
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// root holds the window's content: it paints the look's background under
// it, and takes the keys that must work wherever the focus is (a list or
// the composer would otherwise keep them): Alt+Up, Alt+Down and Alt+A
// through the channels, Escape back from a topic or a thread.
type root struct {
	widget.Base
	onKey func(widget.KeyEvent) bool
}

func newRoot(child widget.Component, onKey func(widget.KeyEvent) bool) *root {
	r := &root{onKey: onKey}
	r.Init(r)
	r.Add(child)
	return r
}

func (thisRef *root) Measure(c layout.Constraints) paint2d.Point {
	return thisRef.Children()[0].Measure(c)
}

func (thisRef *root) Arrange(r paint2d.Rect) {
	thisRef.SetBounds(r)
	thisRef.Children()[0].Arrange(paint2d.XYWH(0, 0, r.Dx(), r.Dy()))
}

func (thisRef *root) Paint(ctx *paint2d.Context) {
	ctx.DrawRect(thisRef.LocalBounds(), paint2d.Fill(thisRef.Look().Palette().Background))
}

func (thisRef *root) KeyPress(e widget.KeyEvent) bool {
	return thisRef.onKey != nil && thisRef.onKey(e)
}

// handleKey is the window's own keys.
func (thisRef *GUI) handleKey(e widget.KeyEvent) bool {
	if e.Mods.Alt() {
		switch {
		case e.Key == platform.KeyUp:
			thisRef.step(-1, false)
			return true
		case e.Key == platform.KeyDown:
			thisRef.step(1, false)
			return true
		case e.Rune == 'a':
			thisRef.step(1, true)
			return true
		}
	}
	if e.Key == platform.KeyUp && e.Mods == 0 && thisRef.composer.Focused() && thisRef.composer.Text == "" {
		return thisRef.editLast()
	}
	if e.Key == platform.KeyEscape && !thisRef.whole() {
		thisRef.openTopic("")
		return true
	}
	return false
}
