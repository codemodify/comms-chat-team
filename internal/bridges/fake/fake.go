// Package fake is a bridge connector to a platform that is a folder: what
// happens on it is a line of JSON appended to inbox.jsonl (an Inbound), and
// what the connector publishes is a line appended to outbox.jsonl. Like a
// real platform it echoes the account's own posts and replies back into the
// inbox. It is for building and testing the bridges before a real
// platform, and for trying them by hand:
//
//	echo '{"kind":"comment","id":"c1","parent":"<post id>","author":{"id":"u1","handle":"alice"},"text":"Love it"}' >> inbox.jsonl
//
// The account's settings name the folder ("folder").
package fake

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	plugin "goframework.io/app-plugin"
	randomx "goframework.io/xtend-random"
)

// Name is the connector's name: the plugin's.
const Name = "bridge-fake"

// Definition is the connector as a plugin: served by its program
// (cmd/bridge-fake), or compiled into the server's tests.
func Definition() *plugin.Definition {
	return plugin.Define(plugin.Info{Name: Name, Version: "0.1.0"},
		plugin.Sessions[bridgeapi.Account, bridgeapi.Open](open, bridgeapi.Version),
		plugin.Implement[bridgeapi.Connector](bridgeapi.FormOf(Form), bridgeapi.Version))
}

// Form is the form for an account of the fake platform (bridgeapi.Connector).
var Form = bridgeapi.Form{Platform: "Fake (development)",
	Help: "A folder standing for a platform: for building and testing the bridges, not for use.",
	Fields: []bridgeapi.Field{
		{Key: "folder", Label: "Folder", Kind: "text", Required: true, Help: "Where inbox.jsonl and outbox.jsonl are"},
	}}

func open(_ context.Context, params bridgeapi.Open) (bridgeapi.Account, error) {
	folder := params.Settings["folder"]
	if folder == "" {
		return nil, errors.New("bridge-fake: the account's settings name no folder")
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	return &account{folder: folder}, nil
}

// account is one fake account: its folder.
type account struct {
	folder string
	lock   sync.Mutex // appends
}

func (thisRef *account) Describe(context.Context) (bridgeapi.Capabilities, error) {
	return bridgeapi.Capabilities{Platform: "fake", MaxText: 500, DMs: true}, nil
}

// Next reads the inbox's lines after the cursor (a line count), waiting
// for one up to the request's wait.
func (thisRef *account) Next(ctx context.Context, request bridgeapi.NextRequest) (bridgeapi.Batch, error) {
	after, _ := strconv.Atoi(request.Cursor)
	deadline := time.Now().Add(request.Wait)
	for {
		events, read, err := thisRef.read(after)
		if err != nil {
			return bridgeapi.Batch{}, err
		}
		if len(events) > 0 || time.Now().After(deadline) {
			return bridgeapi.Batch{Events: events, Cursor: strconv.Itoa(read)}, nil
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return bridgeapi.Batch{Cursor: request.Cursor}, nil
		}
	}
}

// read returns the inbox's events after line after, and the lines read.
func (thisRef *account) read(after int) ([]bridgeapi.Inbound, int, error) {
	file, err := os.Open(filepath.Join(thisRef.folder, "inbox.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, after, nil
	}
	if err != nil {
		return nil, after, err
	}
	defer file.Close()
	var events []bridgeapi.Inbound
	lines := bufio.NewScanner(file)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	line := 0
	for lines.Scan() {
		line++
		if line <= after {
			continue
		}
		var event bridgeapi.Inbound
		if err := json.Unmarshal(lines.Bytes(), &event); err != nil {
			return nil, after, fmt.Errorf("bridge-fake: inbox.jsonl line %d: %w", line, err)
		}
		if event.At.IsZero() {
			event.At = time.Now().UTC()
		}
		events = append(events, event)
	}
	return events, line, lines.Err()
}

func (thisRef *account) Publish(_ context.Context, post bridgeapi.Post) (bridgeapi.Published, error) {
	id := "post-" + randomx.SortableID()
	published := bridgeapi.Published{ID: id, URL: "https://fake.example/" + id}
	return published, thisRef.sent("post", post.Txn, "", post.Text, published,
		bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: id, Text: post.Text, Txn: post.Txn, URL: published.URL})
}

func (thisRef *account) Reply(_ context.Context, reply bridgeapi.Reply) (bridgeapi.Published, error) {
	id := "reply-" + randomx.SortableID()
	published := bridgeapi.Published{ID: id, URL: "https://fake.example/" + id}
	return published, thisRef.sent("reply", reply.Txn, reply.Parent, reply.Text, published,
		bridgeapi.Inbound{Kind: bridgeapi.KindComment, ID: id, Parent: reply.Parent, Text: reply.Text, Txn: reply.Txn, URL: published.URL})
}

// sent writes what was published to the outbox, and its echo to the inbox,
// as a platform tells the account of its own posts.
func (thisRef *account) sent(kind, txn, parent, text string, published bridgeapi.Published, echo bridgeapi.Inbound) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	record := map[string]string{"kind": kind, "txn": txn, "parent": parent, "text": text, "id": published.ID}
	if err := appendLine(filepath.Join(thisRef.folder, "outbox.jsonl"), record); err != nil {
		return err
	}
	echo.Author = bridgeapi.Author{ID: "self", Handle: "brand", Name: "The account", Self: true}
	echo.At = time.Now().UTC()
	return appendLine(filepath.Join(thisRef.folder, "inbox.jsonl"), echo)
}

// AppendInbox appends an event to a fake platform's inbox: what a test, or
// a person trying the bridge, does to have something happen on it.
func AppendInbox(folder string, event bridgeapi.Inbound) error {
	return appendLine(filepath.Join(folder, "inbox.jsonl"), event)
}

// Outbox reads what was published on a fake platform.
func Outbox(folder string) ([]map[string]string, error) {
	file, err := os.Open(filepath.Join(folder, "outbox.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var records []map[string]string
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		var record map[string]string
		if err := json.Unmarshal(lines.Bytes(), &record); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, lines.Err()
}

func appendLine(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
