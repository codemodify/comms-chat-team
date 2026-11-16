package clientd

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	oauth2 "goframework.io/auth-oauth2"
)

// The admins' calls, passed on to the server (which checks the roles and
// the re-authentication): the daemon holds nothing of theirs but a bridge's
// OAuth begun from a UI, whose browser comes back to a port of this
// machine.

func (thisRef *Daemon) Reauthenticate(ctx context.Context, reauth chatapi.Reauth) (chatapi.ReauthGrant, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.ReauthGrant, error) { return s.Reauthenticate(ctx, reauth) })
}

func (thisRef *Daemon) People(ctx context.Context) ([]chatapi.Person, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Person, error) { return s.People(ctx) })
}

func (thisRef *Daemon) UpdateUser(ctx context.Context, update chatapi.UserUpdate) (chatapi.User, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.User, error) { return s.UpdateUser(ctx, update) })
}

func (thisRef *Daemon) AddBot(ctx context.Context, bot chatapi.NewBot) (chatapi.BotAdded, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.BotAdded, error) { return s.AddBot(ctx, bot) })
}

func (thisRef *Daemon) IssueToken(ctx context.Context, issue chatapi.TokenIssue) (string, error) {
	return call(thisRef, func(s chatapi.Server) (string, error) { return s.IssueToken(ctx, issue) })
}

func (thisRef *Daemon) SetUserPassword(ctx context.Context, set chatapi.UserPassword) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.SetUserPassword(ctx, set) })
}

func (thisRef *Daemon) UserDevices(ctx context.Context, userID string) ([]chatapi.Device, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Device, error) { return s.UserDevices(ctx, userID) })
}

func (thisRef *Daemon) RevokeUserDevice(ctx context.Context, device chatapi.UserDevice) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.RevokeUserDevice(ctx, device) })
}

func (thisRef *Daemon) CreateInvite(ctx context.Context, invite chatapi.NewInvite) (chatapi.InviteCreated, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.InviteCreated, error) { return s.CreateInvite(ctx, invite) })
}

func (thisRef *Daemon) Invites(ctx context.Context) ([]chatapi.Invite, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Invite, error) { return s.Invites(ctx) })
}

func (thisRef *Daemon) RevokeInvite(ctx context.Context, id string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.RevokeInvite(ctx, id) })
}

func (thisRef *Daemon) DeleteGroup(ctx context.Context, id string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.DeleteGroup(ctx, id) })
}

func (thisRef *Daemon) RemoveMembers(ctx context.Context, members chatapi.Members) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.RemoveMembers(ctx, members) })
}

func (thisRef *Daemon) ChannelFiles(ctx context.Context, query chatapi.FilesQuery) (chatapi.FilesPage, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.FilesPage, error) { return s.ChannelFiles(ctx, query) })
}

func (thisRef *Daemon) Directory(ctx context.Context, query chatapi.DirectoryQuery) ([]chatapi.DirectoryEntry, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.DirectoryEntry, error) { return s.Directory(ctx, query) })
}

func (thisRef *Daemon) UpdateOrg(ctx context.Context, update chatapi.OrgUpdate) (chatapi.Org, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Org, error) { return s.UpdateOrg(ctx, update) })
}

func (thisRef *Daemon) ServerInfo(ctx context.Context) (chatapi.ServerInfo, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.ServerInfo, error) { return s.ServerInfo(ctx) })
}

func (thisRef *Daemon) Connectors(ctx context.Context) ([]chatapi.Connector, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Connector, error) { return s.Connectors(ctx) })
}

func (thisRef *Daemon) Bridges(ctx context.Context) ([]chatapi.Bridge, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Bridge, error) { return s.Bridges(ctx) })
}

func (thisRef *Daemon) AddBridge(ctx context.Context, bridge chatapi.NewBridge) (chatapi.Bridge, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Bridge, error) { return s.AddBridge(ctx, bridge) })
}

func (thisRef *Daemon) UpdateBridge(ctx context.Context, update chatapi.BridgeUpdate) (chatapi.Bridge, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Bridge, error) { return s.UpdateBridge(ctx, update) })
}

func (thisRef *Daemon) RemoveBridge(ctx context.Context, id string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.RemoveBridge(ctx, id) })
}

func (thisRef *Daemon) PauseBridge(ctx context.Context, pause chatapi.BridgePause) (chatapi.Bridge, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Bridge, error) { return s.PauseBridge(ctx, pause) })
}

func (thisRef *Daemon) RetryBridge(ctx context.Context, id string) (chatapi.Bridge, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Bridge, error) { return s.RetryBridge(ctx, id) })
}

func (thisRef *Daemon) TestBridge(ctx context.Context, test chatapi.BridgeTest) (chatapi.BridgeTested, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.BridgeTested, error) { return s.TestBridge(ctx, test) })
}

func (thisRef *Daemon) Import(ctx context.Context, start chatapi.ImportStart, data io.Reader) (chatapi.ImportPreview, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.ImportPreview, error) { return s.Import(ctx, start, data) })
}

func (thisRef *Daemon) RunImport(ctx context.Context, run chatapi.ImportRun) (chatapi.Imported, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Imported, error) { return s.RunImport(ctx, run) })
}

// bridgeFlows holds the one bridge authorization begun from a UI.
type bridgeFlows struct {
	lock    sync.Mutex
	current *bridgeFlow
}

// bridgeFlow is a bridge authorization begun: where the browser comes
// back, and the state its return carries.
type bridgeFlow struct {
	loopback *oauth2.Loopback
	begun    chatapi.SignInWithStart
}

// replace makes flow the current one (nil: none), closing the one before.
func (thisRef *bridgeFlows) replace(flow *bridgeFlow) {
	thisRef.lock.Lock()
	old := thisRef.current
	thisRef.current = flow
	thisRef.lock.Unlock()
	if old != nil {
		old.loopback.Close()
	}
}

func (thisRef *Daemon) StartBridgeAuthorize(ctx context.Context, start clientapi.BridgeAuthorizeStart) (chatapi.SignInWithStart, error) {
	loopback, err := oauth2.NewLoopback("/authorized")
	if err != nil {
		return chatapi.SignInWithStart{}, err
	}
	flow := &bridgeFlow{loopback: loopback}
	flow.begun, err = call(thisRef, func(s chatapi.Server) (chatapi.SignInWithStart, error) {
		return s.BeginBridgeAuthorize(ctx, chatapi.BridgeAuthorizeBegin{Connector: start.Connector, Settings: start.Settings,
			RedirectURL: loopback.RedirectURL, Reauth: start.Reauth})
	})
	if err != nil {
		loopback.Close()
		return chatapi.SignInWithStart{}, err
	}
	thisRef.bridgeFlows.replace(flow)
	time.AfterFunc(providerTime, func() {
		thisRef.bridgeFlows.lock.Lock()
		stale := thisRef.bridgeFlows.current == flow
		thisRef.bridgeFlows.lock.Unlock()
		if stale {
			thisRef.bridgeFlows.replace(nil)
		}
	})
	if start.Open && thisRef.options.OpenBrowser != nil {
		thisRef.options.OpenBrowser(flow.begun.URL)
	}
	return flow.begun, nil
}

func (thisRef *Daemon) FinishBridgeAuthorize(ctx context.Context) (chatapi.BridgeAuthorized, error) {
	thisRef.bridgeFlows.lock.Lock()
	flow := thisRef.bridgeFlows.current
	thisRef.bridgeFlows.lock.Unlock()
	if flow == nil {
		return chatapi.BridgeAuthorized{}, fmt.Errorf("%w: no authorization begun, or it took too long: begin again", chatapi.ErrInvalid)
	}
	query, err := flow.loopback.Wait(ctx, &oauth2.Flow{State: flow.begun.State})
	if err != nil {
		return chatapi.BridgeAuthorized{}, fmt.Errorf("waiting for the browser: %w", err)
	}
	thisRef.bridgeFlows.replace(nil) // the browser came back: the flow is spent
	return call(thisRef, func(s chatapi.Server) (chatapi.BridgeAuthorized, error) {
		return s.FinishBridgeAuthorize(ctx, chatapi.SignInWithAnswer{State: flow.begun.State, Query: query})
	})
}

func (thisRef *Daemon) MoveToTopic(ctx context.Context, move chatapi.TopicMove) (chatapi.Topic, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.Topic, error) { return s.MoveToTopic(ctx, move) })
}

func (thisRef *Daemon) DeleteChannel(ctx context.Context, del chatapi.ChannelDelete) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.DeleteChannel(ctx, del) })
}

func (thisRef *Daemon) DeleteTopic(ctx context.Context, topicID string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.DeleteTopic(ctx, topicID) })
}
