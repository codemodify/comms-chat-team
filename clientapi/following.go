package clientapi

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/codemodify/comms-chat-team/chatapi"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/protocol"
)

// UI is what a UI's connection to the client daemon gives the updates to.
type UI interface {
	// Take is told each update, in order.
	Take(ctx context.Context, update Update)
	// Refresh is told the state was read again (the UI was away longer
	// than the updates are kept, or connects for the first time): read it.
	Refresh()
	// Lost is told the connection to the daemon ended; it is made again.
	Lost()
}

// LiveUI is a UI that shows who is there and who is typing: Following
// gives it the daemon's states (chatapi.PresenceStateName,
// TypingStateName), the newest at once when it is set, then each change.
// They are called on the connection's goroutine.
type LiveUI interface {
	Presence(list []chatapi.Presence)
	Typing(list []chatapi.Typing)
}

// Following follows the updates on a UI's connection, for the UI set on
// it once there is one: what comes before is in the state it reads first.
// Give its Parts, Reload and Connected to the connection.
type Following struct {
	ui atomic.Pointer[UI]

	lock     sync.Mutex
	presence []chatapi.Presence
	typing   []chatapi.Typing
}

// Set gives the updates to ui from now on, and when it is a LiveUI, the
// presence and the typing had so far.
func (thisRef *Following) Set(ui UI) {
	thisRef.ui.Store(&ui)
	if live, ok := ui.(LiveUI); ok {
		thisRef.lock.Lock()
		presence, typing := thisRef.presence, thisRef.typing
		thisRef.lock.Unlock()
		live.Presence(presence)
		live.Typing(typing)
	}
}

func (thisRef *Following) current() UI {
	if ui := thisRef.ui.Load(); ui != nil {
		return *ui
	}
	return nil
}

func (thisRef *Following) live() LiveUI {
	live, _ := thisRef.current().(LiveUI)
	return live
}

// Parts take the updates and the states (client.Options' parts).
func (thisRef *Following) Parts() []protocol.Part {
	return append(Taking(func(ctx context.Context, update Update) {
		if ui := thisRef.current(); ui != nil {
			ui.Take(ctx, update)
		}
	}), client.OnState(chatapi.PresenceStateName, func(_ context.Context, list []chatapi.Presence) {
		thisRef.lock.Lock()
		thisRef.presence = list
		thisRef.lock.Unlock()
		if live := thisRef.live(); live != nil {
			live.Presence(list)
		}
	}), client.OnState(TypingStateName, func(_ context.Context, list []chatapi.Typing) {
		thisRef.lock.Lock()
		thisRef.typing = list
		thisRef.lock.Unlock()
		if live := thisRef.live(); live != nil {
			live.Typing(list)
		}
	}))
}

// Reload is client.Options' Reload: the state's place, the UI told to read
// it.
func (thisRef *Following) Reload(ctx context.Context, connection *client.Connection) (protocol.Cursor, error) {
	state, err := NewClient(connection).State(ctx)
	if err != nil {
		return protocol.Cursor{}, err
	}
	if ui := thisRef.current(); ui != nil {
		ui.Refresh()
	}
	return Cursor(state), nil
}

// Connected is client.Options' Connected: the UI is told when the
// connection ends.
func (thisRef *Following) Connected(ctx context.Context, _ *client.Connection) {
	<-ctx.Done()
	if ui := thisRef.current(); ui != nil {
		ui.Lost()
	}
}
