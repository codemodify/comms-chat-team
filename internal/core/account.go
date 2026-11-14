package core

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// SignInOptions tells how this server lets people sign in, besides a
// handle and a password: for a sign-in screen, asked without a token.
func (thisRef *Core) SignInOptions(context.Context) chatapi.SignInOptions {
	return chatapi.SignInOptions{Providers: thisRef.providers.names, Passkeys: thisRef.party != nil}
}

// UpdateProfile changes actor's own profile: their name (1 to 80
// characters; the handle when cleared).
func (thisRef *Core) UpdateProfile(ctx context.Context, actor Actor, update chatapi.ProfileUpdate) (chatapi.User, error) {
	var user chatapi.User
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		if user, err = userByID(ctx, t, actor.UserID); err != nil {
			return err
		}
		if update.Name != nil {
			name := strings.TrimSpace(*update.Name)
			if name == "" {
				name = user.Handle
			}
			if utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n\t") {
				return invalid("a name has 80 characters at most, on one line")
			}
			if _, err := t.ExecContext(ctx, `UPDATE users SET name = ? WHERE id = ?`, name, actor.UserID); err != nil {
				return err
			}
			user.Name = name
		}
		return t.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.UserUpdated, User: &user})
	})
	return user, err
}

// Devices lists actor's devices not revoked, the newest first, actor's own
// marked Current.
func (thisRef *Core) Devices(ctx context.Context, actor Actor) ([]chatapi.Device, error) {
	rows, err := thisRef.db.QueryContext(ctx, `SELECT id, name, created, COALESCE(last_seen, 0) FROM devices WHERE user_id = ? AND revoked = 0 ORDER BY created DESC, id DESC`, actor.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var devices []chatapi.Device
	for rows.Next() {
		var device chatapi.Device
		var created, seen int64
		if err := rows.Scan(&device.ID, &device.Name, &created, &seen); err != nil {
			return nil, err
		}
		device.Created, device.Current = fromMillis(created), device.ID == actor.DeviceID
		if seen > 0 {
			device.LastSeen = fromMillis(seen)
		}
		devices = append(devices, device)
	}
	return devices, rows.Err()
}

// RevokeDevice revokes one of actor's devices: its token is refused from
// then on. ErrNotFound for a device that is not theirs, or is revoked.
func (thisRef *Core) RevokeDevice(ctx context.Context, actor Actor, id string) error {
	return thisRef.update(ctx, func(t *tx) error {
		result, err := t.ExecContext(ctx, `UPDATE devices SET revoked = 1 WHERE id = ? AND user_id = ? AND revoked = 0`, id, actor.UserID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("%w: device %s", chatapi.ErrNotFound, id)
		}
		return nil
	})
}

// ChannelMembers returns the members of a channel actor is a member of:
// those a Typing of theirs is told to. ErrForbidden when actor is not one.
func (thisRef *Core) ChannelMembers(ctx context.Context, actor Actor, channelID string) ([]string, error) {
	member, err := isMember(ctx, thisRef.db, channelID, actor.UserID)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, forbidden("not a member of the channel")
	}
	return membersOf(ctx, thisRef.db, channelID)
}

// Prefs returns userID's preferences.
func (thisRef *Core) Prefs(ctx context.Context, userID string) (chatapi.Prefs, error) {
	return prefsOf(ctx, thisRef.db, userID)
}

func prefsOf(ctx context.Context, q querier, userID string) (chatapi.Prefs, error) {
	var prefs chatapi.Prefs
	var until int64
	err := q.QueryRowContext(ctx, `SELECT dnd, dnd_until FROM users WHERE id = ?`, userID).Scan(&prefs.DoNotDisturb.On, &until)
	if err != nil {
		return prefs, notFound(err, "user")
	}
	if prefs.DoNotDisturb.On && until > 0 {
		prefs.DoNotDisturb.Until = fromMillis(until)
	}
	rows, err := q.QueryContext(ctx, `SELECT channel_id, level FROM notify_levels WHERE user_id = ? ORDER BY channel_id`, userID)
	if err != nil {
		return prefs, err
	}
	defer rows.Close()
	for rows.Next() {
		var channelID, level string
		if err := rows.Scan(&channelID, &level); err != nil {
			return prefs, err
		}
		if prefs.Notify == nil {
			prefs.Notify = map[string]chatapi.NotifyLevel{}
		}
		prefs.Notify[channelID] = chatapi.NotifyLevel(level)
	}
	return prefs, rows.Err()
}

// SetNotify sets how actor hears of a channel they may see.
func (thisRef *Core) SetNotify(ctx context.Context, actor Actor, notify chatapi.ChannelNotify) error {
	switch notify.Level {
	case chatapi.NotifyDefault, chatapi.NotifyAll, chatapi.NotifyMentions, chatapi.NotifyNone:
	default:
		return invalid("no notification level %q (all, mentions, none, or empty for the default)", notify.Level)
	}
	return thisRef.update(ctx, func(t *tx) error {
		if err := mustSee(ctx, t, actor, notify.ChannelID); err != nil {
			return err
		}
		var err error
		if notify.Level == chatapi.NotifyDefault {
			_, err = t.ExecContext(ctx, `DELETE FROM notify_levels WHERE user_id = ? AND channel_id = ?`, actor.UserID, notify.ChannelID)
		} else {
			_, err = t.ExecContext(ctx, `INSERT INTO notify_levels (user_id, channel_id, level) VALUES (?, ?, ?)
ON CONFLICT (user_id, channel_id) DO UPDATE SET level = excluded.level`, actor.UserID, notify.ChannelID, string(notify.Level))
		}
		if err != nil {
			return err
		}
		return t.prefsChanged(ctx, actor.UserID)
	})
}

// SetDoNotDisturb switches actor's do-not-disturb on (until a time in the
// future, or until switched off) or off.
func (thisRef *Core) SetDoNotDisturb(ctx context.Context, actor Actor, dnd chatapi.DoNotDisturb) error {
	until := int64(0)
	if dnd.On && !dnd.Until.IsZero() {
		if !dnd.Until.After(thisRef.now()) {
			return invalid("do-not-disturb's end is past")
		}
		until = millis(dnd.Until)
	}
	return thisRef.update(ctx, func(t *tx) error {
		if _, err := t.ExecContext(ctx, `UPDATE users SET dnd = ?, dnd_until = ? WHERE id = ?`, dnd.On, until, actor.UserID); err != nil {
			return err
		}
		return t.prefsChanged(ctx, actor.UserID)
	})
}

// prefsChanged tells userID's devices their preferences as they are now.
func (thisRef *tx) prefsChanged(ctx context.Context, userID string) error {
	prefs, err := prefsOf(ctx, thisRef, userID)
	if err != nil {
		return err
	}
	return thisRef.emit(ctx, audience{userID: userID}, chatapi.Event{Kind: chatapi.PrefsChanged, Prefs: &prefs})
}

// Quiet returns the users whose do-not-disturb holds at the time given,
// for their presence.
func (thisRef *Core) Quiet(ctx context.Context, at time.Time) (map[string]bool, error) {
	quiet := map[string]bool{}
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		rows, err := t.QueryContext(ctx, `SELECT id FROM users WHERE dnd = 1 AND (dnd_until = 0 OR dnd_until > ?)`, millis(at))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			quiet[id] = true
		}
		return rows.Err()
	})
	return quiet, err
}
