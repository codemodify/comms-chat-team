// Package mcp offers the org to AI agents over the Model Context Protocol:
// JSON-RPC 2.0 posted to one HTTP endpoint (MCP's Streamable HTTP
// transport, answered as JSON), an agent admitted by a device token of its
// user (a bot) as its bearer token and acting as that member: what it reads
// and writes, the core's permissions decide (design D4).
//
// The tools: list_channels, read_messages, search_messages, send_message,
// react, and my_mentions, the messages that mention the agent and that it
// has not read, read by asking.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	randomx "goframework.io/xtend-random"
)

// ProtocolVersion is the MCP revision this speaks.
const ProtocolVersion = "2025-06-18"

// Handler serves MCP for the org; version is the server's. A request from
// a web page (an Origin header) is refused unless its origin is one of
// those given, as MCP asks against DNS rebinding.
func Handler(c *core.Core, version string, origins []string) http.Handler {
	return &server{core: c, version: version, origins: origins}
}

type server struct {
	core    *core.Core
	version string
	origins []string
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (thisRef *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "MCP takes JSON-RPC posted", http.StatusMethodNotAllowed)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !slicesContains(thisRef.origins, origin) {
		http.Error(w, "this origin may not call MCP here", http.StatusForbidden)
		return
	}
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	actor, err := thisRef.core.Authenticate(r.Context(), strings.TrimSpace(token))
	if !found || err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="comms-chat-team"`)
		http.Error(w, "a device token is the bearer token", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var call request
	if err := json.Unmarshal(body, &call); err != nil || call.JSONRPC != "2.0" || call.Method == "" {
		writeJSON(w, response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32600, Message: "not a JSON-RPC 2.0 request"}})
		return
	}
	if len(call.ID) == 0 { // a notification: nothing to answer
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, failure := thisRef.handle(r.Context(), actor, call)
	answer := response{JSONRPC: "2.0", ID: call.ID, Result: result, Error: failure}
	if call.Method == "initialize" {
		w.Header().Set("Mcp-Session-Id", randomx.SortableID())
	}
	writeJSON(w, answer)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

func (thisRef *server) handle(ctx context.Context, actor core.Actor, call request) (any, *rpcError) {
	switch call.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "comms-chat-team", "version": thisRef.version},
			"instructions": "A team chat. Read with list_channels, read_messages, search_messages and my_mentions; " +
				"write with send_message and react. You act as your own member of the org.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(call.Params, &params); err != nil {
			return nil, &rpcError{Code: -32602, Message: "tools/call takes a name and arguments"}
		}
		text, err := thisRef.call(ctx, actor, params.Name, params.Arguments)
		if errors.Is(err, errUnknownTool) {
			return nil, &rpcError{Code: -32602, Message: err.Error()}
		}
		if err != nil {
			// A tool's failure is the tool's answer: the agent reads it.
			return toolResult(reason(err), true), nil
		}
		return toolResult(text, false), nil
	}
	return nil, &rpcError{Code: -32601, Message: "no method " + call.Method}
}

func toolResult(text string, failed bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": failed}
}

func reason(err error) string {
	text := err.Error()
	if at := strings.LastIndex(text, "chatapi: "); at >= 0 {
		return text[at+len("chatapi: "):]
	}
	return text
}

// schema is a tool's input: an object of string, number and boolean
// properties.
func schema(required []string, properties map[string]string) map[string]any {
	props := map[string]any{}
	for name, description := range properties {
		kind, text, _ := strings.Cut(description, ":")
		props[name] = map[string]any{"type": kind, "description": strings.TrimSpace(text)}
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

var tools = []map[string]any{
	{"name": "list_channels", "description": "The channels you see: name, purpose, whether you are in them, how many messages you have not read.",
		"inputSchema": schema(nil, map[string]string{})},
	{"name": "read_messages", "description": "A channel's latest messages, or a topic's or thread's, oldest first.",
		"inputSchema": schema([]string{"channel"}, map[string]string{
			"channel": "string: the channel's name, without #",
			"topic":   "string: a topic's or thread's title, to read only it",
			"limit":   "number: how many, 30 by default, 200 at most"})},
	{"name": "search_messages", "description": "Messages you may read that have the words; operators from:@handle, in:#channel, topic:\"title\", before:2026-11-03, after:2026-11-01.",
		"inputSchema": schema([]string{"query"}, map[string]string{"query": "string: words and operators"})},
	{"name": "send_message", "description": "Post a message to a channel you are in: to the channel, to a topic (made if new), or as a reply in the thread of a message.",
		"inputSchema": schema([]string{"channel", "text"}, map[string]string{
			"channel":   "string: the channel's name, without #",
			"text":      "string: the message, in markdown",
			"topic":     "string: a topic's title (a channel whose messages need one asks for it)",
			"thread_of": "string: the ID of a message to reply to in its thread",
			"public":    "boolean: in a channel bridged to a platform, meant for the platform; a person approves it first"})},
	{"name": "react", "description": "React to a message with an emoji, or take your reaction back.",
		"inputSchema": schema([]string{"message_id", "emoji"}, map[string]string{
			"message_id": "string: the message's ID",
			"emoji":      "string: 👍 or :name:",
			"remove":     "boolean: take it back"})},
	{"name": "my_mentions", "description": "The messages mentioning you that you have not read, now read: what asks for you.",
		"inputSchema": schema(nil, map[string]string{})},
}

var errUnknownTool = errors.New("no such tool")

// call runs a tool, its answer a text for the agent to read.
func (thisRef *server) call(ctx context.Context, actor core.Actor, name string, arguments json.RawMessage) (string, error) {
	var args struct {
		Channel  string `json:"channel"`
		Topic    string `json:"topic"`
		Limit    int    `json:"limit"`
		Query    string `json:"query"`
		Text     string `json:"text"`
		ThreadOf string `json:"thread_of"`
		Message  string `json:"message_id"`
		Emoji    string `json:"emoji"`
		Remove   bool   `json:"remove"`
		Public   *bool  `json:"public"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &args); err != nil {
			return "", fmt.Errorf("the arguments: %w", err)
		}
	}
	snapshot, err := thisRef.core.Snapshot(ctx, actor)
	if err != nil {
		return "", err
	}
	people := map[string]chatapi.User{}
	for _, user := range snapshot.Users {
		people[user.ID] = user
	}
	channelNamed := func(name string) (chatapi.Channel, error) {
		name = strings.TrimPrefix(strings.TrimSpace(name), "#")
		for _, channel := range snapshot.Channels {
			if strings.EqualFold(channel.Name, name) && !channel.Direct {
				return channel, nil
			}
		}
		return chatapi.Channel{}, fmt.Errorf("no channel #%s you see", name)
	}
	topicNamed := func(channel chatapi.Channel, title string) (chatapi.Topic, error) {
		topics, err := thisRef.core.Topics(ctx, actor, chatapi.TopicQuery{ChannelID: channel.ID, Limit: 1000})
		if err != nil {
			return chatapi.Topic{}, err
		}
		for _, topic := range topics {
			if strings.EqualFold(topic.Title, title) {
				return topic, nil
			}
		}
		return chatapi.Topic{}, fmt.Errorf("no topic %q in #%s", title, channel.Name)
	}
	line := func(m chatapi.Message) string {
		author := people[m.AuthorID]
		text := m.Text
		if m.Deleted {
			text = "(deleted)"
		}
		return fmt.Sprintf("[%s] %s @%s (%s): %s", m.ID, m.Created.Format(time.DateTime), author.Handle, author.Name, text)
	}

	switch name {
	case "list_channels":
		var out []string
		reads := map[string]int64{}
		for _, read := range snapshot.Reads {
			if read.TopicID == "" {
				reads[read.ChannelID] = read.LastReadSeq
			}
		}
		for _, channel := range snapshot.Channels {
			if channel.Direct {
				continue
			}
			member := slicesContains(channel.Members, actor.UserID)
			entry := fmt.Sprintf("#%s", channel.Name)
			if channel.Purpose != "" {
				entry += " — " + channel.Purpose
			}
			if member {
				entry += fmt.Sprintf(" (member; %d unread)", max(channel.LastSeq-reads[channel.ID], 0))
			} else {
				entry += " (not a member)"
			}
			out = append(out, entry)
		}
		if len(out) == 0 {
			return "No channels.", nil
		}
		return strings.Join(out, "\n"), nil

	case "read_messages":
		channel, err := channelNamed(args.Channel)
		if err != nil {
			return "", err
		}
		query := chatapi.HistoryQuery{ChannelID: channel.ID, Limit: min(max(args.Limit, 1), 200)}
		if args.Limit == 0 {
			query.Limit = 30
		}
		if args.Topic != "" {
			topic, err := topicNamed(channel, args.Topic)
			if err != nil {
				return "", err
			}
			query.TopicID = topic.ID
		}
		page, err := thisRef.core.History(ctx, actor, query)
		if err != nil {
			return "", err
		}
		var out []string
		for _, m := range page.Messages {
			out = append(out, line(m))
		}
		if len(out) == 0 {
			return "No messages.", nil
		}
		return strings.Join(out, "\n"), nil

	case "search_messages":
		results, err := thisRef.core.Search(ctx, actor, chatapi.SearchQuery{Query: args.Query, Limit: 50})
		if err != nil {
			return "", err
		}
		var out []string
		for _, hit := range results.Hits {
			where := ""
			for _, channel := range snapshot.Channels {
				if channel.ID == hit.Message.ChannelID {
					where = "#" + channel.Name + " "
				}
			}
			out = append(out, where+line(hit.Message))
		}
		if len(out) == 0 {
			return "Nothing found.", nil
		}
		return strings.Join(out, "\n"), nil

	case "send_message":
		channel, err := channelNamed(args.Channel)
		if err != nil {
			return "", err
		}
		out := chatapi.Outgoing{ChannelID: channel.ID, TopicTitle: strings.TrimSpace(args.Topic), ThreadOf: args.ThreadOf,
			Text: args.Text, Public: args.Public, ClientMsgID: "mcp:" + randomx.SortableID()}
		message, err := thisRef.core.Send(ctx, actor, out)
		if err != nil {
			return "", err
		}
		if message.AwaitingApproval {
			return "Posted " + line(message) + "\nIt awaits a person's approval before it goes to the platform.", nil
		}
		return "Posted " + line(message), nil

	case "react":
		message, err := thisRef.core.React(ctx, actor, chatapi.Reaction{MessageID: args.Message, Emoji: args.Emoji, Remove: args.Remove})
		if err != nil {
			return "", err
		}
		return "Done: " + line(message), nil

	case "my_mentions":
		var out []string
		for _, mention := range snapshot.Mentions {
			page, err := thisRef.core.History(ctx, actor, chatapi.HistoryQuery{ChannelID: mention.ChannelID, AfterSeq: mention.Seq - 1, Limit: 1})
			if err != nil || len(page.Messages) == 0 {
				continue
			}
			where := ""
			for _, channel := range snapshot.Channels {
				if channel.ID == mention.ChannelID {
					where = "#" + channel.Name + " "
				}
			}
			out = append(out, where+line(page.Messages[0]))
			if err := thisRef.core.MarkRead(ctx, actor, chatapi.ReadMark{ChannelID: mention.ChannelID, Seq: mention.Seq}); err != nil {
				return "", err
			}
		}
		if len(out) == 0 {
			return "Nothing mentions you that you have not read.", nil
		}
		return strings.Join(out, "\n"), nil
	}
	return "", fmt.Errorf("%w: %s", errUnknownTool, name)
}

func slicesContains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
