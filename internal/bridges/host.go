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
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/app-spec/protocol"
	"goframework.io/resilience"
	"goframework.io/trycatch"
)

// Opener opens a session of a connector for an account.
type Opener interface {
	Open(ctx context.Context, connector string, params bridgeapi.Open) (bridgeapi.Account, func(), error)
}

// PluginOpener opens sessions on goframework.io plugins by name: the
// connector is the plugin's name.
type PluginOpener struct {
	// Named returns the plugin named: an app.Plugins' Named.
	Named func(name string) protocol.Opener
}

func (thisRef PluginOpener) Open(ctx context.Context, connector string, params bridgeapi.Open) (bridgeapi.Account, func(), error) {
	session, err := thisRef.Named(connector).Open(ctx, protocol.APIName[bridgeapi.Account](), bridgeapi.Version, params)
	if err != nil {
		return nil, nil, err
	}
	return bridgeapi.NewAccount(session), func() { session.Close(context.Background()) }, nil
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
	running map[string]bool
	wakes   map[string]chan struct{}
	stopped sync.WaitGroup
}

// New returns the bridges' host; Run runs it.
func New(c *core.Core, opener Opener, warnf func(format string, args ...any)) *Host {
	if warnf == nil {
		warnf = func(string, ...any) {}
	}
	return &Host{core: c, opener: opener, warnf: warnf, Poll: 5 * time.Second, Wait: 10 * time.Second,
		running: map[string]bool{}, wakes: map[string]chan struct{}{}}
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

// Run starts a runner for each bridge account, and for those set up
// later, until ctx ends; then it waits for them.
func (thisRef *Host) Run(ctx context.Context) {
	defer thisRef.stopped.Wait()
	for {
		accounts, err := thisRef.core.BridgeAccounts(ctx)
		if err != nil && ctx.Err() == nil {
			thisRef.warnf("bridges: reading the accounts: %v", err)
		}
		for _, account := range accounts {
			thisRef.lock.Lock()
			if !thisRef.running[account.ID] {
				thisRef.running[account.ID] = true
				thisRef.wakes[account.ID] = make(chan struct{}, 1)
				wake := thisRef.wakes[account.ID]
				thisRef.stopped.Add(1)
				trycatch.Go(func() {
					defer thisRef.stopped.Done()
					thisRef.runAccount(ctx, account, wake)
				})
			}
			thisRef.lock.Unlock()
		}
		select {
		case <-time.After(thisRef.Poll):
		case <-ctx.Done():
			return
		}
	}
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
