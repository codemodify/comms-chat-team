package server

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
)

// The admins' calls (chatapi.Server's from Reauthenticate on). Each acts as
// the calling client's actor; the core checks the roles and the
// re-authentication in the transaction it changes in. What a bridge needs
// beyond the core (its connector, a test, OAuth) is the bridges' host's.

// Bridges is the bridges' host as the server needs it.
type Bridges interface {
	// Connectors returns the connectors found, each with its form.
	Connectors(ctx context.Context) []chatapi.Connector
	// Test opens a session of connector with open's settings and
	// credentials, describes it and reads once, keeping nothing.
	Test(ctx context.Context, connector string, open bridgeapi.Open) (chatapi.BridgeTested, error)
	// Refresh reads the bridges again now: one paused, removed or changed
	// stops or starts again.
	Refresh()
}

// Authorizers authorize a connector's accounts through OAuth: Begin
// registers at the platform for the client's redirect and returns where
// the browser goes; Finish takes the browser's return (for the user who
// began it) and returns the account's credentials. The flows begun are
// theirs.
type Authorizers interface {
	Begin(ctx context.Context, userID, connector string, settings map[string]string, redirect string) (chatapi.SignInWithStart, error)
	Finish(ctx context.Context, userID, state string, query url.Values) (connector string, credentials map[string]string, err error)
}

func (thisRef *Server) Reauthenticate(ctx context.Context, reauth chatapi.Reauth) (chatapi.ReauthGrant, error) {
	return audited(thisRef, ctx, "Reauthenticate", "", func(a core.Actor) (chatapi.ReauthGrant, error) { return thisRef.core.Reauthenticate(ctx, a, reauth) })
}

func (thisRef *Server) People(ctx context.Context) ([]chatapi.Person, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Person, error) { return thisRef.core.People(ctx, a) })
}

func (thisRef *Server) UpdateUser(ctx context.Context, update chatapi.UserUpdate) (chatapi.User, error) {
	return audited(thisRef, ctx, "UpdateUser", update.ID, func(a core.Actor) (chatapi.User, error) {
		user, err := thisRef.core.UpdateUser(ctx, a, update)
		if err == nil && user.Deactivated && update.Deactivated != nil {
			thisRef.live.revokedUser(ctx, user.ID)
		}
		return user, err
	})
}

func (thisRef *Server) AddBot(ctx context.Context, bot chatapi.NewBot) (chatapi.BotAdded, error) {
	return audited(thisRef, ctx, "AddBot", bot.Handle, func(a core.Actor) (chatapi.BotAdded, error) { return thisRef.core.AddBot(ctx, a, bot) })
}

func (thisRef *Server) IssueToken(ctx context.Context, issue chatapi.TokenIssue) (string, error) {
	return audited(thisRef, ctx, "IssueToken", issue.UserID, func(a core.Actor) (string, error) { return thisRef.core.IssueTokenFor(ctx, a, issue) })
}

func (thisRef *Server) SetUserPassword(ctx context.Context, set chatapi.UserPassword) error {
	return auditedErr(thisRef, ctx, "SetUserPassword", set.UserID, func(a core.Actor) error { return thisRef.core.SetUserPassword(ctx, a, set) })
}

func (thisRef *Server) UserDevices(ctx context.Context, userID string) ([]chatapi.Device, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Device, error) {
		devices, err := thisRef.core.UserDevices(ctx, a, userID)
		for i := range devices {
			devices[i].Current = false // the admin's device is not theirs
		}
		return devices, err
	})
}

func (thisRef *Server) RevokeUserDevice(ctx context.Context, device chatapi.UserDevice) error {
	return auditedErr(thisRef, ctx, "RevokeUserDevice", device.UserID + "/" + device.DeviceID, func(a core.Actor) error {
		if err := thisRef.core.RevokeUserDevice(ctx, a, device); err != nil {
			return err
		}
		thisRef.live.revoked(ctx, core.Actor{UserID: device.UserID, DeviceID: device.DeviceID})
		return nil
	})
}

func (thisRef *Server) CreateInvite(ctx context.Context, invite chatapi.NewInvite) (chatapi.InviteCreated, error) {
	return audited(thisRef, ctx, "CreateInvite", string(invite.Role), func(a core.Actor) (chatapi.InviteCreated, error) { return thisRef.core.CreateInvite(ctx, a, invite) })
}

func (thisRef *Server) Invites(ctx context.Context) ([]chatapi.Invite, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Invite, error) { return thisRef.core.Invites(ctx, a) })
}

func (thisRef *Server) RevokeInvite(ctx context.Context, id string) error {
	return auditedErr(thisRef, ctx, "RevokeInvite", id, func(a core.Actor) error { return thisRef.core.RevokeInvite(ctx, a, id) })
}

// RedeemInvite is for a client without a token, as SignIn is: a signed-in
// client has an account already.
func (thisRef *Server) RedeemInvite(ctx context.Context, redeem chatapi.Redeem) (chatapi.SignedIn, error) {
	return thisRef.core.RedeemInvite(ctx, redeem)
}

func (thisRef *Server) DeleteGroup(ctx context.Context, id string) error {
	return auditedErr(thisRef, ctx, "DeleteGroup", id, func(a core.Actor) error { return thisRef.core.DeleteGroup(ctx, a, id) })
}

func (thisRef *Server) RemoveMembers(ctx context.Context, members chatapi.Members) error {
	return auditedErr(thisRef, ctx, "RemoveMembers", members.ChannelID, func(a core.Actor) error { return thisRef.core.RemoveMembers(ctx, a, members) })
}

func (thisRef *Server) ChannelFiles(ctx context.Context, query chatapi.FilesQuery) (chatapi.FilesPage, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.FilesPage, error) { return thisRef.core.ChannelFiles(ctx, a, query) })
}

func (thisRef *Server) Directory(ctx context.Context, query chatapi.DirectoryQuery) ([]chatapi.DirectoryEntry, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.DirectoryEntry, error) { return thisRef.core.Directory(ctx, a, query) })
}

func (thisRef *Server) UpdateOrg(ctx context.Context, update chatapi.OrgUpdate) (chatapi.Org, error) {
	return audited(thisRef, ctx, "UpdateOrg", "", func(a core.Actor) (chatapi.Org, error) { return thisRef.core.UpdateOrg(ctx, a, update) })
}

func (thisRef *Server) ServerInfo(ctx context.Context) (chatapi.ServerInfo, error) {
	return as(thisRef, ctx, func(a core.Actor) (chatapi.ServerInfo, error) {
		if err := thisRef.core.MustBeAdmin(ctx, a); err != nil {
			return chatapi.ServerInfo{}, err
		}
		info := thisRef.options.Info
		options := thisRef.core.SignInOptions(ctx)
		info.Providers, info.Passkeys = options.Providers, options.Passkeys
		info.Connectors = nil
		for _, connector := range thisRef.connectors(ctx) {
			info.Connectors = append(info.Connectors, connector.Name)
		}
		return info, nil
	})
}

// connectors are the bridges' host's, none without one.
func (thisRef *Server) connectors(ctx context.Context) []chatapi.Connector {
	if thisRef.options.Bridges == nil {
		return nil
	}
	return thisRef.options.Bridges.Connectors(ctx)
}

// knownConnector refuses a connector the server did not find: a client
// picks among those, never names a program.
func (thisRef *Server) knownConnector(ctx context.Context, name string) error {
	for _, connector := range thisRef.connectors(ctx) {
		if connector.Name == name {
			return nil
		}
	}
	return fmt.Errorf("%w: no connector %q on this server", chatapi.ErrInvalid, name)
}

// refresh tells the bridges' host to read the bridges again.
func (thisRef *Server) refresh() {
	if thisRef.options.Bridges != nil {
		thisRef.options.Bridges.Refresh()
	}
}

// credentials are the credentials a bridge call carries: those given, or
// those an authorization keeps under ref (for this actor and connector);
// nil when neither. Either wants a Reauthenticate grant (reauth).
func (thisRef *Server) credentials(ctx context.Context, a core.Actor, connector string, given map[string]string, ref, reauth string) (map[string]string, error) {
	if given == nil && ref == "" {
		return nil, nil
	}
	if given != nil && ref != "" {
		return nil, fmt.Errorf("%w: credentials or an authorization's reference, not both", chatapi.ErrInvalid)
	}
	if err := thisRef.core.Sensitive(ctx, a, reauth); err != nil {
		return nil, err
	}
	if ref != "" {
		return thisRef.core.TakeAuthorized(a, connector, ref)
	}
	return given, nil
}

func (thisRef *Server) Connectors(ctx context.Context) ([]chatapi.Connector, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Connector, error) {
		if err := thisRef.core.MustBeAdmin(ctx, a); err != nil {
			return nil, err
		}
		return thisRef.connectors(ctx), nil
	})
}

func (thisRef *Server) Bridges(ctx context.Context) ([]chatapi.Bridge, error) {
	return as(thisRef, ctx, func(a core.Actor) ([]chatapi.Bridge, error) { return thisRef.core.Bridges(ctx, a) })
}

func (thisRef *Server) AddBridge(ctx context.Context, bridge chatapi.NewBridge) (chatapi.Bridge, error) {
	return audited(thisRef, ctx, "AddBridge", bridge.ChannelID, func(a core.Actor) (chatapi.Bridge, error) {
		if err := thisRef.core.MustBeAdmin(ctx, a); err != nil {
			return chatapi.Bridge{}, err
		}
		connector := strings.TrimSpace(bridge.Connector)
		if err := thisRef.knownConnector(ctx, connector); err != nil {
			return chatapi.Bridge{}, err
		}
		credentials, err := thisRef.credentials(ctx, a, connector, bridge.Credentials, bridge.CredentialsRef, bridge.Reauth)
		if err != nil {
			return chatapi.Bridge{}, err
		}
		account, err := thisRef.core.AddBridge(ctx, a, core.NewBridge{ChannelID: bridge.ChannelID, Connector: connector, Settings: bridge.Settings,
			Credentials: credentials, PublicDefault: bridge.PublicDefault})
		if err != nil {
			return chatapi.Bridge{}, err
		}
		thisRef.refresh()
		return thisRef.core.Bridge(ctx, a, account.ID)
	})
}

func (thisRef *Server) UpdateBridge(ctx context.Context, update chatapi.BridgeUpdate) (chatapi.Bridge, error) {
	return audited(thisRef, ctx, "UpdateBridge", update.ID, func(a core.Actor) (chatapi.Bridge, error) {
		current, err := thisRef.core.Bridge(ctx, a, update.ID)
		if err != nil {
			return current, err
		}
		credentials, err := thisRef.credentials(ctx, a, current.Connector, update.Credentials, update.CredentialsRef, update.Reauth)
		if err != nil {
			return chatapi.Bridge{}, err
		}
		if update.Settings != nil && credentials == nil && len(current.Credentials) > 0 {
			// The kept credentials would go where the new settings point.
			if err := thisRef.core.Sensitive(ctx, a, update.Reauth); err != nil {
				return chatapi.Bridge{}, err
			}
		}
		bridge, err := thisRef.core.UpdateBridge(ctx, a, core.BridgeChange{ID: update.ID, ChannelID: update.ChannelID, Settings: update.Settings,
			Credentials: credentials, PublicDefault: update.PublicDefault})
		if err == nil {
			thisRef.refresh()
		}
		return bridge, err
	})
}

func (thisRef *Server) RemoveBridge(ctx context.Context, id string) error {
	return auditedErr(thisRef, ctx, "RemoveBridge", id, func(a core.Actor) error {
		err := thisRef.core.RemoveBridge(ctx, a, id)
		if err == nil {
			thisRef.refresh()
		}
		return err
	})
}

func (thisRef *Server) PauseBridge(ctx context.Context, pause chatapi.BridgePause) (chatapi.Bridge, error) {
	return audited(thisRef, ctx, "PauseBridge", pause.ID, func(a core.Actor) (chatapi.Bridge, error) {
		bridge, err := thisRef.core.PauseBridge(ctx, a, pause.ID, pause.Paused)
		if err == nil {
			thisRef.refresh()
		}
		return bridge, err
	})
}

func (thisRef *Server) RetryBridge(ctx context.Context, id string) (chatapi.Bridge, error) {
	return audited(thisRef, ctx, "RetryBridge", id, func(a core.Actor) (chatapi.Bridge, error) {
		bridge, err := thisRef.core.RetryBridge(ctx, a, id)
		if err == nil {
			thisRef.refresh()
		}
		return bridge, err
	})
}

func (thisRef *Server) TestBridge(ctx context.Context, test chatapi.BridgeTest) (chatapi.BridgeTested, error) {
	return audited(thisRef, ctx, "TestBridge", test.ID + test.Connector, func(a core.Actor) (chatapi.BridgeTested, error) {
		if err := thisRef.core.MustBeAdmin(ctx, a); err != nil {
			return chatapi.BridgeTested{}, err
		}
		if thisRef.options.Bridges == nil {
			return chatapi.BridgeTested{}, fmt.Errorf("%w: this server runs no connectors", chatapi.ErrInvalid)
		}
		open := bridgeapi.Open{AccountID: "test", Settings: test.Settings, Credentials: test.Credentials}
		connector := strings.TrimSpace(test.Connector)
		if test.ID != "" {
			account, err := thisRef.core.BridgeAccountFor(ctx, a, test.ID)
			if err != nil {
				return chatapi.BridgeTested{}, err
			}
			connector, open.AccountID = account.Connector, account.ID
			if open.Settings == nil {
				open.Settings = account.Settings
			}
			if open.Credentials == nil && test.CredentialsRef == "" {
				if test.Settings != nil && len(account.Credentials) > 0 {
					// The kept credentials would go where the settings given point.
					if err := thisRef.core.Sensitive(ctx, a, test.Reauth); err != nil {
						return chatapi.BridgeTested{}, err
					}
				}
				open.Credentials = account.Credentials
			}
		}
		if err := thisRef.knownConnector(ctx, connector); err != nil {
			return chatapi.BridgeTested{}, err
		}
		if test.CredentialsRef != "" {
			// Peeked at, not spent: a test comes before the save that takes it.
			credentials, err := thisRef.core.PeekAuthorized(a, connector, test.CredentialsRef)
			if err != nil {
				return chatapi.BridgeTested{}, err
			}
			open.Credentials = credentials
		}
		return thisRef.options.Bridges.Test(ctx, connector, open)
	})
}

func (thisRef *Server) BeginBridgeAuthorize(ctx context.Context, begin chatapi.BridgeAuthorizeBegin) (chatapi.SignInWithStart, error) {
	return audited(thisRef, ctx, "BeginBridgeAuthorize", begin.Connector, func(a core.Actor) (chatapi.SignInWithStart, error) {
		if err := thisRef.core.Sensitive(ctx, a, begin.Reauth); err != nil {
			return chatapi.SignInWithStart{}, err
		}
		connector := strings.TrimSpace(begin.Connector)
		if err := thisRef.knownConnector(ctx, connector); err != nil {
			return chatapi.SignInWithStart{}, err
		}
		if !slices.ContainsFunc(thisRef.connectors(ctx), func(c chatapi.Connector) bool { return c.Name == connector && c.OAuth }) || thisRef.options.Authorize == nil {
			return chatapi.SignInWithStart{}, fmt.Errorf("%w: %s's accounts are not authorized in a browser", chatapi.ErrInvalid, connector)
		}
		if err := core.CheckLoopback(begin.RedirectURL); err != nil {
			return chatapi.SignInWithStart{}, err
		}
		return thisRef.options.Authorize.Begin(ctx, a.UserID, connector, begin.Settings, begin.RedirectURL)
	})
}

func (thisRef *Server) FinishBridgeAuthorize(ctx context.Context, answer chatapi.SignInWithAnswer) (chatapi.BridgeAuthorized, error) {
	return audited(thisRef, ctx, "FinishBridgeAuthorize", "", func(a core.Actor) (chatapi.BridgeAuthorized, error) {
		if err := thisRef.core.MustBeAdmin(ctx, a); err != nil {
			return chatapi.BridgeAuthorized{}, err
		}
		if thisRef.options.Authorize == nil {
			return chatapi.BridgeAuthorized{}, fmt.Errorf("%w: no authorization begun", chatapi.ErrInvalid)
		}
		connector, credentials, err := thisRef.options.Authorize.Finish(ctx, a.UserID, answer.State, answer.Query)
		if err != nil {
			return chatapi.BridgeAuthorized{}, err
		}
		return thisRef.core.KeepAuthorized(a, connector, credentials)
	})
}

func (thisRef *Server) Import(ctx context.Context, start chatapi.ImportStart, data io.Reader) (chatapi.ImportPreview, error) {
	return audited(thisRef, ctx, "Import", string(start.Kind), func(a core.Actor) (chatapi.ImportPreview, error) { return thisRef.core.Import(ctx, a, start, data) })
}

func (thisRef *Server) RunImport(ctx context.Context, run chatapi.ImportRun) (chatapi.Imported, error) {
	return audited(thisRef, ctx, "RunImport", run.ID, func(a core.Actor) (chatapi.Imported, error) { return thisRef.core.RunImport(ctx, a, run) })
}

// audited is as, telling the server's log who made an admin call, on what
// (IDs, never a secret), and how it went.
func audited[T any](thisRef *Server, ctx context.Context, call, target string, do func(core.Actor) (T, error)) (T, error) {
	return as(thisRef, ctx, func(a core.Actor) (T, error) {
		value, err := do(a)
		thisRef.audit(a, call, target, err)
		return value, err
	})
}

func auditedErr(thisRef *Server, ctx context.Context, call, target string, do func(core.Actor) error) error {
	_, err := audited(thisRef, ctx, call, target, func(a core.Actor) (struct{}, error) { return struct{}{}, do(a) })
	return err
}

// audit writes an admin call to Options.Audit.
func (thisRef *Server) audit(a core.Actor, call, target string, err error) {
	if thisRef.options.Audit == nil {
		return
	}
	outcome := "done"
	if err != nil {
		outcome = "refused: " + err.Error()
	}
	thisRef.options.Audit("admin: %s %s by user %s, device %s: %s", call, target, a.UserID, a.DeviceID, outcome)
}

func (thisRef *Server) DeleteChannel(ctx context.Context, del chatapi.ChannelDelete) error {
	return auditedErr(thisRef, ctx, "DeleteChannel", del.ID, func(a core.Actor) error { return thisRef.core.DeleteChannel(ctx, a, del) })
}

func (thisRef *Server) DeleteTopic(ctx context.Context, topicID string) error {
	return auditedErr(thisRef, ctx, "DeleteTopic", topicID, func(a core.Actor) error { return thisRef.core.DeleteTopic(ctx, a, topicID) })
}
