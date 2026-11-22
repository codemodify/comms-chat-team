// Package server offers the org (package core) to clients over
// goframework.io's application protocol: chatapi.Server, for each call
// acting as the user the client's token names, and the org's events, kept
// in its database (Kept).
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
)

// Server is chatapi.Server over a Core.
type Server struct {
	core    *core.Core
	live    *Live
	options Options
	// actorOf names who is calling; from the client's identity by
	// default, set in tests.
	actorOf func(ctx context.Context) (core.Actor, error)
}

var _ chatapi.Server = (*Server)(nil)

// Options are what the server knows beyond its Core: the bridges it runs,
// and how it is set up (ServerInfo).
type Options struct {
	// Bridges are the bridges' host; nil: no connectors (Connectors lists
	// none, a bridge cannot be tested).
	Bridges Bridges
	// Info is what ServerInfo tells admins of the settings (the providers'
	// and passkeys' parts are the core's, the connectors the bridges').
	Info chatapi.ServerInfo
	// Authorize authorizes an account of a connector through OAuth
	// (bridges.Authorizers); nil: none can be.
	Authorize Authorizers
	// Audit takes a line for each admin call: who, which, on what (IDs,
	// never a secret), done or refused; nil: none.
	Audit func(format string, args ...any)
}

// New returns the Server for c.
func New(c *core.Core) *Server { return NewWith(c, Options{}) }

// NewWith returns the Server for c, with the bridges and settings given.
func NewWith(c *core.Core, options Options) *Server {
	return &Server{core: c, live: newLive(c), options: options, actorOf: identityActor}
}

// Live is what the server tells its clients as it happens: give its
// Connected and Disconnected to the clients' config, the clients to its
// Follow, and run its Run.
func (thisRef *Server) Live() *Live { return thisRef.live }

// Kept is how the clients are given the org's events: from its database,
// each to those it is told to.
func Kept(c *core.Core) clienthost.Kept { return clienthost.Kept{Log: c.KeptLog()} }

// Wake wakes the clients following the org's events after each commit
// that appended some: give its Appended to core.Options.Appended, then the
// clients, once made, to Follow.
type Wake struct {
	clients atomic.Pointer[clienthost.Clients]
}

// Appended is core.Options.Appended.
func (thisRef *Wake) Appended(int64) {
	if clients := thisRef.clients.Load(); clients != nil {
		clients.Appended()
	}
}

// Follow wakes clients from now on.
func (thisRef *Wake) Follow(clients *clienthost.Clients) { thisRef.clients.Store(clients) }

// Identity is how a client's identity names its actor: "user/device".
func Identity(actor core.Actor) string { return actor.UserID + "/" + actor.DeviceID }

// SigningIn is the identity of a client that came without a token: it may
// only SignIn (and begin a provider's or a passkey's sign-in for it).
const SigningIn = "signing-in"

// Admit returns clienthost's Admit for c: a client presenting a device's
// token is that device's user; one presenting none comes in to sign in
// (SigningIn), and nothing else.
func Admit(c *core.Core) func(clienthost.Credentials) (string, error) {
	return func(credentials clienthost.Credentials) (string, error) {
		if credentials.Token == "" {
			return SigningIn, nil
		}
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

func (thisRef *Server) SignIn(ctx context.Context, signIn chatapi.SignIn) (chatapi.SignedIn, error) {
	return thisRef.core.SignIn(ctx, signIn)
}

func (thisRef *Server) SetPassword(ctx context.Context, change chatapi.PasswordChange) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.SetPassword(ctx, a, change) })
}

func (thisRef *Server) StartTwoStep(ctx context.Context) (chatapi.TwoStepKey, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.TwoStepKey, error) { return thisRef.core.StartTwoStep(ctx, a) })
}

func (thisRef *Server) ConfirmTwoStep(ctx context.Context, code string) ([]string, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]string, error) { return thisRef.core.ConfirmTwoStep(ctx, a, code) })
}

func (thisRef *Server) RemovePassword(ctx context.Context, password string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.RemovePassword(ctx, a, password) })
}

func (thisRef *Server) StopTwoStep(ctx context.Context, password string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.StopTwoStep(ctx, a, password) })
}

func (thisRef *Server) SignInMethods(ctx context.Context) (chatapi.SignInMethods, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.SignInMethods, error) { return thisRef.core.SignInMethods(ctx, a) })
}

// signingIn says whether the calling client came without a token, to sign
// in.
func signingIn(ctx context.Context) bool {
	client := clienthost.ClientOf(ctx)
	return client != nil && client.Identity() == SigningIn
}

// beginning runs begin for a client signing in (no actor), else as the
// calling client's actor.
func beginning[T any](thisRef *Server, ctx context.Context, begin func(*core.Actor) (T, error)) (T, error) {
	if signingIn(ctx) {
		return begin(nil)
	}
	return as(thisRef, ctx, func(a core.Actor) (T, error) { return begin(&a) })
}

func (thisRef *Server) BeginSignInWith(ctx context.Context, begin chatapi.SignInWithBegin) (chatapi.SignInWithStart, error) {
	return beginning(thisRef, ctx, func(a *core.Actor) (chatapi.SignInWithStart, error) {
		return thisRef.core.BeginSignInWith(ctx, a, begin)
	})
}

func (thisRef *Server) LinkSignInWith(ctx context.Context, answer chatapi.SignInWithAnswer) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.LinkSignInWith(ctx, a, answer) })
}

func (thisRef *Server) UnlinkSignInWith(ctx context.Context, provider string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.UnlinkSignInWith(ctx, a, provider) })
}

func (thisRef *Server) BeginPasskey(ctx context.Context, reauth chatapi.Reauth) (chatapi.PasskeyStart, error) {
	return beginning(thisRef, ctx, func(a *core.Actor) (chatapi.PasskeyStart, error) { return thisRef.core.BeginPasskey(ctx, a, reauth) })
}

func (thisRef *Server) BeginPasskeyCheck(ctx context.Context) (chatapi.PasskeyStart, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.PasskeyStart, error) { return thisRef.core.BeginPasskeyCheck(ctx, a) })
}

func (thisRef *Server) FinishPasskey(ctx context.Context, answer chatapi.PasskeyAnswer) (chatapi.Passkey, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Passkey, error) { return thisRef.core.FinishPasskey(ctx, a, answer) })
}

func (thisRef *Server) RemovePasskey(ctx context.Context, id string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.RemovePasskey(ctx, a, id) })
}

func (thisRef *Server) Snapshot(ctx context.Context) (chatapi.Snapshot, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Snapshot, error) { return thisRef.core.Snapshot(ctx, a) })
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

func (thisRef *Server) MoveToTopic(ctx context.Context, move chatapi.TopicMove) (chatapi.Topic, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.Topic, error) { return thisRef.core.MoveToTopic(ctx, a, move) })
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

func (thisRef *Server) SignInOptions(ctx context.Context) (chatapi.SignInOptions, error) {
	return thisRef.core.SignInOptions(ctx), nil
}

func (thisRef *Server) UpdateProfile(ctx context.Context, update chatapi.ProfileUpdate) (chatapi.User, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.User, error) { return thisRef.core.UpdateProfile(ctx, a, update) })
}

func (thisRef *Server) Devices(ctx context.Context) ([]chatapi.Device, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Device, error) { return thisRef.core.Devices(ctx, a) })
}

func (thisRef *Server) RevokeDevice(ctx context.Context, id string) error {
	return asErr(thisRef, ctx, func(a core.Actor) error {
		if err := thisRef.core.RevokeDevice(ctx, a, id); err != nil {
			return err
		}
		thisRef.live.revoked(ctx, core.Actor{UserID: a.UserID, DeviceID: id})
		return nil
	})
}

func (thisRef *Server) Typing(ctx context.Context, typing chatapi.Typing) error {
	return asErr(thisRef, ctx, func(a core.Actor) error {
		members, err := thisRef.core.ChannelMembers(ctx, a, typing.ChannelID)
		if err != nil {
			return err
		}
		typing.UserID = a.UserID
		thisRef.live.typing(typing, members)
		return nil
	})
}

func (thisRef *Server) SetAway(ctx context.Context, away bool) error {
	return asErr(thisRef, ctx, func(a core.Actor) error {
		if client := clienthost.ClientOf(ctx); client != nil {
			thisRef.live.setAway(a.UserID, client.ID(), away)
		}
		return nil
	})
}

func (thisRef *Server) SetNotify(ctx context.Context, notify chatapi.ChannelNotify) error {
	return asErr(thisRef, ctx, func(a core.Actor) error { return thisRef.core.SetNotify(ctx, a, notify) })
}

func (thisRef *Server) SetDoNotDisturb(ctx context.Context, dnd chatapi.DoNotDisturb) error {
	return asErr(thisRef, ctx, func(a core.Actor) error {
		if err := thisRef.core.SetDoNotDisturb(ctx, a, dnd); err != nil {
			return err
		}
		return thisRef.live.RefreshQuiet(ctx)
	})
}

// IsClientError reports whether err is one the client caused (an answer,
// not a failure of the server), for logging.
func IsClientError(err error) bool {
	for _, known := range []error{chatapi.ErrNotFound, chatapi.ErrForbidden, chatapi.ErrInvalid, chatapi.ErrTopicRequired,
		chatapi.ErrTooLate, chatapi.ErrArchived, chatapi.ErrTooLarge, chatapi.ErrSignIn, chatapi.ErrCodeNeeded, chatapi.ErrTooManyTries, chatapi.ErrReauth,
		protocol.ErrNotKept} {
		if errors.Is(err, known) {
			return true
		}
	}
	return false
}
