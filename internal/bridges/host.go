// Package bridges runs the server's bridges: for each bridge account, a
// session of its connector (a goframework.io plugin) that reads what
// happens on the platform into the org (core.ApplyInbound) and sends what
// the org publishes (core's outbound queue). Everything durable is the
// core's: a connector crashing, or the server restarting, loses nothing.
package bridges

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/app-spec/protocol"
	"goframework.io/resilience"
	"goframework.io/trycatch"
)

// Opener opens a session of a connector for an account.
type Opener interface {
	Open(ctx context.Context, connector string, params bridgeapi.Open) (bridgeapi.Account, func(), error)
}

// Catalog lists the connectors found and tells each one's form: what an
// admin picks among from a client (a client never names a program).
type Catalog interface {
	Names() []string
	Form(ctx context.Context, connector string) (bridgeapi.Form, error)
}

// PluginOpener opens sessions on goframework.io plugins by name: the
// connector is the plugin's name. With List and Caller it is the
// Catalog too.
type PluginOpener struct {
	// Named returns the plugin named: an app.Plugins' Named.
	Named func(name string) protocol.Opener
	// List returns the plugins' names (an app.Plugins' Names); Caller the
	// plugin named as a Caller (an app.Plugins' Named).
	List   func() []string
	Caller func(name string) protocol.Caller
}

func (thisRef PluginOpener) Open(ctx context.Context, connector string, params bridgeapi.Open) (bridgeapi.Account, func(), error) {
	session, err := thisRef.Named(connector).Open(ctx, protocol.APIName[bridgeapi.Account](), bridgeapi.Version, params)
	if err != nil {
		return nil, nil, err
	}
	return bridgeapi.NewAccount(session), func() { session.Close(context.Background()) }, nil
}

func (thisRef PluginOpener) Names() []string {
	if thisRef.List == nil {
		return nil
	}
	return thisRef.List()
}

func (thisRef PluginOpener) Form(ctx context.Context, connector string) (bridgeapi.Form, error) {
	if thisRef.Caller == nil {
		return bridgeapi.Form{}, errors.New("bridges: no connector's form can be asked")
	}
	return bridgeapi.NewConnector(thisRef.Caller(connector)).Form(ctx)
}

// Host runs the bridges.
type Host struct {
	core   *core.Core
	opener Opener
	warnf  func(format string, args ...any)
	// Poll is how often the accounts are read again (bridges set up meanwhile
	// start); Wait how long a connector holds a read open.
	Poll, Wait time.Duration

	lock    sync.Mutex
	running map[string]*runner
	wakes   map[string]chan struct{}
	refresh chan struct{}
	stopped sync.WaitGroup
}

// runner is an account's runner: how to stop it, and the account's
// Updated it started with (a newer one starts it again).
type runner struct {
	stop    context.CancelFunc
	updated time.Time
}

// New returns the bridges' host; Run runs it.
func New(c *core.Core, opener Opener, warnf func(format string, args ...any)) *Host {
	if warnf == nil {
		warnf = func(string, ...any) {}
	}
	return &Host{core: c, opener: opener, warnf: warnf, Poll: 5 * time.Second, Wait: 10 * time.Second,
		running: map[string]*runner{}, wakes: map[string]chan struct{}{}, refresh: make(chan struct{}, 1)}
}

// Wake tells the senders that something was queued: core.Options.Outbound.
func (thisRef *Host) Wake() {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for _, wake := range thisRef.wakes {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// Refresh reads the accounts again now, not at the next poll: a bridge
// added starts, one paused or removed stops, one changed starts again.
func (thisRef *Host) Refresh() {
	select {
	case thisRef.refresh <- struct{}{}:
	default:
	}
}

// Run starts a runner for each bridge account not paused, and for those
// set up later, stops those paused or removed, starts again those changed,
// until ctx ends; then it waits for them.
func (thisRef *Host) Run(ctx context.Context) {
	defer thisRef.stopped.Wait()
	for {
		accounts, err := thisRef.core.BridgeAccounts(ctx)
		if err != nil && ctx.Err() == nil {
			thisRef.warnf("bridges: reading the accounts: %v", err)
		}
		if err == nil {
			thisRef.follow(ctx, accounts)
		}
		select {
		case <-time.After(thisRef.Poll):
		case <-thisRef.refresh:
		case <-ctx.Done():
			return
		}
	}
}

// follow makes the runners match the accounts.
func (thisRef *Host) follow(ctx context.Context, accounts []core.BridgeAccount) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	wanted := map[string]bool{}
	for _, account := range accounts {
		if account.Paused {
			continue
		}
		wanted[account.ID] = true
		if current := thisRef.running[account.ID]; current != nil {
			if current.updated.Equal(account.Updated) {
				continue
			}
			current.stop() // changed: start again with what it is now
		}
		runCtx, stop := context.WithCancel(ctx)
		mine := &runner{stop: stop, updated: account.Updated}
		thisRef.running[account.ID] = mine
		if thisRef.wakes[account.ID] == nil {
			thisRef.wakes[account.ID] = make(chan struct{}, 1)
		}
		wake := thisRef.wakes[account.ID]
		thisRef.stopped.Add(1)
		trycatch.Go(func() {
			defer thisRef.stopped.Done()
			defer func() {
				thisRef.lock.Lock()
				if thisRef.running[account.ID] == mine {
					delete(thisRef.running, account.ID)
				}
				thisRef.lock.Unlock()
				stop()
			}()
			thisRef.runAccount(runCtx, account, wake)
		})
	}
	for id, current := range thisRef.running {
		if !wanted[id] {
			current.stop()
			delete(thisRef.running, id)
			delete(thisRef.wakes, id)
		}
	}
}

// Connectors returns the connectors the catalog lists, each with its form
// (none for a connector too old to tell it, or not answering).
func (thisRef *Host) Connectors(ctx context.Context) []chatapi.Connector {
	catalog, ok := thisRef.opener.(Catalog)
	if !ok {
		return nil
	}
	names := slices.Clone(catalog.Names())
	slices.Sort(names)
	connectors := make([]chatapi.Connector, 0, len(names))
	for _, name := range names {
		connector := chatapi.Connector{Name: name}
		asking, cancel := context.WithTimeout(ctx, 5*time.Second)
		form, err := catalog.Form(asking, name)
		cancel()
		if err == nil {
			connector = ConnectorOf(name, form)
		}
		connectors = append(connectors, connector)
	}
	return connectors
}

// ConnectorOf is a connector's form as chatapi tells it.
func ConnectorOf(name string, form bridgeapi.Form) chatapi.Connector {
	connector := chatapi.Connector{Name: name, Platform: form.Platform, Help: form.Help, OAuth: form.OAuth, ReadOnly: form.ReadOnly}
	for _, field := range form.Fields {
		connector.Fields = append(connector.Fields, chatapi.ConnectorField{Key: field.Key, Label: field.Label, Kind: chatapi.FieldKind(field.Kind),
			Required: field.Required, Default: field.Default, Help: field.Help, Advanced: field.Advanced, Credential: field.Credential,
			Choices: field.Choices})
	}
	return connector
}

// testWait is how long a test's read waits for an event.
const testWait = 2 * time.Second

// Test opens a session of connector with open's settings and credentials,
// asks what the platform is, reads once (what it reads is kept nowhere),
// and closes it.
func (thisRef *Host) Test(ctx context.Context, connector string, open bridgeapi.Open) (chatapi.BridgeTested, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	account, closeSession, err := thisRef.opener.Open(ctx, connector, open)
	if err != nil {
		return chatapi.BridgeTested{}, fmt.Errorf("%w: opening the connector: %v", chatapi.ErrInvalid, err)
	}
	defer closeSession()
	capabilities, err := account.Describe(ctx)
	if err != nil {
		return chatapi.BridgeTested{}, fmt.Errorf("%w: %v", chatapi.ErrInvalid, err)
	}
	tested := chatapi.BridgeTested{Platform: capabilities.Platform, MaxText: capabilities.MaxText, DMs: capabilities.DMs, Edits: capabilities.Edits}
	batch, err := account.Next(ctx, bridgeapi.NextRequest{Cursor: open.Cursor, Wait: testWait})
	if err != nil {
		return tested, fmt.Errorf("%w: reading: %v", chatapi.ErrInvalid, err)
	}
	tested.Events = len(batch.Events)
	return tested, nil
}

var reconnect = resilience.Backoff{Base: time.Second, Cap: time.Minute, Jitter: resilience.EqualJitter}

// runAccount keeps a session of the account's connector, opening it again
// when it ends, until ctx does.
func (thisRef *Host) runAccount(ctx context.Context, account core.BridgeAccount, wake chan struct{}) {
	for attempt := 1; ctx.Err() == nil; attempt++ {
		// The cursor as kept now: a session opened again reads on from it.
		accounts, err := thisRef.core.BridgeAccounts(ctx)
		if err == nil {
			for _, a := range accounts {
				if a.ID == account.ID {
					account = a
				}
			}
		}
		started := time.Now()
		err = thisRef.session(ctx, account, wake)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			thisRef.warnf("bridges: %s (#%s): %v", account.Connector, account.ChannelID, err)
			thisRef.core.SetBridgeError(ctx, account.ID, err.Error())
		}
		if time.Since(started) > time.Minute {
			attempt = 1 // it ran a while: start the waits over
		}
		select {
		case <-time.After(reconnect.Delay(attempt)):
		case <-ctx.Done():
		}
	}
}

// session runs one session: reading and sending, until either fails.
func (thisRef *Host) session(ctx context.Context, account core.BridgeAccount, wake chan struct{}) error {
	connector, closeSession, err := thisRef.opener.Open(ctx, account.Connector, bridgeapi.Open{
		AccountID: account.ID, Settings: account.Settings, Credentials: account.Credentials, Cursor: account.Cursor,
	})
	if err != nil {
		return fmt.Errorf("opening the connector: %w", err)
	}
	defer closeSession()
	thisRef.core.SetBridgeError(ctx, account.ID, "")
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := make(chan error, 2)
	go func() { failed <- thisRef.read(sessionCtx, account, connector) }()
	go func() { failed <- thisRef.send(sessionCtx, account, connector, wake) }()
	return <-failed
}

// read reads the platform's events into the org, keeping the cursor.
func (thisRef *Host) read(ctx context.Context, account core.BridgeAccount, connector bridgeapi.Account) error {
	cursor := account.Cursor
	for ctx.Err() == nil {
		batch, err := connector.Next(ctx, bridgeapi.NextRequest{Cursor: cursor, Wait: thisRef.Wait})
		if err != nil {
			return fmt.Errorf("reading: %w", err)
		}
		if len(batch.Events) == 0 && batch.Cursor == cursor {
			continue
		}
		if err := thisRef.core.ApplyInbound(ctx, account.ID, batch); err != nil {
			return fmt.Errorf("keeping what was read: %w", err)
		}
		cursor = batch.Cursor
	}
	return nil
}

// sendRetry is the wait before a send is tried again; refusedAfter how many
// tries make a send fail for good.
var sendRetry = resilience.Backoff{Base: 2 * time.Second, Cap: 5 * time.Minute, Jitter: resilience.EqualJitter}

const refusedAfter = 8

// send sends the account's queue, oldest first.
func (thisRef *Host) send(ctx context.Context, account core.BridgeAccount, connector bridgeapi.Account, wake chan struct{}) error {
	for ctx.Err() == nil {
		job, found, err := thisRef.core.NextOutbound(ctx, account.ID)
		if err != nil {
			return fmt.Errorf("reading the queue: %w", err)
		}
		if !found {
			select {
			case <-wake:
			case <-time.After(time.Second):
			case <-ctx.Done():
			}
			continue
		}
		var published bridgeapi.Published
		if job.Kind == "reply" {
			published, err = connector.Reply(ctx, bridgeapi.Reply{Txn: job.Txn, Parent: job.Parent, Text: job.Text})
		} else {
			published, err = connector.Publish(ctx, bridgeapi.Post{Txn: job.Txn, Text: job.Text})
		}
		if err == nil {
			if err := thisRef.core.OutboundSent(ctx, account.ID, job.Txn, published); err != nil {
				return fmt.Errorf("keeping a send: %w", err)
			}
			continue
		}
		if ctx.Err() != nil || errors.Is(err, protocol.ErrUnavailable) {
			return fmt.Errorf("sending: %w", err) // the connector went: open it again
		}
		attempts := job.Attempts + 1
		thisRef.warnf("bridges: %s (#%s): a send, try %d: %v", account.Connector, account.ChannelID, attempts, err)
		if err := thisRef.core.OutboundFailed(ctx, job.ID, err.Error(), time.Now().Add(sendRetry.Delay(attempts)), attempts >= refusedAfter); err != nil {
			return err
		}
	}
	return nil
}
