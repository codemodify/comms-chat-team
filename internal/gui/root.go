package gui

import (
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// root holds the window's content: it paints the look's background under
// it, and holds the window's keys. With no menu bar (the owner,
// 2026-11-15) the shortcuts are this component's: the window offers it
// every key nobody took (HandleAcceleratorKey), and the composers offer
// theirs first, so they work wherever the keyboard is. Escape steps back:
// a popover, the details panel, search results or Browse, a topic.
type root struct {
	widget.Base
	gui *GUI
}

func newRoot(g *GUI, child widget.Component) *root {
	r := &root{gui: g}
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

func (thisRef *root) HandleAcceleratorKey(e widget.KeyEvent) bool {
	return thisRef.gui.accelerator(e)
}

func (thisRef *root) KeyPress(e widget.KeyEvent) bool {
	return thisRef.gui.handleKey(e)
}

// accelerator runs the window's shortcuts: those the menus had (design.md
// section 3, every one kept), and Ctrl+, (Settings), Ctrl+I (the details
// panel), Ctrl+Shift+J (Browse channels).
func (thisRef *GUI) accelerator(e widget.KeyEvent) bool {
	if thisRef.signingIn {
		return false
	}
	switch {
	case e.Matches("ctrl+k"):
		thisRef.switcher()
	case e.Matches("ctrl+f"):
		thisRef.focusSearch()
	case e.Matches("ctrl+o"):
		thisRef.newDirect()
	case e.Matches("ctrl+n"):
		thisRef.newChannel(thisRef.groupOfCurrent())
	case e.Matches("ctrl+shift+j"):
		thisRef.openExplore()
	case e.Matches("ctrl+j"):
		thisRef.join()
	case e.Matches("ctrl+t"):
		thisRef.newTopicDialog()
	case e.Matches("ctrl+r"):
		thisRef.act("reply")
	case e.Matches("ctrl+shift+y"):
		thisRef.act("thumbsup")
	case e.Matches("ctrl+shift+r"):
		thisRef.act("react")
	case e.Matches("ctrl+shift+e"):
		thisRef.act("edit")
	case e.Matches("ctrl+shift+d"):
		thisRef.act("delete")
	case e.Matches("ctrl+shift+a"):
		thisRef.act("approve")
	case e.Matches("ctrl+shift+s"):
		thisRef.act("save")
	case e.Matches("ctrl+p"):
		thisRef.togglePublic()
	case e.Matches("ctrl+u"):
		thisRef.attachFile()
	case e.Matches("ctrl+,"):
		thisRef.openSettings("")
	case e.Matches("ctrl+i"):
		thisRef.togglePanel(panelAbout)
	case e.Matches("alt+r"):
		thisRef.outbox(true)
	case e.Matches("alt+x"):
		thisRef.outbox(false)
	case e.Matches("alt+up"):
		thisRef.step(-1, false)
	case e.Matches("alt+down"):
		thisRef.step(1, false)
	case e.Matches("alt+a"):
		thisRef.step(1, true)
	default:
		return false
	}
	return true
}

// handleKey is the window's keys past the shortcuts: Escape steps back.
func (thisRef *GUI) handleKey(e widget.KeyEvent) bool {
	if e.Key == platform.KeyEscape && e.Mods == 0 && !thisRef.signingIn {
		return thisRef.back()
	}
	return false
}

// groupOfCurrent is the group of the channel open, for Ctrl+N.
func (thisRef *GUI) groupOfCurrent() string {
	if c := thisRef.current(); c != nil && !c.Direct {
		return c.GroupID
	}
	return ""
}
