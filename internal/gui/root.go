package gui

import (
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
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
	thisRef.gui.keyPressed(e)
	return thisRef.gui.accelerator(e)
}

func (thisRef *root) KeyPress(e widget.KeyEvent) bool {
	thisRef.gui.keyPressed(e)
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

// handleKey is the window's keys past the shortcuts: Escape steps back;
// with nothing to step back from, Escape twice discards the messages the
// server refused (escapeDiscard).
func (thisRef *GUI) handleKey(e widget.KeyEvent) bool {
	if e.Key == platform.KeyEscape && e.Mods == 0 && !thisRef.signingIn {
		if thisRef.back() {
			thisRef.disarmDiscard()
			return true
		}
		return thisRef.escapeDiscard()
	}
	return false
}

// discardWindow is how long the first Escape waits for the second.
const discardWindow = 3 * time.Second

// escapeDiscard is Escape with nothing to step back from (the owner,
// 2026-11-18: Discard moved from Alt+X to Escape twice): while the channel
// open has messages the server refused, the first Escape only says "Press
// Escape again to discard" on them; a second Escape within discardWindow,
// with no other key between and in the same channel, discards them.
// Nothing refused: Escape goes on as before.
func (thisRef *GUI) escapeDiscard() bool {
	if !thisRef.refusedHere() {
		thisRef.disarmDiscard()
		return false
	}
	if thisRef.discardArmed && thisRef.discardChannel == thisRef.channel {
		thisRef.disarmDiscard()
		thisRef.outbox(false)
		return true
	}
	thisRef.discardArmed, thisRef.discardChannel = true, thisRef.channel
	thisRef.discardTurn++
	turn := thisRef.discardTurn
	go func() {
		sleep(thisRef.ctx, discardWindow)
		thisRef.post(func() {
			if thisRef.discardTurn == turn {
				thisRef.disarmDiscard()
			}
		})
	}()
	thisRef.draw()
	return true
}

// disarmDiscard takes back a first Escape: the hint goes.
func (thisRef *GUI) disarmDiscard() {
	if thisRef.discardArmed {
		thisRef.discardArmed = false
		thisRef.discardTurn++
		thisRef.draw()
	}
}

// keyPressed sees every key the window's widgets give: any but Escape
// (and a modifier alone) takes back a first Escape.
func (thisRef *GUI) keyPressed(e widget.KeyEvent) {
	if thisRef.discardArmed && e.Key != platform.KeyEscape && e.Key != platform.KeyAlt && (e.Key != platform.KeyUnknown || e.Rune != 0) {
		thisRef.disarmDiscard()
	}
}

// refusedHere reports whether the channel open has messages the server
// refused (what Discard drops).
func (thisRef *GUI) refusedHere() bool {
	for _, item := range thisRef.state.Outbox {
		if item.State == clientapi.Failed && item.Message.ChannelID == thisRef.channel {
			return true
		}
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
