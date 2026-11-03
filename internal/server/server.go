// Package server offers the org (package core) to clients over
// goframework.io's application protocol: chatapi.Server, for each call
// acting as the user the client's token names, and the live event stream.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/events"
)

// batch is how many events a stream reads from the database at once.
const batch = 500

// appendedTopic carries the newest event's ID after a commit.
var appendedTopic = events.NewTopic[int64]("chat.events.appended")

// Server is chatapi.Server over a Core.
type Server struct {
	core *core.Core
	bus  *events.Bus
	// actorOf names who is calling; from the client's identity by
	// default, set in tests.
	actorOf func(ctx context.Context) (core.Actor, error)
}

var _ chatapi.Server = (*Server)(nil)

// New returns the Server for c. Events are woken through bus: open c
// with Options.Appended set to Appended(bus).
func New(c *core.Core, bus *events.Bus) *Server {
	return &Server{core: c, bus: bus, actorOf: identityActor}
}

// Appended returns the function to give core.Options.Appended: it tells
// the streams of the bus that events were appended.
func Appended(bus *events.Bus) func(int64) {
	return func(lastEventID int64) {
		// The streams' subscriptions drop the oldest wake-up when one is
		// waiting: publishing never blocks a commit.
		appendedTopic.Publish(context.Background(), bus, lastEventID)
	}
}

// Identity is how a client's identity names its actor: "user/device".
func Identity(actor core.Actor) string { return actor.UserID + "/" + actor.DeviceID }

// Admit returns clienthost's Admit for c: a client presenting a device's
// token is that device's user.
func Admit(c *core.Core) func(clienthost.Credentials) (string, error) {
	return func(credentials clienthost.Credentials) (string, error) {
		actor, err := c.Authenticate(context.Background(), credentials.Token)
		if err != nil {
			return "", err
		}
		return Identity(actor), nil
	}
}

func identityActor(ctx context.Context) (core.Actor, error) {
	client := clienthost.ClientOf(ctx)
	if client == nil {
		return core.Actor{}, fmt.Errorf("%w: no client", chatapi.ErrForbidden)
	}
	user, device, found := strings.Cut(client.Identity(), "/")
	if !found || user == "" || device == "" {
		return core.Actor{}, fmt.Errorf("%w: the client's identity names no device", chatapi.ErrForbidden)
	}
	return core.Actor{UserID: user, DeviceID: device}, nil
}

// as runs do as the calling client's actor.
func as[T any](thisRef *Server, ctx context.Context, do func(core.Actor) (T, error)) (T, error) {
	actor, err := thisRef.actorOf(ctx)
	if err != nil {
		var zero T
		return zero, err
	}
	return do(actor)
}

func asErr(thisRef *Server, ctx context.Context, do func(core.Actor) error) error {
	_, err := as(thisRef, ctx, func(actor core.Actor) (struct{}, error) { return struct{}{}, do(actor) })
	return err
}

func (thisRef *Server) Snapshot(ctx context.Context) (chatapi.Snapshot, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Snapshot, error) { return thisRef.core.Snapshot(ctx, a) })
}

// Events streams the actor's events after the one given: what the
// database holds first, then, woken by each commit, what comes.
func (thisRef *Server) Events(ctx context.Context, after int64) (iter.Seq2[chatapi.Event, error], error) {
	actor, err := thisRef.actorOf(ctx)
	if err != nil {
		return nil, err
	}
	// Asked now, so that a client asking for events too old hears it as
	// the call's answer rather than as the stream's first error.
	if _, err := thisRef.core.Events(ctx, actor, after, 1); err != nil {
		return nil, err
	}
	return func(yield func(chatapi.Event, error) bool) {
		// Subscribed before reading, so that a commit between the read and
		// the wait still wakes it.
		wake := make(chan struct{}, 1)
		subscription := appendedTopic.Subscribe(thisRef.bus, func(context.Context, int64) error {
			select {
			case wake <- struct{}{}:
			default:
			}
			return nil
		}, events.Async(1, events.DropOldest))
		defer subscription.Close()
		for {
			found, err := thisRef.core.Events(ctx, actor, after, batch)
			if err != nil {
				if ctx.Err() == nil {
					yield(chatapi.Event{}, err)
				}
				return
			}
			for _, event := range found {
				if !yield(event, nil) {
					return
				}
				after = event.ID
			}
			if len(found) == batch {
				continue
			}
			select {
			case <-wake:
			case <-ctx.Done():
				return
			}
		}
	}, nil
}

func (thisRef *Server) CreateGroup(ctx context.Context, group chatapi.NewGroup) (chatapi.Group, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Group, error) { return thisRef.core.CreateGroup(ctx, a, group) })
}

func (thisRef *Server) UpdateGroup(ctx context.Context, update chatapi.GroupUpdate) (chatapi.Group, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Group, error) { return thisRef.core.UpdateGroup(ctx, a, update) })
}

func (thisRef *Server) CreateChannel(ctx context.Context, channel chatapi.NewChannel) (chatapi.Channel, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Channel, error) { return thisRef.core.CreateChannel(ctx, a, channel) })
}

func (thisRef *Server) UpdateChannel(ctx context.Context, update chatapi.ChannelUpdate) (chatapi.Channel, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Channel, error) { return thisRef.core.UpdateChannel(ctx, a, update) })
}

func (thisRef *Server) JoinChannel(ctx context.Context, channelID string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.JoinChannel(ctx, a, channelID) })
}

func (thisRef *Server) LeaveChannel(ctx context.Context, channelID string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.LeaveChannel(ctx, a, channelID) })
}

func (thisRef *Server) AddMembers(ctx context.Context, members chatapi.Members) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.AddMembers(ctx, a, members) })
}

func (thisRef *Server) OpenDirect(ctx context.Context, userIDs []string) (chatapi.Channel, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Channel, error) { return thisRef.core.OpenDirect(ctx, a, userIDs) })
}

func (thisRef *Server) Topics(ctx context.Context, query chatapi.TopicQuery) ([]chatapi.Topic, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Topic, error) { return thisRef.core.Topics(ctx, a, query) })
}

func (thisRef *Server) UpdateTopic(ctx context.Context, update chatapi.TopicUpdate) (chatapi.Topic, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Topic, error) { return thisRef.core.UpdateTopic(ctx, a, update) })
}

func (thisRef *Server) Send(ctx context.Context, message chatapi.Outgoing) (chatapi.Message, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Message, error) { return thisRef.core.Send(ctx, a, message) })
}

func (thisRef *Server) Edit(ctx context.Context, edit chatapi.MessageEdit) (chatapi.Message, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Message, error) { return thisRef.core.Edit(ctx, a, edit) })
}

func (thisRef *Server) Delete(ctx context.Context, messageID string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.Delete(ctx, a, messageID) })
}

func (thisRef *Server) History(ctx context.Context, query chatapi.HistoryQuery) (chatapi.HistoryPage, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.HistoryPage, error) { return thisRef.core.History(ctx, a, query) })
}

func (thisRef *Server) Approve(ctx context.Context, messageID string) (chatapi.Message, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Message, error) { return thisRef.core.Approve(ctx, a, messageID) })
}

func (thisRef *Server) React(ctx context.Context, reaction chatapi.Reaction) (chatapi.Message, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Message, error) { return thisRef.core.React(ctx, a, reaction) })
}

func (thisRef *Server) Upload(ctx context.Context, file chatapi.NewFile, data io.Reader) (chatapi.File, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.File, error) { return thisRef.core.Upload(ctx, a, file, data) })
}

func (thisRef *Server) Download(ctx context.Context, fileID string) (io.ReadCloser, error) {
	return as(thisRef, ctx, func(a core.Actor) (io.ReadCloser, error) {
		_, reader, err := thisRef.core.Download(ctx, a, fileID)
		return reader, err
	})
}

func (thisRef *Server) EditHistory(ctx context.Context, messageID string) ([]chatapi.Revision, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Revision, error) { return thisRef.core.EditHistory(ctx, a, messageID) })
}

func (thisRef *Server) Search(ctx context.Context, query chatapi.SearchQuery) (chatapi.SearchResults, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.SearchResults, error) { return thisRef.core.Search(ctx, a, query) })
}

func (thisRef *Server) Receipts(ctx context.Context, channelID string) ([]chatapi.Receipt, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Receipt, error) { return thisRef.core.Receipts(ctx, a, channelID) })
}

func (thisRef *Server) SendReceipts(ctx context.Context, send bool) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.SendReceipts(ctx, a, send) })
}

func (thisRef *Server) MarkRead(ctx context.Context, mark chatapi.ReadMark) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.MarkRead(ctx, a, mark) })
}

// IsClientError reports whether err is one the client caused (an answer,
// not a failure of the server), for logging.
func IsClientError(err error) bool {
	for _, known := range []error{chatapi.ErrNotFound, chatapi.ErrForbidden, chatapi.ErrInvalid, chatapi.ErrTopicRequired,
		chatapi.ErrTooLate, chatapi.ErrArchived, chatapi.ErrResync} {
		if errors.Is(err, known) {
			return true
		}
	}
	return false
}
