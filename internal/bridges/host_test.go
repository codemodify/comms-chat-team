package bridges

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/bridges/fake"
	"github.com/codemodify/comms-chat-team/internal/core"
	plugin "goframework.io/app-plugin"
	spec "goframework.io/app-spec"
	"goframework.io/app-spec/kit/pluginhost"
	"goframework.io/app-spec/protocol"
)

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// run runs a bridged channel over the fake platform, the connector the
// plugin given, through the host.
func run(t *testing.T, connector spec.Plugin) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var host *Host
	c, err := core.Open(filepath.Join(t.TempDir(), "server.db"), core.Options{Outbound: func() { host.Wake() }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, token, _ := c.Init(ctx, "Acme", core.NewUser{Handle: "ana", Name: "Ana"}, "")
	ana, _ := c.Authenticate(ctx, token)
	channel, _ := c.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "fake-social"})
	folder := t.TempDir()
	account, err := c.AddBridge(ctx, ana, core.NewBridge{ChannelID: channel.ID, Connector: fake.Name, Settings: map[string]string{"folder": folder}})
	if err != nil {
		t.Fatal(err)
	}

	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{connector}})
	if err := plugins.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	defer plugins.Stop(context.Background())
	host = New(c, PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }}, t.Logf)
	host.Poll, host.Wait = 100*time.Millisecond, 200*time.Millisecond
	done := make(chan struct{})
	go func() { host.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	history := func(topic string) []chatapi.Message {
		page, _ := c.History(ctx, ana, chatapi.HistoryQuery{ChannelID: channel.ID, TopicID: topic})
		return page.Messages
	}
	topics := func() []chatapi.Topic {
		topics, _ := c.Topics(ctx, ana, chatapi.TopicQuery{ChannelID: channel.ID})
		return topics
	}

	// On the platform: the brand's post, and a comment on it.
	fake.AppendInbox(folder, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "v2 is out"})
	fake.AppendInbox(folder, bridgeapi.Inbound{Kind: bridgeapi.KindComment, ID: "c1", Parent: "p1", Author: bridgeapi.Author{ID: "u1", Handle: "alice"}, Text: "Does it import from v1?"})
	waitFor(t, "the post and its comment in the channel", func() bool { return len(history("")) == 2 })
	post := topics()[0]

	// A public reply goes out as a reply to the post; its echo is no new
	// message.
	yes := true
	if _, err := c.Send(ctx, ana, chatapi.Outgoing{ChannelID: channel.ID, TopicID: post.ID, Text: "It does.", ClientMsgID: "r1", Public: &yes}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reply on the platform", func() bool {
		sent, _ := fake.Outbox(folder)
		return len(sent) == 1 && sent[0]["kind"] == "reply" && sent[0]["parent"] == "p1" && sent[0]["text"] == "It does."
	})
	waitFor(t, "the reply's link", func() bool {
		messages := history(post.ID)
		return len(messages) == 3 && messages[2].ExternalURL != ""
	})
	time.Sleep(500 * time.Millisecond) // time for the echo to be read
	if messages := history(""); len(messages) != 3 {
		t.Fatalf("the echo made a message: %d messages", len(messages))
	}

	// A public message in a new topic is a new post.
	if _, err := c.Send(ctx, ana, chatapi.Outgoing{ChannelID: channel.ID, TopicTitle: "Black Friday", Text: "50% off", ClientMsgID: "p2", Public: &yes}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the post on the platform", func() bool {
		sent, _ := fake.Outbox(folder)
		return len(sent) == 2 && sent[1]["kind"] == "post" && sent[1]["text"] == "50% off"
	})
	time.Sleep(500 * time.Millisecond)
	if n := len(topics()); n != 2 {
		t.Fatalf("topics after the post's echo: %d", n)
	}
	accounts, _ := c.BridgeAccounts(ctx)
	if accounts[0].ID != account.ID || accounts[0].LastError != "" || accounts[0].Cursor == "" {
		t.Fatalf("the account: %+v", accounts[0])
	}
}

func TestHostCompiledIn(t *testing.T) {
	run(t, spec.Plugin{Name: fake.Name, InProcess: fake.Definition(), Required: true})
}

// The connector as the program it ships as: started, talked to over its
// standard input and output.
func TestHostProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	program := filepath.Join(t.TempDir(), "bridge-fake")
	build := exec.Command("go", "build", "-o", program, "github.com/codemodify/comms-chat-team/cmd/bridge-fake")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the connector: %v\n%s", err, out)
	}
	run(t, spec.Plugin{Name: fake.Name, Command: []string{program}, Required: true})
}

// TestHostManagesBridges: the connectors listed with their forms (none for
// one too old to tell); a test reads once, keeping nothing; a bridge
// paused stops, resumed reads on, changed starts again with its new
// settings.
func TestHostManagesBridges(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var host *Host
	c, err := core.Open(filepath.Join(t.TempDir(), "server.db"), core.Options{Outbound: func() { host.Wake() }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, token, _ := c.Init(ctx, "Acme", core.NewUser{Handle: "ana", Name: "Ana"}, "")
	ana, _ := c.Authenticate(ctx, token)
	channel, _ := c.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "fake-social"})

	// An old connector: Account sessions only, no Connector.
	old := plugin.Define(plugin.Info{Name: "bridge-old", Version: "0.1.0"},
		plugin.Sessions[bridgeapi.Account, bridgeapi.Open](func(context.Context, bridgeapi.Open) (bridgeapi.Account, error) {
			return nil, errors.New("not here")
		}, "0.1.0"))
	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{
		{Name: fake.Name, InProcess: fake.Definition(), Required: true}, {Name: "bridge-old", InProcess: old, Required: true}}})
	if err := plugins.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	defer plugins.Stop(context.Background())
	host = New(c, PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }, List: plugins.Names,
		Caller: func(name string) protocol.Caller { return plugins.Named(name) }}, t.Logf)
	host.Poll, host.Wait = time.Hour, 200*time.Millisecond // only Refresh reads the accounts again

	connectors := host.Connectors(ctx)
	if len(connectors) != 2 || connectors[0].Name != "bridge-fake" || connectors[1].Name != "bridge-old" || len(connectors[1].Fields) != 0 {
		t.Fatalf("the connectors: %+v", connectors)
	}
	if form := connectors[0]; form.Platform != fake.Form.Platform || len(form.Fields) != 1 || form.Fields[0].Key != "folder" || !form.Fields[0].Required {
		t.Fatalf("the fake's form: %+v", form)
	}

	folder := t.TempDir()
	fake.AppendInbox(folder, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: "p0", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "before"})
	tested, err := host.Test(ctx, fake.Name, bridgeapi.Open{AccountID: "test", Settings: map[string]string{"folder": folder}})
	if err != nil || tested.Events != 1 || tested.Platform == "" {
		t.Fatalf("the test: %+v, %v", tested, err)
	}
	if _, err := host.Test(ctx, "bridge-old", bridgeapi.Open{}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a test of a connector that fails: %v", err)
	}

	account, err := c.AddBridge(ctx, ana, core.NewBridge{ChannelID: channel.ID, Connector: fake.Name, Settings: map[string]string{"folder": folder}})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { host.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	count := func() int {
		page, _ := c.History(ctx, ana, chatapi.HistoryQuery{ChannelID: channel.ID})
		return len(page.Messages)
	}
	waitFor(t, "the post read", func() bool { return count() == 1 })

	// Paused: nothing read.
	if _, err := c.PauseBridge(ctx, ana, account.ID, true); err != nil {
		t.Fatal(err)
	}
	host.Refresh()
	waitFor(t, "the runner stopped", func() bool {
		host.lock.Lock()
		defer host.lock.Unlock()
		return host.running[account.ID] == nil
	})
	fake.AppendInbox(folder, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "while paused"})
	time.Sleep(500 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("read while paused: %d messages", n)
	}
	// Resumed: read on from where it was.
	if _, err := c.PauseBridge(ctx, ana, account.ID, false); err != nil {
		t.Fatal(err)
	}
	host.Refresh()
	waitFor(t, "the post made while paused", func() bool { return count() == 2 })

	// Changed: another folder, started again, reading on from its cursor
	// (the fake's, a line number: the third line is new to it).
	other := t.TempDir()
	for _, id := range []string{"p0", "p1", "q1"} {
		fake.AppendInbox(other, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: id, Author: bridgeapi.Author{ID: "self", Self: true}, Text: "elsewhere " + id})
	}
	if _, err := c.UpdateBridge(ctx, ana, core.BridgeChange{ID: account.ID, Settings: map[string]string{"folder": other}}); err != nil {
		t.Fatal(err)
	}
	host.Refresh()
	waitFor(t, "the other folder's post", func() bool { return count() == 3 })

	// Removed: stopped.
	if err := c.RemoveBridge(ctx, ana, account.ID); err != nil {
		t.Fatal(err)
	}
	host.Refresh()
	waitFor(t, "the runner gone", func() bool {
		host.lock.Lock()
		defer host.lock.Unlock()
		return len(host.running) == 0
	})
}
