package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	password "goframework.io/auth-password"
	client "goframework.io/app-plugin/client"
)

var cheapPasswords = password.Policy{Memory: 1024, Passes: 1, Lanes: 1}

// fakeBridges is a bridges' host of one connector, bridge-fake, whose
// tests answer what they were opened with.
type fakeBridges struct {
	lock      sync.Mutex
	refreshes int
	tested    []bridgeapi.Open
}

func (thisRef *fakeBridges) Connectors(context.Context) []chatapi.Connector {
	return []chatapi.Connector{{Name: "bridge-fake", Platform: "Fake", Fields: []chatapi.ConnectorField{{Key: "folder", Label: "Folder", Kind: chatapi.FieldText}}},
		{Name: "bridge-mastodon", Platform: "Mastodon", OAuth: true}}
}

func (thisRef *fakeBridges) Test(_ context.Context, connector string, open bridgeapi.Open) (chatapi.BridgeTested, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.tested = append(thisRef.tested, open)
	return chatapi.BridgeTested{Platform: connector, Events: len(open.Credentials)}, nil
}

func (thisRef *fakeBridges) Refresh() {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.refreshes++
}

// fakeAuthorizers authorize at no platform: Finish gives a token.
type fakeAuthorizers struct {
	lock  sync.Mutex
	begun map[string]string // state → user
}

func (thisRef *fakeAuthorizers) Begin(_ context.Context, userID, connector string, _ map[string]string, redirect string) (chatapi.SignInWithStart, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.begun["state-1"] = userID
	return chatapi.SignInWithStart{URL: "https://social.example/oauth/authorize?redirect_uri=" + url.QueryEscape(redirect), State: "state-1"}, nil
}

func (thisRef *fakeAuthorizers) Finish(_ context.Context, userID, state string, query url.Values) (string, map[string]string, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.begun[state] != userID || query.Get("code") == "" {
		return "", nil, chatapi.ErrInvalid
	}
	delete(thisRef.begun, state)
	return "bridge-mastodon", map[string]string{"token": "from-oauth"}, nil
}

// TestAdminOverTheProtocol: every admin call refuses a member, the
// sensitive ones want a Reauthenticate grant; invites are redeemed without
// a token; bridges are managed with their credentials write-only.
func TestAdminOverTheProtocol(t *testing.T) {
	bridges := &fakeBridges{}
	authorizers := &fakeAuthorizers{begun: map[string]string{}}
	var auditLock sync.Mutex
	var audited []string
	address, ownerToken, memberToken, c := serveWith(t, core.Options{Passwords: cheapPasswords},
		Options{Bridges: bridges, Authorize: authorizers, Info: chatapi.ServerInfo{Version: "test", MaxFileMiB: 50, MCP: "off"},
			Audit: func(format string, args ...any) {
				auditLock.Lock()
				defer auditLock.Unlock()
				audited = append(audited, fmt.Sprintf(format, args...))
			}})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	owner, _, err := connect(t, address, ownerToken, make(chan chatapi.Event, 256))
	if err != nil {
		t.Fatal(err)
	}
	member, memberConnection, err := connect(t, address, memberToken, make(chan chatapi.Event, 256))
	if err != nil {
		t.Fatal(err)
	}
	general, err := owner.CreateChannel(ctx, chatapi.NewChannel{Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := member.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bob := snapshot.Me

	// A member may make no admin call.
	forbidden := map[string]func() error{
		"People":          func() error { _, err := member.People(ctx); return err },
		"UpdateUser":      func() error { _, err := member.UpdateUser(ctx, chatapi.UserUpdate{ID: bob.ID}); return err },
		"AddBot":          func() error { _, err := member.AddBot(ctx, chatapi.NewBot{Handle: "x"}); return err },
		"IssueToken":      func() error { _, err := member.IssueToken(ctx, chatapi.TokenIssue{UserID: bob.ID}); return err },
		"SetUserPassword": func() error { return member.SetUserPassword(ctx, chatapi.UserPassword{UserID: bob.ID, New: "12345678"}) },
		"UserDevices":     func() error { _, err := member.UserDevices(ctx, bob.ID); return err },
		"RevokeUserDevice": func() error {
			return member.RevokeUserDevice(ctx, chatapi.UserDevice{UserID: bob.ID, DeviceID: "x"})
		},
		"CreateInvite":   func() error { _, err := member.CreateInvite(ctx, chatapi.NewInvite{}); return err },
		"Invites":        func() error { _, err := member.Invites(ctx); return err },
		"RevokeInvite":   func() error { return member.RevokeInvite(ctx, "x") },
		"DeleteGroup":    func() error { return member.DeleteGroup(ctx, "x") },
		"UpdateOrg":      func() error { _, err := member.UpdateOrg(ctx, chatapi.OrgUpdate{}); return err },
		"ServerInfo":     func() error { _, err := member.ServerInfo(ctx); return err },
		"Connectors":     func() error { _, err := member.Connectors(ctx); return err },
		"Bridges":        func() error { _, err := member.Bridges(ctx); return err },
		"AddBridge":      func() error { _, err := member.AddBridge(ctx, chatapi.NewBridge{ChannelID: general.ID, Connector: "bridge-fake"}); return err },
		"UpdateBridge":   func() error { _, err := member.UpdateBridge(ctx, chatapi.BridgeUpdate{ID: "x"}); return err },
		"RemoveBridge":   func() error { return member.RemoveBridge(ctx, "x") },
		"PauseBridge":    func() error { _, err := member.PauseBridge(ctx, chatapi.BridgePause{ID: "x"}); return err },
		"RetryBridge":    func() error { _, err := member.RetryBridge(ctx, "x"); return err },
		"TestBridge":     func() error { _, err := member.TestBridge(ctx, chatapi.BridgeTest{Connector: "bridge-fake"}); return err },
		"FinishBridgeAuthorize": func() error {
			_, err := member.FinishBridgeAuthorize(ctx, chatapi.SignInWithAnswer{State: "x"})
			return err
		},
		"BeginBridgeAuthorize": func() error {
			_, err := member.BeginBridgeAuthorize(ctx, chatapi.BridgeAuthorizeBegin{Connector: "bridge-mastodon", RedirectURL: "http://127.0.0.1:1/x"})
			return err
		},
		"Import": func() error {
			_, err := member.Import(ctx, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "x.zip"}, strings.NewReader("x"))
			return err
		},
		"RunImport": func() error { _, err := member.RunImport(ctx, chatapi.ImportRun{ID: "x"}); return err },
	}
	for name, call := range forbidden {
		if err := call(); !errors.Is(err, chatapi.ErrForbidden) {
			t.Errorf("a member's %s: %v", name, err)
		}
	}

	// The sensitive calls want a grant: the owner has no password yet, so
	// none can be had.
	if _, err := owner.Reauthenticate(ctx, chatapi.Reauth{Password: "anything"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a grant without a password: %v", err)
	}
	if _, err := owner.AddBot(ctx, chatapi.NewBot{Handle: "helper"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a bot without a grant: %v", err)
	}
	if err := c.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Reauthenticate(ctx, chatapi.Reauth{Password: "wrong horse"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a wrong password: %v", err)
	}
	grant, err := owner.Reauthenticate(ctx, chatapi.Reauth{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	// The grant is the owner's device's: bob cannot use it.
	if _, err := member.AddBot(ctx, chatapi.NewBot{Handle: "helper", Reauth: grant.Token}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("bob with ana's grant: %v", err)
	}
	bot, err := owner.AddBot(ctx, chatapi.NewBot{Handle: "helper", Reauth: grant.Token})
	if err != nil || bot.Token == "" {
		t.Fatalf("the bot: %+v, %v", bot.User, err)
	}
	if token, err := owner.IssueToken(ctx, chatapi.TokenIssue{UserID: bot.User.ID, Device: "ci", Reauth: grant.Token}); err != nil || token == "" {
		t.Fatalf("a bot's token: %v", err)
	}
	if _, err := owner.IssueToken(ctx, chatapi.TokenIssue{UserID: bob.ID, Device: "x", Reauth: grant.Token}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a person's token: %v", err)
	}
	people, err := owner.People(ctx)
	if err != nil || len(people) != 3 {
		t.Fatalf("people: %+v, %v", people, err)
	}
	devices, err := owner.UserDevices(ctx, bot.User.ID)
	if err != nil || len(devices) != 2 || devices[0].Current {
		t.Fatalf("the bot's devices: %+v, %v", devices, err)
	}
	if err := owner.RevokeUserDevice(ctx, chatapi.UserDevice{UserID: bot.User.ID, DeviceID: devices[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := owner.SetUserPassword(ctx, chatapi.UserPassword{UserID: bob.ID, New: "bob's password"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a password without a grant: %v", err)
	}
	if err := owner.SetUserPassword(ctx, chatapi.UserPassword{UserID: bob.ID, New: "bob's password", Reauth: grant.Token}); err != nil {
		t.Fatal(err)
	}

	// An invite, redeemed by a client without a token.
	created, err := owner.CreateInvite(ctx, chatapi.NewInvite{Role: chatapi.RoleGuest, Expires: 24 * time.Hour})
	if err != nil || !strings.HasPrefix(created.Code, chatapi.InvitePrefix) {
		t.Fatalf("the invite: %+v, %v", created.Invite, err)
	}
	signingIn, err := client.Connect(ctx, client.Options{Address: address, Name: "test", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { signingIn.Close() })
	tokenless := chatapi.NewServer(signingIn)
	for name, call := range map[string]func() error{
		"Reauthenticate": func() error { _, err := tokenless.Reauthenticate(ctx, chatapi.Reauth{}); return err },
		"People":         func() error { _, err := tokenless.People(ctx); return err },
		"CreateInvite":   func() error { _, err := tokenless.CreateInvite(ctx, chatapi.NewInvite{}); return err },
		"Directory":      func() error { _, err := tokenless.Directory(ctx, chatapi.DirectoryQuery{}); return err },
		"Bridges":        func() error { _, err := tokenless.Bridges(ctx); return err },
		"ChannelFiles":   func() error { _, err := tokenless.ChannelFiles(ctx, chatapi.FilesQuery{ChannelID: general.ID}); return err },
		"RunImport":      func() error { _, err := tokenless.RunImport(ctx, chatapi.ImportRun{}); return err },
		"DeleteChannel": func() error { return tokenless.DeleteChannel(ctx, chatapi.ChannelDelete{ID: general.ID}) },
		"DeleteTopic":   func() error { return tokenless.DeleteTopic(ctx, "x") },
		"MoveToTopic": func() error {
			_, err := tokenless.MoveToTopic(ctx, chatapi.TopicMove{ChannelID: general.ID, MessageID: "x", TargetID: "y"})
			return err
		},
	} {
		if err := call(); !errors.Is(err, chatapi.ErrForbidden) {
			t.Errorf("%s without a token: %v", name, err)
		}
	}
	if _, err := tokenless.RedeemInvite(ctx, chatapi.Redeem{Code: chatapi.InvitePrefix + "nope", Handle: "dee", Password: "dee's password"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong code: %v", err)
	}
	signedIn, err := tokenless.RedeemInvite(ctx, chatapi.Redeem{Code: created.Code, Handle: "dee", Name: "Dee", Password: "dee's password", Device: "phone"})
	if err != nil {
		t.Fatal(err)
	}
	dee, _, err := connect(t, address, signedIn.Token, make(chan chatapi.Event, 64))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot, err := dee.Snapshot(ctx); err != nil || snapshot.Me.Handle != "dee" || snapshot.Me.Role != chatapi.RoleGuest {
		t.Fatalf("dee: %+v, %v", snapshot.Me, err)
	}
	invites, err := owner.Invites(ctx)
	if err != nil || len(invites) != 1 || invites[0].Used != 1 {
		t.Fatalf("invites: %+v, %v", invites, err)
	}
	if err := owner.RevokeInvite(ctx, invites[0].ID); err != nil {
		t.Fatal(err)
	}

	// Channels, groups, the org.
	if err := owner.AddMembers(ctx, chatapi.Members{ChannelID: general.ID, UserIDs: []string{bob.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := owner.RemoveMembers(ctx, chatapi.Members{ChannelID: general.ID, UserIDs: []string{bob.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := member.RemoveMembers(ctx, chatapi.Members{ChannelID: general.ID, UserIDs: []string{bob.ID}}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member taking people out of another's channel: %v", err)
	}
	if entries, err := member.Directory(ctx, chatapi.DirectoryQuery{}); err != nil || len(entries) != 1 || entries[0].Member {
		t.Fatalf("bob's directory: %+v, %v", entries, err)
	}
	if page, err := owner.ChannelFiles(ctx, chatapi.FilesQuery{ChannelID: general.ID}); err != nil || len(page.Files) != 0 {
		t.Fatalf("the files: %+v, %v", page, err)
	}
	group, err := owner.CreateGroup(ctx, chatapi.NewGroup{Name: "Eng"})
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.DeleteGroup(ctx, group.ID); err != nil {
		t.Fatal(err)
	}
	name := "Acme Corp"
	if org, err := owner.UpdateOrg(ctx, chatapi.OrgUpdate{Name: &name}); err != nil || org.Name != name {
		t.Fatalf("the org: %+v, %v", org, err)
	}
	info, err := owner.ServerInfo(ctx)
	if err != nil || info.Version != "test" || info.MCP != "off" || len(info.Connectors) != 2 {
		t.Fatalf("the server's info: %+v, %v", info, err)
	}

	// Bridges: a connector the server found only; credentials with a grant,
	// never shown back.
	if _, err := owner.AddBridge(ctx, chatapi.NewBridge{ChannelID: general.ID, Connector: "/usr/bin/anything"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a connector the server did not find: %v", err)
	}
	if _, err := owner.AddBridge(ctx, chatapi.NewBridge{ChannelID: general.ID, Connector: "bridge-fake", Credentials: map[string]string{"token": "s3cret"}}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("credentials without a grant: %v", err)
	}
	bridge, err := owner.AddBridge(ctx, chatapi.NewBridge{ChannelID: general.ID, Connector: "bridge-fake", Settings: map[string]string{"folder": "x"},
		Credentials: map[string]string{"token": "s3cret"}, Reauth: grant.Token})
	if err != nil || len(bridge.Credentials) != 1 || bridge.Credentials[0] != "token" || bridge.State != chatapi.BridgeWorking {
		t.Fatalf("the bridge: %+v, %v", bridge, err)
	}
	list, err := owner.Bridges(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("bridges: %+v, %v", list, err)
	}
	// A test with its own credentials: the server's, never the client's.
	if tested, err := owner.TestBridge(ctx, chatapi.BridgeTest{ID: bridge.ID}); err != nil || tested.Events != 1 {
		t.Fatalf("the test: %+v, %v", tested, err)
	}
	// Its kept credentials pointed elsewhere (other settings): sensitive.
	elsewhere := map[string]string{"folder": "elsewhere"}
	if _, err := owner.TestBridge(ctx, chatapi.BridgeTest{ID: bridge.ID, Settings: elsewhere}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a test of the kept credentials elsewhere without a grant: %v", err)
	}
	if _, err := owner.TestBridge(ctx, chatapi.BridgeTest{ID: bridge.ID, Settings: elsewhere, Reauth: grant.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.UpdateBridge(ctx, chatapi.BridgeUpdate{ID: bridge.ID, Settings: elsewhere}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("new settings for kept credentials without a grant: %v", err)
	}
	if _, err := owner.UpdateBridge(ctx, chatapi.BridgeUpdate{ID: bridge.ID, Settings: elsewhere, Reauth: grant.Token}); err != nil {
		t.Fatal(err)
	}
	public := true
	if _, err := owner.UpdateBridge(ctx, chatapi.BridgeUpdate{ID: bridge.ID, Credentials: map[string]string{"token": "new"}}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("new credentials without a grant: %v", err)
	}
	if bridge, err = owner.UpdateBridge(ctx, chatapi.BridgeUpdate{ID: bridge.ID, PublicDefault: &public}); err != nil || !bridge.PublicDefault {
		t.Fatalf("the default kept on the server: %+v, %v", bridge, err)
	}
	if bridge, err = owner.PauseBridge(ctx, chatapi.BridgePause{ID: bridge.ID, Paused: true}); err != nil || bridge.State != chatapi.BridgePaused {
		t.Fatalf("paused: %+v, %v", bridge, err)
	}
	if bridge, err = owner.RetryBridge(ctx, bridge.ID); err != nil {
		t.Fatal(err)
	}

	// OAuth from a client: the server keeps the tokens; the client gets a
	// reference.
	if _, err := owner.BeginBridgeAuthorize(ctx, chatapi.BridgeAuthorizeBegin{Connector: "bridge-fake", RedirectURL: "http://127.0.0.1:1/x", Reauth: grant.Token}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("OAuth for a connector without it: %v", err)
	}
	if _, err := owner.BeginBridgeAuthorize(ctx, chatapi.BridgeAuthorizeBegin{Connector: "bridge-mastodon", RedirectURL: "https://evil.example/x", Reauth: grant.Token}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a redirect not on the client's machine: %v", err)
	}
	if _, err := owner.BeginBridgeAuthorize(ctx, chatapi.BridgeAuthorizeBegin{Connector: "bridge-mastodon", RedirectURL: "http://127.0.0.1:1/x"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("OAuth without a grant: %v", err)
	}
	start, err := owner.BeginBridgeAuthorize(ctx, chatapi.BridgeAuthorizeBegin{Connector: "bridge-mastodon", RedirectURL: "http://127.0.0.1:1/x", Reauth: grant.Token})
	if err != nil {
		t.Fatal(err)
	}
	authorized, err := owner.FinishBridgeAuthorize(ctx, chatapi.SignInWithAnswer{State: start.State, Query: url.Values{"code": {"c"}}})
	if err != nil || !strings.HasPrefix(authorized.Ref, "cct-ref-") {
		t.Fatalf("authorized: %+v, %v", authorized, err)
	}
	social, err := owner.CreateChannel(ctx, chatapi.NewChannel{Name: "social"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.AddBridge(ctx, chatapi.NewBridge{ChannelID: social.ID, Connector: "bridge-fake", CredentialsRef: authorized.Ref, Reauth: grant.Token}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a reference for another connector: %v", err)
	}
	mastodon, err := owner.AddBridge(ctx, chatapi.NewBridge{ChannelID: social.ID, Connector: "bridge-mastodon", CredentialsRef: authorized.Ref, Reauth: grant.Token})
	if err != nil || len(mastodon.Credentials) != 1 {
		t.Fatalf("bridged with the authorization: %+v, %v", mastodon, err)
	}
	accounts, _ := c.BridgeAccounts(ctx)
	if accounts[1].Credentials["token"] != "from-oauth" {
		t.Fatal("the authorization's credentials not kept")
	}
	if err := owner.RemoveBridge(ctx, bridge.ID); err != nil {
		t.Fatal(err)
	}
	bridges.lock.Lock()
	refreshes := bridges.refreshes
	bridges.lock.Unlock()
	if refreshes < 6 {
		t.Fatalf("the host told %d times", refreshes)
	}

	// The server's log has each admin call, never a secret.
	auditLock.Lock()
	log := strings.Join(audited, "\n")
	auditLock.Unlock()
	for _, want := range []string{"admin: AddBot helper by user", "admin: AddBridge " + general.ID, "admin: UpdateUser " + bob.ID + " by user", "refused:"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log has no %q", want)
		}
	}
	for _, secret := range []string{"s3cret", grant.Token, created.Code, bot.Token, "from-oauth", "correct horse"} {
		if strings.Contains(log, secret) {
			t.Error("the log has a secret")
		}
	}

	// Deactivated, bob's connection ends and his token is refused.
	yes := true
	if _, err := owner.UpdateUser(ctx, chatapi.UserUpdate{ID: bob.ID, Deactivated: &yes}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-memberConnection.Done():
	case <-ctx.Done():
		t.Fatal("bob's connection did not end")
	}
	if _, _, err := connect(t, address, memberToken, nil); err == nil {
		t.Fatal("a deactivated user's token admitted")
	}
}
