package core

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
	randomx "goframework.io/xtend-random"
)

// The admins' calls: re-authentication for the sensitive ones, people,
// groups and channels as admins manage them, the org's settings. Every
// call checks the actor's role in the transaction it changes in; the
// sensitive ones also want a Reauthenticate grant (mustReauth), but from
// the server's own command line (a Local actor).

func randomToken() string { return randomx.Token(256) }

// grant is a Reauthenticate's proof: good for its user, on its device.
type grant struct{ userID, deviceID string }

// Reauthenticate proves actor again (their password, or a passkey's answer
// for one who has none) and returns a grant good for chatapi.ReauthFor, on
// this device. A user with neither a password nor a passkey has nothing to
// prove it with: refused, so that a token alone never makes a sensitive
// change.
func (thisRef *Core) Reauthenticate(ctx context.Context, actor Actor, reauth chatapi.Reauth) (chatapi.ReauthGrant, error) {
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return chatapi.ReauthGrant{}, err
	}
	count, err := passkeyCount(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return chatapi.ReauthGrant{}, err
	}
	if s.password == "" && count == 0 {
		return chatapi.ReauthGrant{}, forbidden("set a password first: it is what proves it is you for the admins' changes")
	}
	if err := thisRef.reauthenticate(ctx, actor, reauth); err != nil {
		return chatapi.ReauthGrant{}, err
	}
	token := "cct-reauth-" + randomToken()
	expires := time.Now().Add(chatapi.ReauthFor)
	if err := thisRef.grants.put(token, grant{userID: actor.UserID, deviceID: actor.DeviceID}, expires); err != nil {
		return chatapi.ReauthGrant{}, err
	}
	return chatapi.ReauthGrant{Token: token, Expires: expires}, nil
}

// mustReauth checks that token is a grant good now for actor, on actor's
// device: ErrReauth otherwise. The server's own command line (Local) needs
// none.
func (thisRef *Core) mustReauth(actor Actor, token string) error {
	if actor.Local {
		return nil
	}
	if token != "" {
		if held, ok := thisRef.grants.peek(token); ok && held.userID == actor.UserID && held.deviceID == actor.DeviceID {
			return nil
		}
	}
	return chatapi.ErrReauth
}

// mustBeOwner refuses an actor who is not an owner.
func mustBeOwner(ctx context.Context, q querier, actor Actor) error {
	user, err := userByID(ctx, q, actor.UserID)
	if err != nil {
		return err
	}
	if user.Role != chatapi.RoleOwner {
		return forbidden("owners only")
	}
	return nil
}

// adminOver returns the actor (an admin) and the target, refusing a target
// that is an owner unless the actor is one too, and contacts (their
// bridge manages them).
func adminOver(ctx context.Context, q querier, actor Actor, targetID string) (chatapi.User, chatapi.User, error) {
	me, err := userByID(ctx, q, actor.UserID)
	if err != nil {
		return me, chatapi.User{}, err
	}
	if !me.Role.Admin() {
		return me, chatapi.User{}, forbidden("admins only")
	}
	target, err := userByID(ctx, q, targetID)
	if err != nil {
		return me, target, err
	}
	if target.Role == chatapi.RoleContact {
		return me, target, invalid("@%s is a bridged platform's person: their bridge manages them", target.Handle)
	}
	if target.Role == chatapi.RoleOwner && me.Role != chatapi.RoleOwner {
		return me, target, forbidden("an owner is changed by owners only")
	}
	return me, target, nil
}

// People lists the org's people (contacts left out) with what admins see
// of them; admins only.
func (thisRef *Core) People(ctx context.Context, actor Actor) ([]chatapi.Person, error) {
	var people []chatapi.Person
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		rows, err := t.QueryContext(ctx, `
SELECT `+userColumns+`, u.created, u.password != '', u.totp_key != '', u.invited_by,
	(SELECT COUNT(*) FROM devices d WHERE d.user_id = u.id AND d.revoked = 0),
	(SELECT COALESCE(MAX(last_seen), 0) FROM devices d WHERE d.user_id = u.id),
	(SELECT COUNT(*) FROM passkeys p WHERE p.user_id = u.id)
FROM users u WHERE u.role != 'contact' ORDER BY u.handle`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var person chatapi.Person
			var role string
			var created, seen int64
			if err := rows.Scan(&person.ID, &person.Handle, &person.Name, &role, &person.Deactivated, &person.NoReceipts,
				&created, &person.Password, &person.TwoStep, &person.InvitedBy, &person.Devices, &seen, &person.Passkeys); err != nil {
				return err
			}
			person.Role, person.Created = chatapi.Role(role), fromMillis(created)
			if seen > 0 {
				person.LastSeen = fromMillis(seen)
			}
			people = append(people, person)
		}
		return rows.Err()
	})
	return people, err
}

// validRole: a role an admin may give (contacts are their bridges').
func validRole(role chatapi.Role) error {
	switch role {
	case chatapi.RoleOwner, chatapi.RoleAdmin, chatapi.RoleMember, chatapi.RoleGuest, chatapi.RoleBot:
		return nil
	}
	return invalid("no role %q (owner, admin, member, guest or bot)", role)
}

// activeOwners counts the owners not deactivated.
func activeOwners(ctx context.Context, q querier) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'owner' AND deactivated = 0`).Scan(&n)
	return n, err
}

// UpdateUser changes someone's name, role or deactivation; admins only.
// Owners are made, unmade and changed by owners only; the last owner stays
// one, and nobody deactivates themselves. A role to or from admin or
// owner, and deactivating an admin or an owner, want update.Reauth.
// Deactivating revokes every device of theirs; the server ends their
// connections.
func (thisRef *Core) UpdateUser(ctx context.Context, actor Actor, update chatapi.UserUpdate) (chatapi.User, error) {
	var user chatapi.User
	err := thisRef.update(ctx, func(t *tx) error {
		me, target, err := adminOver(ctx, t, actor, update.ID)
		if err != nil {
			return err
		}
		sensitive := false
		leavesOwners := false
		if update.Role != nil && *update.Role != target.Role {
			if err := validRole(*update.Role); err != nil {
				return err
			}
			if *update.Role == chatapi.RoleOwner && me.Role != chatapi.RoleOwner {
				return forbidden("owners are made by owners only")
			}
			sensitive = sensitive || target.Role.Admin() || update.Role.Admin()
			leavesOwners = target.Role == chatapi.RoleOwner
		}
		if update.Deactivated != nil && *update.Deactivated && !target.Deactivated {
			if target.ID == me.ID {
				return invalid("you cannot deactivate yourself")
			}
			sensitive = sensitive || target.Role.Admin()
			leavesOwners = leavesOwners || target.Role == chatapi.RoleOwner
		}
		if sensitive {
			if err := thisRef.mustReauth(actor, update.Reauth); err != nil {
				return err
			}
		}
		if leavesOwners && !target.Deactivated {
			owners, err := activeOwners(ctx, t)
			if err != nil {
				return err
			}
			if owners <= 1 {
				return invalid("@%s is the last owner: make another owner first", target.Handle)
			}
		}
		if update.Name != nil {
			name := strings.TrimSpace(*update.Name)
			if name == "" {
				name = target.Handle
			}
			if utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n\t") {
				return invalid("a name has 80 characters at most, on one line")
			}
			target.Name = name
		}
		if update.Role != nil {
			target.Role = *update.Role
		}
		if update.Deactivated != nil {
			if *update.Deactivated && !target.Deactivated {
				if _, err := t.ExecContext(ctx, `UPDATE devices SET revoked = 1 WHERE user_id = ? AND revoked = 0`, target.ID); err != nil {
					return err
				}
			}
			target.Deactivated = *update.Deactivated
		}
		if _, err := t.ExecContext(ctx, `UPDATE users SET name = ?, role = ?, deactivated = ? WHERE id = ?`,
			target.Name, string(target.Role), target.Deactivated, target.ID); err != nil {
			return err
		}
		user = target
		return t.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.UserUpdated, User: &user})
	})
	return user, err
}

// AddBot adds a bot and returns it with its first device's token; admins
// only, with bot.Reauth.
func (thisRef *Core) AddBot(ctx context.Context, actor Actor, bot chatapi.NewBot) (chatapi.BotAdded, error) {
	var added chatapi.BotAdded
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		if err := thisRef.mustReauth(actor, bot.Reauth); err != nil {
			return err
		}
		var err error
		if added.User, err = t.addUser(ctx, NewUser{Handle: bot.Handle, Name: bot.Name, Role: chatapi.RoleBot}); err != nil {
			return err
		}
		added.Token, err = t.addDevice(ctx, added.User.ID, firstOf(strings.TrimSpace(bot.Device), "agent"))
		return err
	})
	return added, err
}

// IssueTokenFor adds a device to a bot and returns its token; admins only,
// with issue.Reauth. People's tokens are not issued to a client: they come
// in by invites and sign in.
func (thisRef *Core) IssueTokenFor(ctx context.Context, actor Actor, issue chatapi.TokenIssue) (string, error) {
	var token string
	err := thisRef.update(ctx, func(t *tx) error {
		_, target, err := adminOver(ctx, t, actor, issue.UserID)
		if err != nil {
			return err
		}
		if target.Role != chatapi.RoleBot {
			return invalid("tokens are issued to bots only: invite a person instead")
		}
		if target.Deactivated {
			return invalid("@%s is deactivated", target.Handle)
		}
		if err := thisRef.mustReauth(actor, issue.Reauth); err != nil {
			return err
		}
		token, err = t.addDevice(ctx, target.ID, issue.Device)
		return err
	})
	return token, err
}

// SetUserPassword sets someone's password; admins only (an admin's or an
// owner's: owners only), with set.Reauth. Not a bot's or a contact's.
func (thisRef *Core) SetUserPassword(ctx context.Context, actor Actor, set chatapi.UserPassword) error {
	me, target, err := adminOver(ctx, thisRef.db, actor, set.UserID)
	if err != nil {
		return err
	}
	if target.Role == chatapi.RoleBot {
		return invalid("a bot signs in with its tokens, not a password")
	}
	if target.Role == chatapi.RoleAdmin && me.Role != chatapi.RoleOwner && target.ID != me.ID {
		return forbidden("an admin's password is set by owners only")
	}
	if err := thisRef.mustReauth(actor, set.Reauth); err != nil {
		return err
	}
	return thisRef.storePassword(ctx, target.ID, set.New)
}

// UserDevices lists someone's devices not revoked, the newest first;
// admins only.
func (thisRef *Core) UserDevices(ctx context.Context, actor Actor, userID string) ([]chatapi.Device, error) {
	if err := mustBeAdmin(ctx, thisRef.db, actor); err != nil {
		return nil, err
	}
	if _, err := userByID(ctx, thisRef.db, userID); err != nil {
		return nil, err
	}
	return thisRef.Devices(ctx, Actor{UserID: userID, DeviceID: actor.DeviceID})
}

// RevokeUserDevice revokes one of someone's devices; admins only (an
// owner's: owners only).
func (thisRef *Core) RevokeUserDevice(ctx context.Context, actor Actor, device chatapi.UserDevice) error {
	if _, _, err := adminOver(ctx, thisRef.db, actor, device.UserID); err != nil {
		return err
	}
	return thisRef.RevokeDevice(ctx, Actor{UserID: device.UserID}, device.DeviceID)
}

// DeleteGroup deletes a group, its channels moving to the top level, each
// told as a ChannelUpdated; admins only.
func (thisRef *Core) DeleteGroup(ctx context.Context, actor Actor, id string) error {
	return thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		group, err := groupByID(ctx, t, id)
		if err != nil {
			return err
		}
		rows, err := t.QueryContext(ctx, `SELECT id FROM channels WHERE group_id = ? ORDER BY id`, group.ID)
		if err != nil {
			return err
		}
		var moved []string
		for rows.Next() {
			var channelID string
			if err := rows.Scan(&channelID); err != nil {
				rows.Close()
				return err
			}
			moved = append(moved, channelID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `UPDATE channels SET group_id = NULL WHERE group_id = ?`, group.ID); err != nil {
			return err
		}
		for _, channelID := range moved {
			channel, err := channelByID(ctx, t, channelID)
			if err != nil {
				return err
			}
			if channel.Members, err = membersOf(ctx, t, channel.ID); err != nil {
				return err
			}
			if err := t.emit(ctx, channelAudience(channel), chatapi.Event{Kind: chatapi.ChannelUpdated, Channel: &channel}); err != nil {
				return err
			}
		}
		if _, err := t.ExecContext(ctx, `DELETE FROM chat_groups WHERE id = ?`, group.ID); err != nil {
			return err
		}
		return t.emit(ctx, everyone, chatapi.Event{Kind: chatapi.GroupDeleted, Group: &group})
	})
}

// GroupNamed returns the group of that name, for the command line.
func (thisRef *Core) GroupNamed(ctx context.Context, name string) (chatapi.Group, error) {
	group, err := scanGroup(thisRef.db.QueryRowContext(ctx, `SELECT id, name, description, created FROM chat_groups WHERE name = ?`, name))
	return group, notFound(err, "group "+name)
}

// RemoveMembers takes people out of a channel, each told as a MemberLeft;
// admins, or the channel's creator. Not a direct conversation's.
func (thisRef *Core) RemoveMembers(ctx context.Context, actor Actor, members chatapi.Members) error {
	return thisRef.update(ctx, func(t *tx) error {
		me, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		channel, err := channelByID(ctx, t, members.ChannelID)
		if err != nil {
			return err
		}
		if !me.Role.Admin() && channel.CreatedBy != me.ID {
			return forbidden("people are taken out of a channel by admins, or by the one who made it")
		}
		if channel.Direct {
			return invalid("a direct conversation keeps its people")
		}
		for _, id := range members.UserIDs {
			result, err := t.ExecContext(ctx, `DELETE FROM members WHERE channel_id = ? AND user_id = ?`, channel.ID, id)
			if err != nil {
				return err
			}
			if left, _ := result.RowsAffected(); left == 0 {
				continue
			}
			if channel.Members, err = membersOf(ctx, t, channel.ID); err != nil {
				return err
			}
			told := channel
			if err := t.emit(ctx, audience{channelID: channel.ID, userID: id}, chatapi.Event{Kind: chatapi.MemberLeft, Channel: &told, Member: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ChannelFiles lists the files of a channel's messages (not deleted) the
// actor sees, the newest first, before a file's ID.
func (thisRef *Core) ChannelFiles(ctx context.Context, actor Actor, query chatapi.FilesQuery) (chatapi.FilesPage, error) {
	page := chatapi.FilesPage{Files: []chatapi.ChannelFile{}}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustSee(ctx, t, actor, query.ChannelID); err != nil {
			return err
		}
		before := query.Before
		if before == "" {
			before = "\U0010FFFF" // after every ID
		}
		rows, err := t.QueryContext(ctx, `
SELECT f.id, f.name, f.content_type, f.size, f.sha256, f.uploader_id, f.created, m.id, COALESCE(m.topic_id, ''), m.seq, m.author_id
FROM message_files mf JOIN files f ON f.id = mf.file_id JOIN messages m ON m.id = mf.message_id
WHERE m.channel_id = ? AND m.deleted = 0 AND f.id < ?
ORDER BY f.id DESC LIMIT ?`, query.ChannelID, before, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var file chatapi.ChannelFile
			var created int64
			if err := rows.Scan(&file.File.ID, &file.File.Name, &file.File.ContentType, &file.File.Size, &file.File.SHA256, &file.File.UploaderID,
				&created, &file.MessageID, &file.TopicID, &file.Seq, &file.AuthorID); err != nil {
				return err
			}
			file.File.Created = fromMillis(created)
			page.Files = append(page.Files, file)
		}
		return rows.Err()
	})
	if len(page.Files) > limit {
		page.Files, page.More = page.Files[:limit], true
	}
	return page, err
}

// Directory lists the channels to browse: the public ones (not a guest's)
// and those the actor is in; every channel with query.All (admins only);
// direct conversations never. Archived ones only with query.Archived.
func (thisRef *Core) Directory(ctx context.Context, actor Actor, query chatapi.DirectoryQuery) ([]chatapi.DirectoryEntry, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, 1000)
	entries := []chatapi.DirectoryEntry{}
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		me, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		if query.All && !me.Role.Admin() {
			return forbidden("every channel is listed to admins only")
		}
		words := "%" + strings.ToLower(strings.TrimSpace(query.Query)) + "%"
		rows, err := t.QueryContext(ctx, `
SELECT `+channelColumns+`,
	(SELECT COUNT(*) FROM members m WHERE m.channel_id = channels.id),
	(SELECT COALESCE(MAX(created), 0) FROM messages WHERE channel_id = channels.id AND seq = channels.last_seq),
	EXISTS (SELECT 1 FROM members m WHERE m.channel_id = channels.id AND m.user_id = ?)
FROM channels
WHERE direct = 0 AND (archived = 0 OR ?) AND (lower(name) LIKE ? OR lower(purpose) LIKE ?)
	AND (? OR (private = 0 AND ?) OR id IN (SELECT channel_id FROM members WHERE user_id = ?))
ORDER BY name LIMIT ?`, me.ID, query.Archived, words, words, query.All, me.Role != chatapi.RoleGuest, me.ID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry chatapi.DirectoryEntry
			var last int64
			c := &entry.Channel
			var created int64
			if err := rows.Scan(&c.ID, &c.GroupID, &c.Name, &c.Purpose, &c.Private, &c.Topics, &c.Archived, &c.CreatedBy, &created, &c.LastSeq,
				&c.Direct, &c.Bridge, &c.BridgePublic, &c.NoReceipts, &entry.Members, &last, &entry.Member); err != nil {
				return err
			}
			c.Created = fromMillis(created)
			if last > 0 {
				entry.LastActive = fromMillis(last)
			}
			entries = append(entries, entry)
		}
		return rows.Err()
	})
	return entries, err
}

// UpdateOrg changes the org's name, limits or receipts; admins only.
func (thisRef *Core) UpdateOrg(ctx context.Context, actor Actor, update chatapi.OrgUpdate) (chatapi.Org, error) {
	var org chatapi.Org
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		var err error
		org, err = t.changeOrg(ctx, update)
		return err
	})
	return org, err
}

// changeOrg changes the org and tells everyone.
func (thisRef *tx) changeOrg(ctx context.Context, update chatapi.OrgUpdate) (chatapi.Org, error) {
	org, err := orgOf(ctx, thisRef)
	if err != nil {
		return org, err
	}
	if update.Name != nil {
		name := strings.TrimSpace(*update.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n\t") {
			return org, invalid("the org's name has 1 to 80 characters, on one line")
		}
		org.Name = name
	}
	for _, limit := range []*time.Duration{update.EditLimit, update.DeleteLimit} {
		if limit != nil && *limit < 0 {
			return org, invalid("a limit is 0 (none) or more")
		}
	}
	if update.EditLimit != nil {
		org.EditLimit = *update.EditLimit
	}
	if update.DeleteLimit != nil {
		org.DeleteLimit = *update.DeleteLimit
	}
	if update.NoReceipts != nil {
		org.NoReceipts = *update.NoReceipts
	}
	if _, err := thisRef.ExecContext(ctx, `UPDATE org SET name = ?, edit_limit_ms = ?, delete_limit_ms = ?, no_receipts = ? WHERE id = 1`,
		org.Name, org.EditLimit.Milliseconds(), org.DeleteLimit.Milliseconds(), org.NoReceipts); err != nil {
		return org, err
	}
	return org, thisRef.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.OrgUpdated, Org: &org})
}

// ChangeOrg changes the org, from the server's command line.
func (thisRef *Core) ChangeOrg(ctx context.Context, update chatapi.OrgUpdate) (chatapi.Org, error) {
	var org chatapi.Org
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		org, err = t.changeOrg(ctx, update)
		return err
	})
	return org, err
}

// UserNamed returns the user of that handle, for the command line.
func (thisRef *Core) UserNamed(ctx context.Context, handle string) (chatapi.User, error) {
	return userByHandle(ctx, thisRef.db, handle)
}

// Sensitive checks that actor is an admin holding a Reauthenticate grant
// good now (token): for the server's checks before a sensitive change it
// makes beyond the core (a bridge's credentials, an OAuth begun).
func (thisRef *Core) Sensitive(ctx context.Context, actor Actor, token string) error {
	if err := mustBeAdmin(ctx, thisRef.db, actor); err != nil {
		return err
	}
	return thisRef.mustReauth(actor, token)
}

// MustBeAdmin refuses an actor who is not an admin or an owner.
func (thisRef *Core) MustBeAdmin(ctx context.Context, actor Actor) error {
	return mustBeAdmin(ctx, thisRef.db, actor)
}

// CheckLoopback checks a redirect is a loopback address of the client's
// machine (RFC 8252 section 7.3), over http.
func CheckLoopback(address string) error { return loopbackRedirect(address) }
