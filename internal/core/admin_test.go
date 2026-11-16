package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// memoryBlobs is a blob store in a folder of the test's.
func memoryBlobs(t *testing.T) vfs.FS {
	t.Helper()
	blobs, err := disk.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	return blobs
}

func jsonOf(value any) ([]byte, error) { return json.Marshal(value) }

func readFile(name string) (*strings.Reader, error) {
	data, err := os.ReadFile(name)
	return strings.NewReader(string(data)), err
}

// grantFor gives actor a password and returns a Reauthenticate grant.
func grantFor(t *testing.T, o org, actor Actor, handle string) string {
	t.Helper()
	ctx := context.Background()
	if err := o.core.ResetPassword(ctx, handle, "correct horse"); err != nil {
		t.Fatal(err)
	}
	grant, err := o.core.Reauthenticate(ctx, actor, chatapi.Reauth{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(grant.Token, "cct-reauth-") || time.Until(grant.Expires) > chatapi.ReauthFor || time.Until(grant.Expires) < chatapi.ReauthFor-time.Minute {
		t.Fatalf("the grant: %+v", grant)
	}
	return grant.Token
}

// TestReauthenticate: a grant needs a password (or a passkey), the right
// one, and is good for its user on its device only; the sensitive calls
// want one, the server's own command line does not.
func TestReauthenticate(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.Reauthenticate(ctx, o.owner, chatapi.Reauth{}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a grant with no password to prove it: %v", err)
	}
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.Reauthenticate(ctx, o.owner, chatapi.Reauth{Password: "wrong horse"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a wrong password: %v", err)
	}
	grant := grantFor(t, o, o.owner, "ana")
	if err := o.core.mustReauth(o.owner, grant); err != nil {
		t.Fatal(err)
	}
	for name, actor := range map[string]Actor{"another device": {UserID: o.owner.UserID, DeviceID: "other"}, "another user": o.member} {
		if err := o.core.mustReauth(actor, grant); !errors.Is(err, chatapi.ErrReauth) {
			t.Errorf("the grant from %s: %v", name, err)
		}
	}
	if err := o.core.mustReauth(o.owner, ""); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("no grant: %v", err)
	}
	if err := o.core.mustReauth(o.owner, "cct-reauth-made-up"); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a made-up grant: %v", err)
	}
	local := must[Actor](t)(o.core.Owner(ctx))
	if err := o.core.mustReauth(local, ""); err != nil || !local.Local {
		t.Fatalf("the command line: %v", err)
	}
	if _, err := o.core.AddBot(ctx, o.owner, chatapi.NewBot{Handle: "helper"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a bot without a grant: %v", err)
	}
	if err := o.core.Sensitive(ctx, o.member, grant); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member's sensitive call: %v", err)
	}
}

// TestPeopleAndRoles: admins list and change people; owners only touch
// owners; the last owner stays; sensitive changes want a grant;
// deactivating signs every device out.
func TestPeopleAndRoles(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	grant := grantFor(t, o, o.owner, "ana")
	if _, err := o.core.People(ctx, o.member); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member listing people: %v", err)
	}
	people := must[[]chatapi.Person](t)(o.core.People(ctx, o.owner))
	if len(people) != 3 || people[0].Handle != "ana" || !people[0].Password || people[0].Devices != 1 || people[1].Password {
		t.Fatalf("people: %+v", people)
	}
	admin := chatapi.RoleAdmin
	if _, err := o.core.UpdateUser(ctx, o.member, chatapi.UserUpdate{ID: o.guest.UserID, Role: &admin}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member changing a role: %v", err)
	}
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.member.UserID, Role: &admin}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("making an admin without a grant: %v", err)
	}
	bob := must[chatapi.User](t)(o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.member.UserID, Role: &admin, Reauth: grant}))
	if bob.Role != chatapi.RoleAdmin {
		t.Fatalf("bob: %+v", bob)
	}
	// Bob, an admin now, may not touch the owner, nor make one.
	owner := chatapi.RoleOwner
	name := "Ana I."
	if _, err := o.core.UpdateUser(ctx, o.member, chatapi.UserUpdate{ID: o.owner.UserID, Name: &name}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("an admin changing an owner: %v", err)
	}
	if _, err := o.core.UpdateUser(ctx, o.member, chatapi.UserUpdate{ID: o.guest.UserID, Role: &owner}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("an admin making an owner: %v", err)
	}
	// A member's role and name change without a grant.
	member, cyName := chatapi.RoleMember, "Cy Young"
	cy := must[chatapi.User](t)(o.core.UpdateUser(ctx, o.member, chatapi.UserUpdate{ID: o.guest.UserID, Role: &member, Name: &cyName}))
	if cy.Role != chatapi.RoleMember || cy.Name != "Cy Young" {
		t.Fatalf("cy: %+v", cy)
	}
	// The last owner stays one; a second owner lets the first go.
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.owner.UserID, Role: &admin, Reauth: grant}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("the last owner demoted: %v", err)
	}
	yes := true
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.owner.UserID, Deactivated: &yes, Reauth: grant}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("deactivating oneself: %v", err)
	}
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.member.UserID, Role: &owner, Reauth: grant}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.member.UserID, Deactivated: &yes}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("deactivating an owner without a grant: %v", err)
	}
	// Deactivating cy (a member) needs no grant, and signs her out.
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.guest.UserID, Deactivated: &yes}); err != nil {
		t.Fatal(err)
	}
	if devices := must[[]chatapi.Device](t)(o.core.UserDevices(ctx, o.owner, o.guest.UserID)); len(devices) != 0 {
		t.Fatalf("cy's devices after: %+v", devices)
	}
	// Contacts are their bridges'.
	if err := o.core.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `INSERT INTO users (id, handle, name, role, created) VALUES ('c1', 'fake.x', 'X', 'contact', 0)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: "c1", Role: &member}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a contact's role: %v", err)
	}
	if people := must[[]chatapi.Person](t)(o.core.People(ctx, o.owner)); slices.ContainsFunc(people, func(p chatapi.Person) bool { return p.Role == chatapi.RoleContact }) {
		t.Fatal("contacts listed as people")
	}
}

// TestBotsTokensAndPasswords: bots are added and given tokens with a
// grant, people are not given tokens; passwords are set with a grant, an
// admin's by owners only, not a bot's; someone's devices listed and revoked.
func TestBotsTokensAndPasswords(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	grant := grantFor(t, o, o.owner, "ana")
	added := must[chatapi.BotAdded](t)(o.core.AddBot(ctx, o.owner, chatapi.NewBot{Handle: "helper", Name: "Helper", Reauth: grant}))
	if added.User.Role != chatapi.RoleBot || !strings.HasPrefix(added.Token, TokenPrefix) {
		t.Fatalf("the bot: %+v", added.User)
	}
	if _, err := o.core.Authenticate(ctx, added.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.IssueTokenFor(ctx, o.owner, chatapi.TokenIssue{UserID: o.member.UserID, Device: "x", Reauth: grant}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a person's token from a client: %v", err)
	}
	if _, err := o.core.IssueTokenFor(ctx, o.owner, chatapi.TokenIssue{UserID: added.User.ID, Device: "ci"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a bot's token without a grant: %v", err)
	}
	if _, err := o.core.IssueTokenFor(ctx, o.member, chatapi.TokenIssue{UserID: added.User.ID, Device: "ci", Reauth: grant}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member issuing a token: %v", err)
	}
	token := must[string](t)(o.core.IssueTokenFor(ctx, o.owner, chatapi.TokenIssue{UserID: added.User.ID, Device: "ci", Reauth: grant}))
	ci := must[Actor](t)(o.core.Authenticate(ctx, token))
	devices := must[[]chatapi.Device](t)(o.core.UserDevices(ctx, o.owner, added.User.ID))
	if len(devices) != 2 || devices[0].Name != "ci" {
		t.Fatalf("the bot's devices: %+v", devices)
	}
	if _, err := o.core.UserDevices(ctx, o.member, added.User.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member listing devices: %v", err)
	}
	if err := o.core.RevokeUserDevice(ctx, o.member, chatapi.UserDevice{UserID: added.User.ID, DeviceID: ci.DeviceID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member revoking a device: %v", err)
	}
	if err := o.core.RevokeUserDevice(ctx, o.owner, chatapi.UserDevice{UserID: added.User.ID, DeviceID: ci.DeviceID}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.Authenticate(ctx, token); !errors.Is(err, ErrBadToken) {
		t.Fatalf("a revoked device's token: %v", err)
	}

	if err := o.core.SetUserPassword(ctx, o.owner, chatapi.UserPassword{UserID: o.member.UserID, New: "bob's password"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a password set without a grant: %v", err)
	}
	if err := o.core.SetUserPassword(ctx, o.owner, chatapi.UserPassword{UserID: o.member.UserID, New: "bob's password", Reauth: grant}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "bob", Password: "bob's password"}); err != nil {
		t.Fatalf("bob signing in with the password set: %v", err)
	}
	if err := o.core.SetUserPassword(ctx, o.owner, chatapi.UserPassword{UserID: added.User.ID, New: "a bot's password", Reauth: grant}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a bot's password: %v", err)
	}
	// An admin sets a member's password, not another admin's.
	admin := chatapi.RoleAdmin
	must[chatapi.User](t)(o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.member.UserID, Role: &admin, Reauth: grant}))
	bobGrant := must[chatapi.ReauthGrant](t)(o.core.Reauthenticate(ctx, o.member, chatapi.Reauth{Password: "bob's password"})).Token
	if err := o.core.SetUserPassword(ctx, o.member, chatapi.UserPassword{UserID: o.guest.UserID, New: "cy's password", Reauth: bobGrant}); err != nil {
		t.Fatal(err)
	}
	carl := must[chatapi.User](t)(o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.guest.UserID, Role: &admin, Reauth: grant}))
	if err := o.core.SetUserPassword(ctx, o.member, chatapi.UserPassword{UserID: carl.ID, New: "another one", Reauth: bobGrant}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("an admin setting another admin's password: %v", err)
	}
	if err := o.core.SetUserPassword(ctx, o.member, chatapi.UserPassword{UserID: o.owner.UserID, New: "another one", Reauth: bobGrant}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("an admin setting an owner's password: %v", err)
	}
}

// TestInvites: made by admins (an admin's with a grant), listed, redeemed
// without a token for an account signed in at once, spent, revoked,
// expired; a refused code is ErrSignIn whatever the reason.
func TestInvites(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.CreateInvite(ctx, o.member, chatapi.NewInvite{}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member's invite: %v", err)
	}
	if _, err := o.core.CreateInvite(ctx, o.owner, chatapi.NewInvite{Role: chatapi.RoleAdmin}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("an admin's invite without a grant: %v", err)
	}
	for name, invite := range map[string]chatapi.NewInvite{
		"an owner's":         {Role: chatapi.RoleOwner},
		"a handle taken":     {Handle: "bob"},
		"a handle, two uses": {Handle: "dee", Uses: 2},
		"too long":           {Expires: 31 * 24 * time.Hour},
		"too many uses":      {Uses: chatapi.InviteMaxUses + 1},
	} {
		if _, err := o.core.CreateInvite(ctx, o.owner, invite); !errors.Is(err, chatapi.ErrInvalid) {
			t.Errorf("%s invite: %v", name, err)
		}
	}
	one := must[chatapi.InviteCreated](t)(o.core.CreateInvite(ctx, o.owner, chatapi.NewInvite{Handle: "dee", Name: "Dee"}))
	if !strings.HasPrefix(one.Code, chatapi.InvitePrefix) || len(one.Code) != len(chatapi.InvitePrefix)+26 || one.Invite.Role != chatapi.RoleMember ||
		one.Invite.Uses != 1 || !one.Invite.Expires.Equal(o.clock.Add(chatapi.InviteFor)) {
		t.Fatalf("the invite: %+v", one.Invite)
	}
	var stored []byte
	if err := o.core.db.QueryRowContext(ctx, `SELECT code_hash FROM invites WHERE id = ?`, one.Invite.ID).Scan(&stored); err != nil || strings.Contains(string(stored), one.Code[8:]) {
		t.Fatalf("the code kept: %v", err)
	}
	if _, err := o.core.RedeemInvite(ctx, chatapi.Redeem{Code: one.Code, Password: "short"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a short password: %v", err)
	}
	if _, err := o.core.RedeemInvite(ctx, chatapi.Redeem{Code: chatapi.InvitePrefix + "wrong", Password: "dee's password"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong code: %v", err)
	}
	// Typed in capitals, its prefix left out: the same code.
	typed := strings.ToUpper(strings.TrimPrefix(one.Code, chatapi.InvitePrefix))
	signedIn := must[chatapi.SignedIn](t)(o.core.RedeemInvite(ctx, chatapi.Redeem{Code: " " + typed + " ", Handle: "ignored", Password: "dee's password", Device: "phone"}))
	if signedIn.User.Handle != "dee" || signedIn.User.Name != "Dee" || signedIn.User.Role != chatapi.RoleMember {
		t.Fatalf("dee: %+v", signedIn.User)
	}
	if _, err := o.core.Authenticate(ctx, signedIn.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "dee", Password: "dee's password"}); err != nil {
		t.Fatalf("dee signing in with her password: %v", err)
	}
	if _, err := o.core.RedeemInvite(ctx, chatapi.Redeem{Code: one.Code, Handle: "eve", Password: "eve's password"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a spent code: %v", err)
	}
	people := must[[]chatapi.Person](t)(o.core.People(ctx, o.owner))
	if i := slices.IndexFunc(people, func(p chatapi.Person) bool { return p.Handle == "dee" }); i < 0 || people[i].InvitedBy != o.owner.UserID {
		t.Fatalf("dee among people: %+v", people)
	}

	// Two uses, a handle each person picks; an admin's with a grant.
	grant := grantFor(t, o, o.owner, "ana")
	many := must[chatapi.InviteCreated](t)(o.core.CreateInvite(ctx, o.owner, chatapi.NewInvite{Role: chatapi.RoleAdmin, Uses: 2, Expires: time.Hour, Reauth: grant}))
	if _, err := o.core.RedeemInvite(ctx, chatapi.Redeem{Code: many.Code, Handle: "bob", Password: "a password"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a handle taken: %v", err)
	}
	if user := must[chatapi.SignedIn](t)(o.core.RedeemInvite(ctx, chatapi.Redeem{Code: many.Code, Handle: "fay", Password: "a password"})).User; user.Role != chatapi.RoleAdmin {
		t.Fatalf("fay: %+v", user)
	}
	// Expired: an hour on.
	*o.clock = o.clock.Add(time.Hour + time.Second)
	if _, err := o.core.RedeemInvite(ctx, chatapi.Redeem{Code: many.Code, Handle: "gus", Password: "a password"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("an expired code: %v", err)
	}
	third := must[chatapi.InviteCreated](t)(o.core.CreateInvite(ctx, o.owner, chatapi.NewInvite{Role: chatapi.RoleGuest}))
	if err := o.core.RevokeInvite(ctx, o.member, third.Invite.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member revoking: %v", err)
	}
	if err := o.core.RevokeInvite(ctx, o.owner, third.Invite.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := o.core.RedeemInvite(ctx, chatapi.Redeem{Code: third.Code, Handle: "hal", Password: "a password"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a revoked code: %v", err)
	}
	invites := must[[]chatapi.Invite](t)(o.core.Invites(ctx, o.owner))
	if len(invites) != 3 || invites[0].ID != third.Invite.ID || !invites[0].Revoked || invites[1].Used != 1 || invites[1].Open(*o.clock) || invites[2].Used != 1 {
		t.Fatalf("invites: %+v", invites)
	}
	if _, err := o.core.Invites(ctx, o.member); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member listing invites: %v", err)
	}
}

// TestGroupsChannelsAndTheOrg: a group deleted moves its channels to the
// top; members taken out by admins or the channel's maker; a channel's
// files; the directory; the org's settings, each told.
func TestGroupsChannelsAndTheOrg(t *testing.T) {
	o := newOrgWith(t, Options{Blobs: memoryBlobs(t)})
	ctx := context.Background()
	group := must[chatapi.Group](t)(o.core.CreateGroup(ctx, o.owner, chatapi.NewGroup{Name: "Eng"}))
	inGroup := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "backend", GroupID: group.ID, Purpose: "APIs"}))
	if err := o.core.DeleteGroup(ctx, o.member, group.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member deleting a group: %v", err)
	}
	must[struct{}](t)(struct{}{}, o.core.DeleteGroup(ctx, o.owner, group.ID))
	snapshot := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner))
	if len(snapshot.Groups) != 0 || snapshot.Channels[0].GroupID != "" {
		t.Fatalf("after: %+v %+v", snapshot.Groups, snapshot.Channels)
	}
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, 0, 100))
	if last := events[len(events)-1]; last.Kind != chatapi.GroupDeleted || last.Group.ID != group.ID {
		t.Fatalf("the last event: %+v", last)
	}

	bobs := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.member, chatapi.NewChannel{Name: "bobs"}))
	must[struct{}](t)(struct{}{}, o.core.AddMembers(ctx, o.member, chatapi.Members{ChannelID: bobs.ID, UserIDs: []string{o.owner.UserID, o.guest.UserID}}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, inGroup.ID))
	if err := o.core.RemoveMembers(ctx, o.guest, chatapi.Members{ChannelID: bobs.ID, UserIDs: []string{o.owner.UserID}}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a guest taking someone out: %v", err)
	}
	if err := o.core.RemoveMembers(ctx, o.member, chatapi.Members{ChannelID: inGroup.ID, UserIDs: []string{o.owner.UserID}}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member taking the maker out of the maker's channel: %v", err)
	}
	must[struct{}](t)(struct{}{}, o.core.RemoveMembers(ctx, o.member, chatapi.Members{ChannelID: bobs.ID, UserIDs: []string{o.guest.UserID}}))
	must[struct{}](t)(struct{}{}, o.core.RemoveMembers(ctx, o.owner, chatapi.Members{ChannelID: inGroup.ID, UserIDs: []string{o.member.UserID}}))
	if members := must[[]string](t)(membersOf(ctx, o.core.db, bobs.ID)); len(members) != 2 || slices.Contains(members, o.guest.UserID) {
		t.Fatalf("bobs' members: %v", members)
	}
	cyEvents := must[[]chatapi.Event](t)(o.core.Events(ctx, o.guest, 0, 100))
	if last := cyEvents[len(cyEvents)-1]; last.Kind != chatapi.MemberLeft || last.Member != o.guest.UserID {
		t.Fatalf("cy told: %+v", last)
	}
	dm := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, o.owner, []string{o.member.UserID}))
	if err := o.core.RemoveMembers(ctx, o.owner, chatapi.Members{ChannelID: dm.ID, UserIDs: []string{o.member.UserID}}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("taking someone out of a direct conversation: %v", err)
	}

	// Files: the newest first, a page at a time; a deleted message's not.
	var files []chatapi.File
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		file := must[chatapi.File](t)(o.core.Upload(ctx, o.member, chatapi.NewFile{ChannelID: bobs.ID, Name: name}, strings.NewReader(name)))
		files = append(files, file)
		must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: bobs.ID, Text: name, ClientMsgID: name, Files: []string{file.ID}}))
	}
	page := must[chatapi.FilesPage](t)(o.core.ChannelFiles(ctx, o.owner, chatapi.FilesQuery{ChannelID: bobs.ID, Limit: 2}))
	if len(page.Files) != 2 || !page.More || page.Files[0].File.Name != "c.txt" || page.Files[0].AuthorID != o.member.UserID || page.Files[0].MessageID == "" {
		t.Fatalf("the first page: %+v", page)
	}
	page = must[chatapi.FilesPage](t)(o.core.ChannelFiles(ctx, o.owner, chatapi.FilesQuery{ChannelID: bobs.ID, Before: page.Files[1].File.ID}))
	if len(page.Files) != 1 || page.More || page.Files[0].File.Name != "a.txt" {
		t.Fatalf("the second page: %+v", page)
	}
	if _, err := o.core.ChannelFiles(ctx, o.guest, chatapi.FilesQuery{ChannelID: bobs.ID}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("a guest out of the channel listing its files: %v", err)
	}

	// The directory: the public channels and one's own; every one for admins.
	secret := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "secret", Private: true}))
	names := func(entries []chatapi.DirectoryEntry) (list []string) {
		for _, entry := range entries {
			list = append(list, entry.Channel.Name)
		}
		return list
	}
	bobsView := must[[]chatapi.DirectoryEntry](t)(o.core.Directory(ctx, o.member, chatapi.DirectoryQuery{}))
	if got := names(bobsView); !slices.Equal(got, []string{"backend", "bobs"}) {
		t.Fatalf("bob's directory: %v", got)
	}
	if bobsView[1].Members != 2 || !bobsView[1].Member || bobsView[1].LastActive.IsZero() || bobsView[0].Member {
		t.Fatalf("bob's entries: %+v", bobsView)
	}
	if got := names(must[[]chatapi.DirectoryEntry](t)(o.core.Directory(ctx, o.member, chatapi.DirectoryQuery{Query: "API"}))); !slices.Equal(got, []string{"backend"}) {
		t.Fatalf("bob's search: %v", got)
	}
	if got := names(must[[]chatapi.DirectoryEntry](t)(o.core.Directory(ctx, o.owner, chatapi.DirectoryQuery{All: true}))); !slices.Contains(got, secret.Name) || slices.Contains(got, dm.Name) {
		t.Fatalf("every channel: %v", got)
	}
	if _, err := o.core.Directory(ctx, o.member, chatapi.DirectoryQuery{All: true}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("every channel for a member: %v", err)
	}
	if got := names(must[[]chatapi.DirectoryEntry](t)(o.core.Directory(ctx, o.guest, chatapi.DirectoryQuery{}))); len(got) != 0 {
		t.Fatalf("cy's directory (in nothing now): %v", got)
	}

	// The org.
	newName, limit, off := "Acme Corp", 15*time.Minute, true
	if _, err := o.core.UpdateOrg(ctx, o.member, chatapi.OrgUpdate{Name: &newName}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member renaming the org: %v", err)
	}
	empty, negative := " ", -time.Second
	for _, bad := range []chatapi.OrgUpdate{{Name: &empty}, {EditLimit: &negative}} {
		if _, err := o.core.UpdateOrg(ctx, o.owner, bad); !errors.Is(err, chatapi.ErrInvalid) {
			t.Fatalf("an update %+v: %v", bad, err)
		}
	}
	org := must[chatapi.Org](t)(o.core.UpdateOrg(ctx, o.owner, chatapi.OrgUpdate{Name: &newName, EditLimit: &limit, NoReceipts: &off}))
	if org.Name != "Acme Corp" || org.EditLimit != limit || org.DeleteLimit != 0 || !org.NoReceipts {
		t.Fatalf("the org: %+v", org)
	}
	cyEvents = must[[]chatapi.Event](t)(o.core.Events(ctx, o.guest, 0, 100))
	if last := cyEvents[len(cyEvents)-1]; last.Kind != chatapi.OrgUpdated || last.Org.Name != "Acme Corp" {
		t.Fatalf("a guest told the org: %+v", last)
	}
	must[struct{}](t)(struct{}{}, o.core.SetLimits(ctx, time.Minute, time.Hour))
	if org := must[chatapi.Org](t)(o.core.Org(ctx)); org.EditLimit != time.Minute || org.DeleteLimit != time.Hour || org.Name != "Acme Corp" {
		t.Fatalf("the org after SetLimits: %+v", org)
	}
}

// TestBridgeAdmin: a bridge as admins see it (its credentials' keys, never
// their values), changed, paused, retried, its status, removed; told to
// admins only.
func TestBridgeAdmin(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	social := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "social"}))
	other := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "other"}))
	account := must[BridgeAccount](t)(o.core.AddBridge(ctx, o.owner, NewBridge{ChannelID: social.ID, Connector: "bridge-fake",
		Settings: map[string]string{"folder": "x"}, Credentials: map[string]string{"token": "s3cret", "id": "me"}}))
	if _, err := o.core.Bridges(ctx, o.member); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member listing bridges: %v", err)
	}
	bridges := must[[]chatapi.Bridge](t)(o.core.Bridges(ctx, o.owner))
	if len(bridges) != 1 || !slices.Equal(bridges[0].Credentials, []string{"id", "token"}) || bridges[0].State != chatapi.BridgeWorking ||
		bridges[0].Settings["folder"] != "x" {
		t.Fatalf("bridges: %+v", bridges)
	}
	// Told to the admins (ana), not to the members (bob, in #social).
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, social.ID))
	toldBridge := func(actor Actor) *chatapi.Event {
		events := must[[]chatapi.Event](t)(o.core.Events(ctx, actor, 0, 1000))
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].Bridge != nil {
				if strings.Contains(string(must[[]byte](t)(jsonOf(events[i]))), "s3cret") {
					t.Fatal("an event carries a credential")
				}
				return &events[i]
			}
		}
		return nil
	}
	if event := toldBridge(o.owner); event == nil || event.Kind != chatapi.BridgeChanged {
		t.Fatalf("ana told: %+v", event)
	}
	if event := toldBridge(o.member); event != nil {
		t.Fatalf("bob told a bridge: %+v", event)
	}

	// Its status, from the host's errors.
	for i := 1; i <= chatapi.BridgeFailingAfter; i++ {
		must[struct{}](t)(struct{}{}, o.core.SetBridgeError(ctx, account.ID, "401 Unauthorized"))
		bridge := must[chatapi.Bridge](t)(o.core.Bridge(ctx, o.owner, account.ID))
		want := chatapi.BridgeRetrying
		if i == chatapi.BridgeFailingAfter {
			want = chatapi.BridgeFailing
		}
		if bridge.State != want || bridge.Failures != i || bridge.LastError != "401 Unauthorized" {
			t.Fatalf("after %d failures: %+v", i, bridge)
		}
	}

	// Changed: settings and credentials replaced whole, the default, the
	// channel; started again (Updated), its failures forgotten.
	public := true
	*o.clock = o.clock.Add(time.Minute)
	if _, err := o.core.UpdateBridge(ctx, o.member, BridgeChange{ID: account.ID, PublicDefault: &public}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member changing a bridge: %v", err)
	}
	bridge := must[chatapi.Bridge](t)(o.core.UpdateBridge(ctx, o.owner, BridgeChange{ID: account.ID, Settings: map[string]string{"folder": "y"},
		Credentials: map[string]string{"token": "new"}, PublicDefault: &public, ChannelID: &other.ID}))
	if bridge.Settings["folder"] != "y" || !slices.Equal(bridge.Credentials, []string{"token"}) || !bridge.PublicDefault || bridge.ChannelID != other.ID ||
		bridge.State != chatapi.BridgeWorking || !bridge.Updated.Equal(*o.clock) {
		t.Fatalf("changed: %+v", bridge)
	}
	if kept := must[[]BridgeAccount](t)(o.core.BridgeAccounts(ctx))[0]; kept.Credentials["token"] != "new" {
		t.Fatalf("the credentials kept: %d keys", len(kept.Credentials))
	}
	channels := map[string]chatapi.Channel{}
	for _, c := range must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner)).Channels {
		channels[c.Name] = c
	}
	if channels["social"].Bridge != "" || channels["other"].Bridge != "bridge-fake" || !channels["other"].BridgePublic {
		t.Fatalf("the channels after the move: %+v", channels)
	}
	if _, err := o.core.UpdateBridge(ctx, o.owner, BridgeChange{ID: account.ID, ChannelID: &social.ID}); err != nil {
		t.Fatal(err)
	}

	// A send that failed for good, retried; paused and resumed.
	sent := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: social.ID, TopicTitle: "News", Text: "hello", ClientMsgID: "1", Public: &public}))
	job, found, err := o.core.NextOutbound(ctx, account.ID)
	if err != nil || !found {
		t.Fatalf("the send %s: %v", sent.ID, err)
	}
	must[struct{}](t)(struct{}{}, o.core.OutboundFailed(ctx, job.ID, "refused", *o.clock, true))
	if bridge := must[chatapi.Bridge](t)(o.core.Bridge(ctx, o.owner, account.ID)); bridge.Failed != 1 || bridge.Queued != 0 || bridge.State != chatapi.BridgeFailing {
		t.Fatalf("a send failed: %+v", bridge)
	}
	if _, err := o.core.RetryBridge(ctx, o.member, account.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member retrying: %v", err)
	}
	if bridge := must[chatapi.Bridge](t)(o.core.RetryBridge(ctx, o.owner, account.ID)); bridge.Failed != 0 || bridge.Queued != 1 || bridge.State != chatapi.BridgeWorking {
		t.Fatalf("retried: %+v", bridge)
	}
	if bridge := must[chatapi.Bridge](t)(o.core.PauseBridge(ctx, o.owner, account.ID, true)); bridge.State != chatapi.BridgePaused {
		t.Fatalf("paused: %+v", bridge)
	}
	if !must[[]BridgeAccount](t)(o.core.BridgeAccounts(ctx))[0].Paused {
		t.Fatal("the host is not told it is paused")
	}
	if bridge := must[chatapi.Bridge](t)(o.core.PauseBridge(ctx, o.owner, account.ID, false)); bridge.State != chatapi.BridgeWorking {
		t.Fatalf("resumed: %+v", bridge)
	}

	// Removed: the channel stays, unbridged, with its history; the queue
	// dropped; told to admins.
	if err := o.core.RemoveBridge(ctx, o.member, account.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member removing a bridge: %v", err)
	}
	must[struct{}](t)(struct{}{}, o.core.RemoveBridge(ctx, o.owner, account.ID))
	if bridges := must[[]chatapi.Bridge](t)(o.core.Bridges(ctx, o.owner)); len(bridges) != 0 {
		t.Fatalf("bridges after: %+v", bridges)
	}
	if page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID})); len(page.Messages) != 1 {
		t.Fatalf("the history after: %+v", page.Messages)
	}
	var queued int
	o.core.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbound`).Scan(&queued)
	if queued != 0 {
		t.Fatalf("%d sends left queued", queued)
	}
	if event := toldBridge(o.owner); event == nil || event.Kind != chatapi.BridgeRemoved || event.Bridge.ID != account.ID {
		t.Fatalf("ana told: %+v", event)
	}
	if err := o.core.RemoveBridge(ctx, o.owner, account.ID); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("removed twice: %v", err)
	}
	// Bridged again, it starts afresh.
	must[BridgeAccount](t)(o.core.AddBridge(ctx, o.owner, NewBridge{ChannelID: social.ID, Connector: "bridge-fake"}))

	// An authorization's credentials: for the admin who got them, for the
	// connector, once.
	ref := must[chatapi.BridgeAuthorized](t)(o.core.KeepAuthorized(o.owner, "bridge-mastodon", map[string]string{"token": "t"}))
	if _, err := o.core.TakeAuthorized(o.member, "bridge-mastodon", ref.Ref); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("another's reference: %v", err)
	}
	if _, err := o.core.PeekAuthorized(o.owner, "bridge-mastodon", ref.Ref); err != nil {
		t.Fatal(err)
	}
	if credentials := must[map[string]string](t)(o.core.TakeAuthorized(o.owner, "bridge-mastodon", ref.Ref)); credentials["token"] != "t" {
		t.Fatalf("the credentials: %d", len(credentials))
	}
	if _, err := o.core.TakeAuthorized(o.owner, "bridge-mastodon", ref.Ref); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a reference taken twice: %v", err)
	}
}

// TestBridgeCredentialsSealed: the bridges' credentials are kept sealed
// under the secrets key; those kept plain before are sealed at the next
// Open; a sealed value opens under its key and its bridge only.
func TestBridgeCredentialsSealed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "server.db")
	open := func(key string) (*Core, error) {
		var secret []byte
		if key != "" {
			secret = []byte(key)
		}
		return Open(path, Options{Passwords: cheapPasswords, SecretsKey: secret})
	}
	stored := func(c *Core, id string) string {
		t.Helper()
		var credentials string
		if err := c.db.QueryRowContext(ctx, `SELECT credentials FROM bridge_accounts WHERE id = ?`, id).Scan(&credentials); err != nil {
			t.Fatal(err)
		}
		return credentials
	}

	// Before: plain JSON, as up to schema 14.
	c := must[*Core](t)(open(""))
	must[chatapi.User](t)(func() (chatapi.User, error) {
		u, _, err := c.Init(ctx, "Acme", NewUser{Handle: "ana"}, "laptop")
		return u, err
	}())
	owner := must[Actor](t)(c.Owner(ctx))
	one := must[chatapi.Channel](t)(c.CreateChannel(ctx, owner, chatapi.NewChannel{Name: "one"}))
	two := must[chatapi.Channel](t)(c.CreateChannel(ctx, owner, chatapi.NewChannel{Name: "two"}))
	first := must[BridgeAccount](t)(c.AddBridge(ctx, owner, NewBridge{ChannelID: one.ID, Connector: "bridge-fake", Credentials: map[string]string{"password": "hunter22"}}))
	second := must[BridgeAccount](t)(c.AddBridge(ctx, owner, NewBridge{ChannelID: two.ID, Connector: "bridge-fake", Credentials: map[string]string{"password": "other"}}))
	if plain := stored(c, first.ID); !strings.Contains(plain, "hunter22") {
		t.Fatalf("kept plain before: %d bytes", len(plain))
	}
	c.Close()

	// Opened with a key: sealed, and read back as they were.
	const key = "0123456789abcdef0123456789abcdef"
	c = must[*Core](t)(open(key))
	sealed := stored(c, first.ID)
	if !strings.HasPrefix(sealed, sealedPrefix) || strings.Contains(sealed, "hunter22") {
		t.Fatal("not sealed at Open")
	}
	accounts := must[[]BridgeAccount](t)(c.BridgeAccounts(ctx))
	if accounts[0].Credentials["password"] != "hunter22" || accounts[1].Credentials["password"] != "other" {
		t.Fatal("the credentials did not open")
	}
	// One added now is sealed at once; an update too.
	if _, err := c.UpdateBridge(ctx, owner, BridgeChange{ID: second.ID, Credentials: map[string]string{"password": "changed"}}); err != nil {
		t.Fatal(err)
	}
	if again := stored(c, second.ID); !strings.HasPrefix(again, sealedPrefix) || strings.Contains(again, "changed") {
		t.Fatal("an update kept plain")
	}
	// A sealed value moved to another bridge's row does not open.
	if _, err := c.db.ExecContext(ctx, `UPDATE bridge_accounts SET credentials = ? WHERE id = ?`, sealed, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BridgeAccounts(ctx); err == nil {
		t.Fatal("a sealed value opened in another bridge's row")
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE bridge_accounts SET credentials = ? WHERE id = ?`, c.sealCredentials(second.ID, map[string]string{"password": "other"}), second.ID); err != nil {
		t.Fatal(err)
	}
	c.Close()

	// Under another key nothing opens; without one, the server says so.
	c = must[*Core](t)(open("another key, sixteen bytes at least"))
	if _, err := c.BridgeAccounts(ctx); err == nil {
		t.Fatal("the credentials opened under another key")
	}
	c.Close()
	c = must[*Core](t)(open(""))
	if _, err := c.BridgeAccounts(ctx); err == nil {
		t.Fatal("sealed credentials read without a key")
	}
	c.Close()
}

// TestImportFromAClient: an export uploaded by an owner with a grant (an
// admin's refused), previewed without importing, run once by its ID.
func TestImportFromAClient(t *testing.T) {
	o := newOrgWith(t, Options{Blobs: memoryBlobs(t)})
	ctx := context.Background()
	export := zipOf(t, slackExport(t))
	upload := func(actor Actor, start chatapi.ImportStart) (chatapi.ImportPreview, error) {
		return o.core.Import(ctx, actor, start, must[*strings.Reader](t)(readFile(export)))
	}
	grant := grantFor(t, o, o.owner, "ana")
	if _, err := upload(o.member, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "export.zip"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member's import: %v", err)
	}
	admin := chatapi.RoleAdmin
	must[chatapi.User](t)(o.core.UpdateUser(ctx, o.owner, chatapi.UserUpdate{ID: o.member.UserID, Role: &admin, Reauth: grant}))
	if _, err := upload(o.member, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "export.zip"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("an admin's import (owners only): %v", err)
	}
	if _, err := upload(o.owner, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "export.zip"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("an import without a grant: %v", err)
	}
	for _, bad := range []chatapi.ImportStart{{Kind: "discord", Name: "x.zip"}, {Kind: chatapi.ImportSlack, Name: "x.tar.gz"}, {Kind: chatapi.ImportSlack}} {
		bad.Reauth = grant
		if _, err := upload(o.owner, bad); !errors.Is(err, chatapi.ErrInvalid) {
			t.Errorf("an import %+v: %v", bad, err)
		}
	}
	// Not a Slack export at all: refused, nothing kept.
	if _, err := o.core.Import(ctx, o.owner, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "x.zip", Reauth: grant}, strings.NewReader("not a zip")); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("not a zip: %v", err)
	}
	preview := must[chatapi.ImportPreview](t)(upload(o.owner, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "../../export.zip", Reauth: grant}))
	if preview.Name != "export.zip" || preview.Users != 4 || preview.NewUsers != 3 || preview.Channels != 1 || preview.NewChannels != 1 || preview.Messages != 2 || preview.ID == "" {
		t.Fatalf("the preview: %+v", preview)
	}
	if _, err := o.core.ChannelNamed(ctx, "engineering"); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("the preview imported: %v", err)
	}
	if _, err := o.core.RunImport(ctx, o.owner, chatapi.ImportRun{ID: preview.ID}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a run without a grant: %v", err)
	}
	imported := must[chatapi.Imported](t)(o.core.RunImport(ctx, o.owner, chatapi.ImportRun{ID: preview.ID, Reauth: grant}))
	if imported.Users != 3 || imported.Channels != 1 || imported.Messages != 2 {
		t.Fatalf("imported: %+v", imported)
	}
	if _, err := o.core.RunImport(ctx, o.owner, chatapi.ImportRun{ID: preview.ID, Reauth: grant}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("run twice: %v", err)
	}
}
