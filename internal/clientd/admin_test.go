package clientd

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/bridges"
	"github.com/codemodify/comms-chat-team/internal/bridges/fake"
	"github.com/codemodify/comms-chat-team/internal/bridges/mastodon"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/server"
	client "goframework.io/app-plugin/client"
	spec "goframework.io/app-spec"
	"goframework.io/app-spec/kit/pluginhost"
	"goframework.io/app-spec/protocol"
)

// adminStack is a server running the bridges' host over the fake and
// Mastodon connectors (compiled in), and ana's daemon, online.
func adminStack(t *testing.T) (*testServer, *Daemon, chatapi.Channel, core.Actor) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{
		{Name: fake.Name, InProcess: fake.Definition(), Required: true}, {Name: mastodon.Name, InProcess: mastodon.Definition(), Required: true}}})
	if err := plugins.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { plugins.Stop(context.Background()) })
	s := newServerOf(t, core.Options{Passwords: cheapPasswords}, func(c *core.Core) server.Options {
		host := bridges.New(c, bridges.PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }, List: plugins.Names,
			Caller: func(name string) protocol.Caller { return plugins.Named(name) }}, t.Logf)
		host.Poll, host.Wait = 100*time.Millisecond, 200*time.Millisecond
		done := make(chan struct{})
		go func() { host.Run(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done })
		return server.Options{Bridges: host, Authorize: bridges.NewAuthorizers(), Info: chatapi.ServerInfo{Version: "test"}}
	})
	_, token, err := s.core.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	ana, err := s.core.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	general, err := s.core.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	d := newDaemon(t, s, token)
	waitFor(t, "the daemon to come online", online(t, d))
	return s, d, general, ana
}

// TestAdminThroughTheDaemon: every admin call from a UI, through the
// daemon, to the server and back: grants, people, bots, invites (one
// redeemed on a signed-out daemon's sign-in), groups, channels, the org
// (the cache following), bridges with a real host (added, tested, edited,
// paused, retried, removed, its events told), and refusals passed on.
func TestAdminThroughTheDaemon(t *testing.T) {
	s, d, general, _ := adminStack(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if _, err := d.Reauthenticate(ctx, chatapi.Reauth{Password: "x"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a grant with no password set: %v", err)
	}
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	grant, err := d.Reauthenticate(ctx, chatapi.Reauth{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}

	// People and bots.
	bot, err := d.AddBot(ctx, chatapi.NewBot{Handle: "helper", Name: "Helper", Reauth: grant.Token})
	if err != nil || bot.Token == "" {
		t.Fatalf("a bot: %+v, %v", bot.User, err)
	}
	if _, err := d.AddBot(ctx, chatapi.NewBot{Handle: "other"}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a bot without a grant: %v", err)
	}
	token, err := d.IssueToken(ctx, chatapi.TokenIssue{UserID: bot.User.ID, Device: "ci", Reauth: grant.Token})
	if err != nil || token == "" {
		t.Fatalf("a bot's token: %v", err)
	}
	devices, err := d.UserDevices(ctx, bot.User.ID)
	if err != nil || len(devices) != 2 {
		t.Fatalf("the bot's devices: %+v, %v", devices, err)
	}
	if err := d.RevokeUserDevice(ctx, chatapi.UserDevice{UserID: bot.User.ID, DeviceID: devices[0].ID}); err != nil {
		t.Fatal(err)
	}
	people, err := d.People(ctx)
	if err != nil || len(people) != 2 {
		t.Fatalf("people: %+v, %v", people, err)
	}

	// An invite, redeemed on a signed-out daemon's sign-in screen.
	created, err := d.CreateInvite(ctx, chatapi.NewInvite{Role: chatapi.RoleMember, Expires: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if invites, err := d.Invites(ctx); err != nil || len(invites) != 1 {
		t.Fatalf("invites: %+v, %v", invites, err)
	}
	kept := &saved{}
	bobs := signedOutDaemon(t, s, Options{Save: kept.save})
	if _, err := bobs.SignIn(ctx, clientapi.SignIn{Invite: "cct-inv-wrong", Handle: "bob", Password: "bob's password"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong code: %v", err)
	}
	user, err := bobs.SignIn(ctx, clientapi.SignIn{Invite: created.Code, Handle: "bob", Name: "Bob", Password: "bob's password", Device: "desk"})
	if err != nil || user.Handle != "bob" || user.Name != "Bob" {
		t.Fatalf("bob: %+v, %v", user, err)
	}
	waitFor(t, "bob online", online(t, bobs))
	if _, token := kept.get(); token == "" {
		t.Fatal("bob's token not kept")
	}
	if err := d.RevokeInvite(ctx, created.Invite.ID); err != nil {
		t.Fatal(err)
	}
	// A member's admin call: refused, passed on as it is.
	if _, err := bobs.People(ctx); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("bob listing people: %v", err)
	}
	if err := d.SetUserPassword(ctx, chatapi.UserPassword{UserID: user.ID, New: "a new password", Reauth: grant.Token}); err != nil {
		t.Fatal(err)
	}
	admin := chatapi.RoleAdmin
	if updated, err := d.UpdateUser(ctx, chatapi.UserUpdate{ID: user.ID, Role: &admin, Reauth: grant.Token}); err != nil || updated.Role != chatapi.RoleAdmin {
		t.Fatalf("bob made an admin: %+v, %v", updated, err)
	}
	waitFor(t, "bob's daemon told he is an admin", func() bool { return state(t, bobs).Me.Role == chatapi.RoleAdmin })

	// Groups, channels, the org: the cache follows.
	group, err := d.CreateGroup(ctx, chatapi.NewGroup{Name: "Eng"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the group in the cache", func() bool { return len(state(t, d).Groups) == 1 })
	if err := d.DeleteGroup(ctx, group.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the group gone from the cache", func() bool { return len(state(t, d).Groups) == 0 })
	if err := d.AddMembers(ctx, chatapi.Members{ChannelID: general.ID, UserIDs: []string{user.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveMembers(ctx, chatapi.Members{ChannelID: general.ID, UserIDs: []string{user.ID}}); err != nil {
		t.Fatal(err)
	}
	if entries, err := bobs.Directory(ctx, chatapi.DirectoryQuery{}); err != nil || len(entries) != 1 || entries[0].Member {
		t.Fatalf("bob's directory: %+v, %v", entries, err)
	}
	if page, err := d.ChannelFiles(ctx, chatapi.FilesQuery{ChannelID: general.ID}); err != nil || len(page.Files) != 0 {
		t.Fatalf("files: %+v, %v", page, err)
	}
	name := "Acme Corp"
	if _, err := d.UpdateOrg(ctx, chatapi.OrgUpdate{Name: &name}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the org renamed in both caches", func() bool { return state(t, d).Org.Name == name && state(t, bobs).Org.Name == name })
	if info, err := d.ServerInfo(ctx); err != nil || info.Version != "test" || !slices.Contains(info.Connectors, fake.Name) {
		t.Fatalf("the server's info: %+v, %v", info, err)
	}

	// Bridges, over the real host and the fake connector.
	connectors, err := d.Connectors(ctx)
	if err != nil || len(connectors) != 2 || connectors[0].Name != fake.Name || connectors[0].Fields[0].Key != "folder" || !connectors[1].OAuth {
		t.Fatalf("the connectors: %+v, %v", connectors, err)
	}
	social, err := d.CreateChannel(ctx, chatapi.NewChannel{Name: "social"})
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	fake.AppendInbox(folder, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "Launch day"})
	tested, err := d.TestBridge(ctx, chatapi.BridgeTest{Connector: fake.Name, Settings: map[string]string{"folder": folder}})
	if err != nil || tested.Events != 1 || tested.Platform != "fake" {
		t.Fatalf("the test: %+v, %v", tested, err)
	}
	bridge, err := d.AddBridge(ctx, chatapi.NewBridge{ChannelID: social.ID, Connector: fake.Name, Settings: map[string]string{"folder": folder}})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the platform's post in #social", func() bool {
		page, _ := d.History(ctx, chatapi.HistoryQuery{ChannelID: social.ID})
		return len(page.Messages) == 1
	})
	waitFor(t, "the bridge read", func() bool {
		list, _ := d.Bridges(ctx)
		return len(list) == 1 && !list[0].LastRead.IsZero() && list[0].State == chatapi.BridgeWorking
	})
	public := true
	if bridge, err = d.UpdateBridge(ctx, chatapi.BridgeUpdate{ID: bridge.ID, PublicDefault: &public}); err != nil || !bridge.PublicDefault {
		t.Fatalf("the default: %+v, %v", bridge, err)
	}
	waitFor(t, "the channel's default in the cache", func() bool {
		for _, channel := range state(t, d).Channels {
			if channel.ID == social.ID {
				return channel.BridgePublic
			}
		}
		return false
	})
	if bridge, err = d.PauseBridge(ctx, chatapi.BridgePause{ID: bridge.ID, Paused: true}); err != nil || bridge.State != chatapi.BridgePaused {
		t.Fatalf("paused: %+v, %v", bridge, err)
	}
	if bridge, err = d.PauseBridge(ctx, chatapi.BridgePause{ID: bridge.ID}); err != nil || bridge.State == chatapi.BridgePaused {
		t.Fatalf("resumed: %+v, %v", bridge, err)
	}
	if _, err = d.RetryBridge(ctx, bridge.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveBridge(ctx, bridge.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := d.Bridges(ctx); err != nil || len(list) != 0 {
		t.Fatalf("bridges after: %+v, %v", list, err)
	}

	// Offline: the admin calls say so.
	s.stop()
	waitFor(t, "the daemon offline", func() bool { return state(t, d).Connection.State != clientapi.Online })
	if _, err := d.People(ctx); !errors.Is(err, clientapi.ErrOffline) {
		t.Fatalf("people offline: %v", err)
	}
	s.start()
	waitFor(t, "the daemon online again", online(t, d))
}

// fakeMastodon is an instance's OAuth side, enough for an authorization:
// an app registered, the authorization page sending the browser back, the
// token.
func fakeMastodon(t *testing.T) *httptest.Server {
	var redirect string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		redirect = r.Form.Get("redirect_uris")
		json.NewEncoder(w).Encode(map[string]string{"client_id": "app-1", "client_secret": "app-secret"})
	})
	mux.HandleFunc("GET /oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("redirect_uri") != redirect || r.URL.Query().Get("code_challenge") == "" {
			http.Error(w, "not the app's redirect", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, redirect+"?"+url.Values{"code": {"code-1"}, "state": {r.URL.Query().Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("code") != "code-1" || r.Form.Get("code_verifier") == "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"access_token": "the-account-token", "token_type": "Bearer", "scope": "read write"})
	})
	h := httptest.NewServer(mux)
	t.Cleanup(h.Close)
	return h
}

// TestBridgeOAuthFromAUI: Mastodon's OAuth begun from a UI: the browser
// (the test's) goes to the instance and back to the daemon's port; the
// server exchanges the code and keeps the token; the UI gets a reference,
// with which the bridge is added. The token never reaches the daemon.
func TestBridgeOAuthFromAUI(t *testing.T) {
	instance := fakeMastodon(t)
	opened := make(chan string, 1)
	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{{Name: mastodon.Name, InProcess: mastodon.Definition(), Required: true}}})
	if err := plugins.Start(context.Background(), protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { plugins.Stop(context.Background()) })
	s := newServerOf(t, core.Options{Passwords: cheapPasswords}, func(c *core.Core) server.Options {
		host := bridges.New(c, bridges.PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }, List: plugins.Names,
			Caller: func(name string) protocol.Caller { return plugins.Named(name) }}, t.Logf)
		return server.Options{Bridges: host, Authorize: bridges.NewAuthorizers()}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, token, err := s.core.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	d, err := Open(Options{Cache: ":memory:", Server: s.address, Token: token, Version: "test",
		OpenBrowser: func(address string) bool { opened <- address; return true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	d.Start()
	waitFor(t, "online", online(t, d))
	grant, err := d.Reauthenticate(ctx, chatapi.Reauth{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.StartBridgeAuthorize(ctx, clientapi.BridgeAuthorizeStart{Connector: mastodon.Name, Settings: map[string]string{"instance": instance.URL}}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("OAuth without a grant: %v", err)
	}
	start, err := d.StartBridgeAuthorize(ctx, clientapi.BridgeAuthorizeStart{Connector: mastodon.Name, Settings: map[string]string{"instance": instance.URL},
		Reauth: grant.Token, Open: true})
	if err != nil {
		t.Fatal(err)
	}
	// The browser: the instance's page, which sends it back to the daemon.
	go func() {
		response, err := http.Get(<-opened)
		if err != nil {
			t.Errorf("the browser: %v", err)
			return
		}
		response.Body.Close()
	}()
	authorized, err := d.FinishBridgeAuthorize(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(authorized.Ref, "the-account-token") || start.State == "" {
		t.Fatal("the token came to the client")
	}
	social, err := d.CreateChannel(ctx, chatapi.NewChannel{Name: "social"})
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := d.AddBridge(ctx, chatapi.NewBridge{ChannelID: social.ID, Connector: mastodon.Name, Settings: map[string]string{"instance": instance.URL},
		CredentialsRef: authorized.Ref, Reauth: grant.Token})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(bridge.Credentials, "token") {
		t.Fatalf("the bridge's credentials' keys: %v", bridge.Credentials)
	}
	accounts, err := s.core.BridgeAccounts(ctx)
	if err != nil || accounts[0].Credentials["token"] != "the-account-token" {
		t.Fatalf("the token kept on the server: %v", err)
	}
	if _, err := d.FinishBridgeAuthorize(ctx); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("finished twice: %v", err)
	}
}

// slackZip is a small Slack export, zipped.
func slackZip(t *testing.T) []byte {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, content := range map[string]string{
		"users.json":    `[{"id":"U1","name":"dave","profile":{"real_name":"Dave"}},{"id":"U2","name":"ana","profile":{"real_name":"Ana"}}]`,
		"channels.json": `[{"id":"C1","name":"imported","members":["U1","U2"]}]`,
		"imported/2024-01-01.json": `[{"type":"message","user":"U1","text":"hello","ts":"1704189500.000100"},
			{"type":"message","user":"U2","text":"hi","ts":"1704189600.000100"}]`,
	} {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	archive.Close()
	return buffer.Bytes()
}

// TestImportFromAUI: an export streamed from a UI through the daemon to
// the server (both hops), previewed, then run.
func TestImportFromAUI(t *testing.T) {
	s, d, _, _ := setupWith(t, core.Options{Passwords: cheapPasswords})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	address := serveUIs(t, d)
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "ui", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	uiClient := clientapi.NewClient(connection)
	grant, err := uiClient.Reauthenticate(ctx, chatapi.Reauth{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uiClient.Import(ctx, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "export.zip"}, bytes.NewReader(slackZip(t))); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("an import without a grant: %v", err)
	}
	preview, err := uiClient.Import(ctx, chatapi.ImportStart{Kind: chatapi.ImportSlack, Name: "export.zip", Reauth: grant.Token}, bytes.NewReader(slackZip(t)))
	if err != nil {
		t.Fatal(err)
	}
	if preview.Users != 2 || preview.NewUsers != 1 || preview.Channels != 1 || preview.Messages != 2 {
		t.Fatalf("the preview: %+v", preview)
	}
	imported, err := uiClient.RunImport(ctx, chatapi.ImportRun{ID: preview.ID, Reauth: grant.Token})
	if err != nil || imported.Messages != 2 || imported.Users != 1 {
		t.Fatalf("imported: %+v, %v", imported, err)
	}
	waitFor(t, "the channel imported in the cache", func() bool {
		return slices.ContainsFunc(state(t, d).Channels, func(c clientapi.Channel) bool { return c.Name == "imported" })
	})
}
