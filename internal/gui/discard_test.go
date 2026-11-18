package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
)

// TestEscapeTwiceDiscards (the owner, 2026-11-18: Discard moved from Alt+X
// to Escape twice): a message the server refused (over core.MaxText) says
// so with Retry and Discard; with nothing to step back from, the first
// Escape only says "Press Escape again to discard" and keeps it; another
// key takes that back; a second Escape straight after discards it. Alt+X
// discards nothing any more.
func TestEscapeTwiceDiscards(t *testing.T) {
	s := newStack(t)
	w := open(t, s)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" && w.shows("Morning all")() })
	ctx := context.Background()
	refused := strings.Repeat("x", core.MaxText+1)
	if _, err := s.daemon.Send(ctx, clientapi.Outgoing{ChannelID: s.general.ID, Text: refused}); err != nil {
		t.Fatal(err)
	}
	w.waitFor("Not sent", w.noted("Not sent: "))
	outboxLeft := func() int {
		state, _ := s.daemon.State(ctx)
		return len(state.Outbox)
	}
	w.session.Focus(w.gui.composer)
	w.session.Type("a draft")

	w.shortcut("alt+x")
	time.Sleep(300 * time.Millisecond) // a Discard would have reached the daemon
	w.session.Run()
	if outboxLeft() != 1 || w.noted("Press Escape again")() {
		t.Fatal("Alt+X still discards, or says so")
	}

	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	w.waitFor("the hint", w.noted("Not sent: "))
	if !w.noted("Press Escape again to discard")() || outboxLeft() != 1 || w.gui.composer.Text != "a draft" {
		t.Fatalf("the first Escape: hint %v, outbox %d, draft %q", w.noted("Press Escape again to discard")(), outboxLeft(), w.gui.composer.Text)
	}
	w.shot("escape-once.png")
	w.key(widget.KeyEvent{Key: platform.KeyLeft})
	if w.noted("Press Escape again to discard")() {
		t.Fatal("another key left the hint")
	}
	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	if !w.noted("Press Escape again to discard")() || outboxLeft() != 1 {
		t.Fatal("after another key, Escape discarded at once")
	}
	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	w.waitFor("discarded", func() bool { return !w.noted("Not sent: ")() && outboxLeft() == 0 })
	if w.gui.composer.Text != "a draft" {
		t.Fatalf("the draft: %q", w.gui.composer.Text)
	}

	// With nothing refused Escape is as it was: nothing happens.
	if w.gui.handleKey(widget.KeyEvent{Key: platform.KeyEscape}) {
		t.Fatal("Escape took with nothing to step back from and nothing refused")
	}
}
