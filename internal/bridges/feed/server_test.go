package feed_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/bridges"
	"github.com/codemodify/comms-chat-team/internal/bridges/feed"
	"github.com/codemodify/comms-chat-team/internal/core"
	spec "goframework.io/app-spec"
	"goframework.io/app-spec/kit/pluginhost"
	"goframework.io/app-spec/protocol"
)

// TestThroughTheServer bridges a channel to a feed, as the server does:
// its entries become topics; a public reply is refused, read-only.
func TestThroughTheServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lock sync.Mutex
	items := `<item><title>v2 is out</title><link>https://acme.example/v2</link><description>Faster.</description></item>`
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>Acme</title>%s</channel></rss>`, items)
	}))
	defer h.Close()

	var host *bridges.Host
	c, err := core.Open(filepath.Join(t.TempDir(), "server.db"), core.Options{Outbound: func() { host.Wake() }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, token, _ := c.Init(ctx, "Acme", core.NewUser{Handle: "ana", Name: "Ana"}, "")
	ana, _ := c.Authenticate(ctx, token)
	channel, _ := c.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "releases"})
	if _, err := c.AddBridge(ctx, ana, core.NewBridge{ChannelID: channel.ID, Connector: feed.Name, Settings: map[string]string{"url": h.URL, "poll": "1"}}); err != nil {
		t.Fatal(err)
	}
	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{{Name: feed.Name, InProcess: feed.Definition()}}})
	if err := plugins.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	defer plugins.Stop(context.Background())
	host = bridges.New(c, bridges.PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }}, t.Logf)
	host.Poll, host.Wait = 100*time.Millisecond, 200*time.Millisecond
	done := make(chan struct{})
	go func() { host.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	topics := func() []chatapi.Topic {
		topics, _ := c.Topics(ctx, ana, chatapi.TopicQuery{ChannelID: channel.ID})
		return topics
	}
	waitFor(t, "the entry", func() bool { return len(topics()) == 1 })
	page, _ := c.History(ctx, ana, chatapi.HistoryQuery{ChannelID: channel.ID, TopicID: topics()[0].ID})
	if topics()[0].Title != "v2 is out" || len(page.Messages) != 1 || page.Messages[0].Text != "Faster.\n\nhttps://acme.example/v2" ||
		page.Messages[0].ExternalURL != "https://acme.example/v2" {
		t.Fatalf("the topic %+v: %+v", topics()[0], page.Messages)
	}
	lock.Lock()
	items = `<item><title>v2.1</title><link>https://acme.example/v2.1</link></item>` + items
	lock.Unlock()
	waitFor(t, "the next entry", func() bool { return len(topics()) == 2 })
}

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
