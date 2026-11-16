package core

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// The bridges as admins manage them from a client: listed with their
// status, changed, paused, retried, removed. Their credentials never leave
// the server: a Bridge names the keys set, never their values.

// bridgeView is a bridge as chatapi tells it: the keys of its credentials
// only, its status, its queue's counts.
func bridgeView(ctx context.Context, q querier, account BridgeAccount) (chatapi.Bridge, error) {
	bridge := chatapi.Bridge{ID: account.ID, ChannelID: account.ChannelID, Connector: account.Connector, Settings: account.Settings,
		PublicDefault: account.PublicDefault, LastError: account.LastError, Failures: account.Failures, LastRead: account.LastRead,
		Created: account.Created, Updated: account.Updated}
	for key := range account.Credentials {
		bridge.Credentials = append(bridge.Credentials, key)
	}
	slices.Sort(bridge.Credentials)
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(state = 'pending'), 0), COALESCE(SUM(state = 'failed'), 0) FROM outbound WHERE account_id = ?`, account.ID).
		Scan(&bridge.Queued, &bridge.Failed)
	if err != nil {
		return bridge, err
	}
	switch {
	case account.Paused:
		bridge.State = chatapi.BridgePaused
	case account.Failures >= chatapi.BridgeFailingAfter || bridge.Failed > 0:
		bridge.State = chatapi.BridgeFailing
	case account.LastError != "":
		bridge.State = chatapi.BridgeRetrying
	default:
		bridge.State = chatapi.BridgeWorking
	}
	return bridge, nil
}

// emitToAdmins appends an event told to each admin and owner (an event
// row each: the events' audiences have no "admins").
func (thisRef *tx) emitToAdmins(ctx context.Context, event chatapi.Event) error {
	rows, err := thisRef.QueryContext(ctx, `SELECT id FROM users WHERE role IN ('owner', 'admin') AND deactivated = 0 ORDER BY id`)
	if err != nil {
		return err
	}
	var admins []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		admins = append(admins, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range admins {
		if err := thisRef.emit(ctx, audience{userID: id}, event); err != nil {
			return err
		}
	}
	return nil
}

// bridgeChanged tells the admins a bridge as it is now.
func (thisRef *tx) bridgeChanged(ctx context.Context, accountID string) error {
	account, err := thisRef.core.bridgeAccount(ctx, thisRef, accountID)
	if err != nil {
		return err
	}
	bridge, err := bridgeView(ctx, thisRef, account)
	if err != nil {
		return err
	}
	return thisRef.emitToAdmins(ctx, chatapi.Event{Kind: chatapi.BridgeChanged, Bridge: &bridge})
}

// Bridges lists the bridges as admins see them; admins only.
func (thisRef *Core) Bridges(ctx context.Context, actor Actor) ([]chatapi.Bridge, error) {
	var bridges []chatapi.Bridge
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		accounts, err := thisRef.bridgeAccounts(ctx, t)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			bridge, err := bridgeView(ctx, t, account)
			if err != nil {
				return err
			}
			bridges = append(bridges, bridge)
		}
		return nil
	})
	return bridges, err
}

// Bridge returns a bridge as admins see it; admins only.
func (thisRef *Core) Bridge(ctx context.Context, actor Actor, id string) (chatapi.Bridge, error) {
	var bridge chatapi.Bridge
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		account, err := thisRef.bridgeAccount(ctx, t, id)
		if err != nil {
			return err
		}
		bridge, err = bridgeView(ctx, t, account)
		return err
	})
	return bridge, err
}

// BridgeAccountFor returns a bridge's account, its credentials opened, for
// a test of its connector on the server; admins only.
func (thisRef *Core) BridgeAccountFor(ctx context.Context, actor Actor, id string) (BridgeAccount, error) {
	if err := mustBeAdmin(ctx, thisRef.db, actor); err != nil {
		return BridgeAccount{}, err
	}
	return thisRef.bridgeAccount(ctx, thisRef.db, id)
}

// BridgeChange changes a bridge; nil fields stay as they are. Settings and
// Credentials are replaced whole.
type BridgeChange struct {
	ID            string
	ChannelID     *string
	Settings      map[string]string
	Credentials   map[string]string
	PublicDefault *bool
}

// UpdateBridge changes a bridge's settings, credentials, public default or
// channel; admins only. Its session starts again (Updated).
func (thisRef *Core) UpdateBridge(ctx context.Context, actor Actor, change BridgeChange) (chatapi.Bridge, error) {
	var bridge chatapi.Bridge
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		account, err := thisRef.bridgeAccount(ctx, t, change.ID)
		if err != nil {
			return err
		}
		if change.Settings != nil {
			settings, _ := json.Marshal(change.Settings)
			if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET settings = ? WHERE id = ?`, settings, account.ID); err != nil {
				return err
			}
		}
		if change.Credentials != nil {
			if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET credentials = ? WHERE id = ?`,
				thisRef.sealCredentials(account.ID, change.Credentials), account.ID); err != nil {
				return err
			}
		}
		if change.PublicDefault != nil {
			if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET public_default = ? WHERE id = ?`, *change.PublicDefault, account.ID); err != nil {
				return err
			}
		}
		moved := change.ChannelID != nil && *change.ChannelID != account.ChannelID
		if change.PublicDefault != nil && *change.PublicDefault != account.PublicDefault && !moved {
			// The channel's members' composers follow its default.
			if err := t.bridgeChannel(ctx, account.ChannelID, account.Connector); err != nil {
				return err
			}
		}
		if moved {
			channel, err := bridgeable(ctx, t, *change.ChannelID)
			if err != nil {
				return err
			}
			if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET channel_id = ? WHERE id = ?`, channel.ID, account.ID); err != nil {
				return err
			}
			if err := t.bridgeChannel(ctx, account.ChannelID, ""); err != nil {
				return err
			}
			if err := t.bridgeChannel(ctx, channel.ID, account.Connector); err != nil {
				return err
			}
		}
		if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET updated = ?, failures = 0, last_error = '' WHERE id = ?`, millis(t.now), account.ID); err != nil {
			return err
		}
		if account, err = thisRef.bridgeAccount(ctx, t, account.ID); err != nil {
			return err
		}
		if bridge, err = bridgeView(ctx, t, account); err != nil {
			return err
		}
		return t.emitToAdmins(ctx, chatapi.Event{Kind: chatapi.BridgeChanged, Bridge: &bridge})
	})
	return bridge, err
}

// PauseBridge pauses a bridge (its session ends; nothing is read or sent;
// its queue is kept) or resumes it; admins only.
func (thisRef *Core) PauseBridge(ctx context.Context, actor Actor, id string, paused bool) (chatapi.Bridge, error) {
	return thisRef.changeBridge(ctx, actor, id, `UPDATE bridge_accounts SET paused = ?, updated = ? WHERE id = ?`, paused, millis(thisRef.now()), id)
}

// RetryBridge puts the bridge's failed sends back in the queue, forgets
// its failures, and starts its session again; admins only.
func (thisRef *Core) RetryBridge(ctx context.Context, actor Actor, id string) (chatapi.Bridge, error) {
	bridge, err := thisRef.changeBridge(ctx, actor, id, `UPDATE outbound SET state = 'pending', attempts = 0, not_before = 0 WHERE account_id = ? AND state = 'failed'`, id)
	if err != nil {
		return bridge, err
	}
	return thisRef.changeBridge(ctx, actor, id, `UPDATE bridge_accounts SET failures = 0, updated = ? WHERE id = ?`, millis(thisRef.now()), id)
}

// changeBridge runs one statement on a bridge, admins only, and tells the
// admins the bridge as it is then.
func (thisRef *Core) changeBridge(ctx context.Context, actor Actor, id, statement string, args ...any) (chatapi.Bridge, error) {
	var bridge chatapi.Bridge
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		account, err := thisRef.bridgeAccount(ctx, t, id)
		if err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, statement, args...); err != nil {
			return err
		}
		if account, err = thisRef.bridgeAccount(ctx, t, account.ID); err != nil {
			return err
		}
		if bridge, err = bridgeView(ctx, t, account); err != nil {
			return err
		}
		t.outbound = true // the senders look at the queue again
		return t.emitToAdmins(ctx, chatapi.Event{Kind: chatapi.BridgeChanged, Bridge: &bridge})
	})
	return bridge, err
}

// RemoveBridge removes a bridge; admins only. The channel stays, with its
// history and its contacts; its messages waiting to go to the platform are
// dropped, and what mapped the platform's IDs is forgotten.
func (thisRef *Core) RemoveBridge(ctx context.Context, actor Actor, id string) error {
	return thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		account, err := thisRef.bridgeAccount(ctx, t, id)
		if err != nil {
			return err
		}
		for _, table := range []string{"outbound", "external_refs", "external_identities"} {
			if _, err := t.ExecContext(ctx, `DELETE FROM `+table+` WHERE account_id = ?`, account.ID); err != nil {
				return err
			}
		}
		if _, err := t.ExecContext(ctx, `DELETE FROM bridge_accounts WHERE id = ?`, account.ID); err != nil {
			return err
		}
		// Messages awaiting an approval to go out go nowhere now.
		if _, err := t.ExecContext(ctx, `UPDATE messages SET awaiting_approval = 0 WHERE channel_id = ? AND awaiting_approval = 1`, account.ChannelID); err != nil {
			return err
		}
		if err := t.bridgeChannel(ctx, account.ChannelID, ""); err != nil {
			return err
		}
		removed := chatapi.Bridge{ID: account.ID, ChannelID: account.ChannelID, Connector: account.Connector, Created: account.Created, Updated: t.now}
		return t.emitToAdmins(ctx, chatapi.Event{Kind: chatapi.BridgeRemoved, Bridge: &removed})
	})
}

// BridgeByChannel returns the bridge of a channel, by the channel's name,
// for the command line.
func (thisRef *Core) BridgeByChannel(ctx context.Context, channelName string) (BridgeAccount, error) {
	channel, err := thisRef.ChannelNamed(ctx, channelName)
	if err != nil {
		return BridgeAccount{}, err
	}
	var id string
	if err := thisRef.db.QueryRowContext(ctx, `SELECT id FROM bridge_accounts WHERE channel_id = ?`, channel.ID).Scan(&id); err != nil {
		return BridgeAccount{}, notFound(err, "a bridge of #"+channel.Name)
	}
	return thisRef.bridgeAccount(ctx, thisRef.db, id)
}

// bridgeCredentials are credentials an OAuth authorization got, kept until
// a bridge takes them (CredentialsRef): for the admin who got them, and
// the connector they are for.
type bridgeCredentials struct {
	userID      string
	connector   string
	credentials map[string]string
}

// authorizedFor is how long credentials an authorization got are kept for
// a bridge to take.
const authorizedFor = 15 * time.Minute

// KeepAuthorized keeps credentials an authorization got for actor, and
// returns their reference and when it expires.
func (thisRef *Core) KeepAuthorized(actor Actor, connector string, credentials map[string]string) (chatapi.BridgeAuthorized, error) {
	ref := "cct-ref-" + randomToken()
	expires := time.Now().Add(authorizedFor) // pending holds by the real clock
	err := thisRef.authorized.put(ref, bridgeCredentials{userID: actor.UserID, connector: connector, credentials: credentials}, expires)
	return chatapi.BridgeAuthorized{Ref: ref, Expires: expires}, err
}

// TakeAuthorized returns the credentials a reference names, once: those
// actor got for connector. ErrInvalid otherwise.
func (thisRef *Core) TakeAuthorized(actor Actor, connector, ref string) (map[string]string, error) {
	// Looked at first: someone else's try spends nothing.
	if _, err := thisRef.PeekAuthorized(actor, connector, ref); err != nil {
		return nil, err
	}
	kept, ok := thisRef.authorized.take(ref)
	if !ok {
		return nil, invalid("the authorization is unknown, spent or expired: authorize again")
	}
	return kept.credentials, nil
}

// PeekAuthorized returns the credentials a reference names, keeping them
// (a test, before the save that takes them).
func (thisRef *Core) PeekAuthorized(actor Actor, connector, ref string) (map[string]string, error) {
	kept, ok := thisRef.authorized.peek(ref)
	if !ok || kept.userID != actor.UserID || kept.connector != connector {
		return nil, invalid("the authorization is unknown, spent or expired: authorize again")
	}
	return kept.credentials, nil
}
