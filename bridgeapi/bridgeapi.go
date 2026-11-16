// Package bridgeapi is the contract between the server daemon and its
// bridge connectors: Account, which a connector offers in sessions (one
// session for each bridge account, opened with its settings, credentials
// and cursor), and the types it carries. A connector is a goframework.io
// plugin (app-plugin), a program of its own the server starts, or compiled
// in. Both sides import this package; the stub is generated:
//
//	go generate ./bridgeapi
//
// Everything that matters after a restart is the server's: the cursor of
// what was read, the mapping of external IDs to messages, the outbox. A
// connector holds nothing a crash would lose (docs/bridges.md).
package bridgeapi

import (
	"context"
	"time"
)

//go:generate go run goframework.io/app-plugin/stub Account
//go:generate go run goframework.io/app-plugin/stub Connector

// Version is the version of the Account and Connector APIs. 0.2.0 added
// Connector, which a connector of 0.1.0 does not offer: its form is then
// unknown, and its settings are keys and values.
const Version = "0.2.0"

// Connector is what a connector says of itself, outside any session: the
// form an admin fills in to set up one of its accounts, from a client
// (the server passes it on: chatapi.Connector).
type Connector interface {
	Form(ctx context.Context) (Form, error)
}

// Form is a connector's form: the platform's name, a line of help, the
// fields; OAuth when its accounts may be authorized in a browser (the
// server runs it), ReadOnly when it sends nothing.
type Form struct {
	Platform string  `json:"platform"`
	Help     string  `json:"help,omitempty"`
	OAuth    bool    `json:"oauth,omitempty"`
	ReadOnly bool    `json:"readOnly,omitempty"`
	Fields   []Field `json:"fields,omitempty"`
}

// Field is a field of a form: the key it sets in Open's Settings, or with
// Credential in its Credentials (which the server keeps sealed and never
// shows back). Kind is text, url, secret, number, switch or choice.
type Field struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Kind       string   `json:"kind"`
	Required   bool     `json:"required,omitempty"`
	Default    string   `json:"default,omitempty"`
	Help       string   `json:"help,omitempty"`
	Advanced   bool     `json:"advanced,omitempty"`
	Credential bool     `json:"credential,omitempty"`
	Choices    []string `json:"choices,omitempty"`
}

// FormOf is a Connector answering form: what a connector's Definition
// implements.
type FormOf Form

func (thisRef FormOf) Form(context.Context) (Form, error) { return Form(thisRef), nil }

// Account is one bridge account's connection to its platform: a session
// of the connector, opened with Open.
type Account interface {
	// Describe tells what the platform can do and its limits.
	Describe(ctx context.Context) (Capabilities, error)
	// Next returns the events after the cursor, waiting up to the request's
	// wait for one (a long poll), and the cursor after them. The server
	// keeps the cursor once it has kept the events, so a crash anywhere
	// reads them again rather than losing them.
	Next(ctx context.Context, request NextRequest) (Batch, error)
	// Publish posts on the account; Reply answers a post, a comment or a
	// direct conversation. Txn is the server's ID for the send: a
	// platform that echoes the account's own posts back tells it again.
	Publish(ctx context.Context, post Post) (Published, error)
	Reply(ctx context.Context, reply Reply) (Published, error)
}

// Open is what a session is opened with.
type Open struct {
	// AccountID is the server's ID of the bridge account.
	AccountID string `json:"accountId"`
	// Settings and Credentials are the account's, as the admin set them
	// up; Cursor where reading stopped ("" from the start).
	Settings    map[string]string `json:"settings,omitempty"`
	Credentials map[string]string `json:"credentials,omitempty"`
	Cursor      string            `json:"cursor,omitempty"`
}

// Capabilities are what a platform can do, for the server's composer
// checks and queues.
type Capabilities struct {
	Platform string `json:"platform"`
	// MaxText is the most characters a post or a reply takes (0: no limit).
	MaxText int  `json:"maxText,omitempty"`
	DMs     bool `json:"dms,omitempty"`
	Edits   bool `json:"edits,omitempty"`
}

// NextRequest asks for the events after a cursor.
type NextRequest struct {
	Cursor string        `json:"cursor,omitempty"`
	Wait   time.Duration `json:"wait,omitempty"`
}

// Batch is events read, and the cursor after them.
type Batch struct {
	Events []Inbound `json:"events,omitempty"`
	Cursor string    `json:"cursor"`
}

// InboundKind names what an Inbound is.
type InboundKind string

const (
	// KindPost: a post of the account (one it published, or made on the
	// platform itself): a topic of the bridged channel.
	KindPost InboundKind = "post"
	// KindComment: a comment or reply on a post (Parent is the post's ID).
	KindComment InboundKind = "comment"
	// KindDM: a message of a direct conversation with the account (Parent
	// is the conversation's ID, Title its title).
	KindDM InboundKind = "dm"
	// KindMention: a post elsewhere mentioning the account: a topic of its
	// own.
	KindMention InboundKind = "mention"
	// KindEdit, KindDelete: an earlier event's ID changed or gone.
	KindEdit   InboundKind = "edit"
	KindDelete InboundKind = "delete"
)

// Inbound is something that happened on the platform, in the server's
// terms: no platform's types cross the contract.
type Inbound struct {
	Kind InboundKind `json:"kind"`
	// ID is the platform's ID of the post, comment or message; unique on
	// the account. Parent is the post or the conversation it is in.
	ID     string `json:"id"`
	Parent string `json:"parent,omitempty"`
	// Title names a post's or a conversation's topic; the server makes one
	// from the text when empty.
	Title  string    `json:"title,omitempty"`
	Author Author    `json:"author"`
	Text   string    `json:"text,omitempty"`
	At     time.Time `json:"at"`
	URL    string    `json:"url,omitempty"`
	// Txn is the server's ID of the send this is the echo of, when the
	// platform tells; the server also knows it by the ID Publish returned.
	Txn string `json:"txn,omitempty"`
}

// Author is who wrote an Inbound, on the platform.
type Author struct {
	ID     string `json:"id"`
	Handle string `json:"handle,omitempty"`
	Name   string `json:"name,omitempty"`
	// Self: the account itself (its own post, its own reply).
	Self bool `json:"self,omitempty"`
}

// Post is a post to publish.
type Post struct {
	Txn  string `json:"txn"`
	Text string `json:"text"`
}

// Reply is an answer to Parent: a post, a comment, a conversation.
type Reply struct {
	Txn    string `json:"txn"`
	Parent string `json:"parent"`
	Text   string `json:"text"`
}

// Published is what a post or a reply became on the platform.
type Published struct {
	ID  string `json:"id"`
	URL string `json:"url,omitempty"`
}
