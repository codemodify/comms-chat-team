package clientapi

import (
	"context"
	"sync/atomic"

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

// Following follows the updates on a UI's connection, for the UI set on
// it once there is one: what comes before is in the state it reads first.
// Give its Parts, Reload and Connected to the connection.
type Following struct{ ui atomic.Pointer[UI] }

// Set gives the updates to ui from now on.
func (thisRef *Following) Set(ui UI) { thisRef.ui.Store(&ui) }

func (thisRef *Following) current() UI {
	if ui := thisRef.ui.Load(); ui != nil {
		return *ui
	}
	return nil
}

// Parts take the updates (client.Options' parts).
func (thisRef *Following) Parts() []protocol.Part {
	return Taking(func(ctx context.Context, update Update) {
		if ui := thisRef.current(); ui != nil {
			ui.Take(ctx, update)
		}
	})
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
