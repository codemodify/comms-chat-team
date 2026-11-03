package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
)

func TestTools(t *testing.T) {
	ctx := context.Background()
	c, err := core.Open(":memory:", core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, ownerToken, err := c.Init(ctx, "Acme", core.NewUser{Handle: "ana", Name: "Ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, botToken, err := c.AddUser(ctx, core.NewUser{Handle: "helper", Name: "Helper", Role: chatapi.RoleBot}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := c.Authenticate(ctx, ownerToken)
	bot, _ := c.Authenticate(ctx, botToken)
	general, err := c.CreateChannel(ctx, owner, chatapi.NewChannel{Name: "general", Purpose: "Everything"})
	if err != nil {
		t.Fatal(err)
	}
	board, err := c.CreateChannel(ctx, owner, chatapi.NewChannel{Name: "board", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.JoinChannel(ctx, bot, general.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Send(ctx, owner, chatapi.Outgoing{ChannelID: general.ID, Text: "the deploy is at noon", ClientMsgID: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Send(ctx, owner, chatapi.Outgoing{ChannelID: general.ID, Text: "@helper what broke yesterday?", ClientMsgID: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Send(ctx, owner, chatapi.Outgoing{ChannelID: board.ID, Text: "secret deploy plans", ClientMsgID: "3"}); err != nil {
		t.Fatal(err)
	}

	endpoint := httptest.NewServer(Handler(c, "test", []string{"https://chat.example"}))
	defer endpoint.Close()
	id := 0
	call := func(token, method string, params any) (map[string]any, int) {
		t.Helper()
		id++
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		request, _ := http.NewRequest(http.MethodPost, endpoint.URL, bytes.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var answer map[string]any
		json.NewDecoder(response.Body).Decode(&answer)
		return answer, response.StatusCode
	}
	tool := func(name string, arguments map[string]any) (string, bool) {
		t.Helper()
		answer, _ := call(botToken, "tools/call", map[string]any{"name": name, "arguments": arguments})
		result, _ := answer["result"].(map[string]any)
		if result == nil {
			t.Fatalf("%s: %v", name, answer)
		}
		text := result["content"].([]any)[0].(map[string]any)["text"].(string)
		return text, result["isError"].(bool)
	}

	if _, status := call("cct_wrong", "initialize", map[string]any{}); status != http.StatusUnauthorized {
		t.Fatalf("a wrong token: %d", status)
	}
	for origin, want := range map[string]int{"http://evil.example": http.StatusForbidden, "https://chat.example": http.StatusOK} {
		request, _ := http.NewRequest(http.MethodPost, endpoint.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		request.Header.Set("Authorization", "Bearer "+botToken)
		request.Header.Set("Origin", origin)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("from %s: %d", origin, response.StatusCode)
		}
	}
	answer, _ := call(botToken, "initialize", map[string]any{"protocolVersion": ProtocolVersion})
	if answer["result"].(map[string]any)["protocolVersion"] != ProtocolVersion {
		t.Fatalf("initialize: %v", answer)
	}
	answer, _ = call(botToken, "tools/list", nil)
	if n := len(answer["result"].(map[string]any)["tools"].([]any)); n != len(tools) {
		t.Fatalf("tools/list: %d tools", n)
	}

	text, _ := tool("list_channels", nil)
	if !strings.Contains(text, "#general — Everything (member; 2 unread)") || strings.Contains(text, "board") {
		t.Fatalf("list_channels:\n%s", text)
	}
	text, _ = tool("read_messages", map[string]any{"channel": "#general"})
	if !strings.Contains(text, "@ana (Ana): the deploy is at noon") {
		t.Fatalf("read_messages:\n%s", text)
	}
	if text, failed := tool("read_messages", map[string]any{"channel": "board"}); !failed {
		t.Fatalf("read a private channel the agent is not in:\n%s", text)
	}
	text, _ = tool("search_messages", map[string]any{"query": "deploy"})
	if !strings.Contains(text, "noon") || strings.Contains(text, "secret") {
		t.Fatalf("search_messages:\n%s", text)
	}
	text, _ = tool("my_mentions", nil)
	if !strings.Contains(text, "what broke yesterday") {
		t.Fatalf("my_mentions:\n%s", text)
	}
	if text, _ = tool("my_mentions", nil); !strings.HasPrefix(text, "Nothing") {
		t.Fatalf("mentions read once are read:\n%s", text)
	}
	text, failed := tool("send_message", map[string]any{"channel": "general", "text": "nothing broke", "topic": "yesterday"})
	if failed || !strings.Contains(text, "@helper (Helper): nothing broke") {
		t.Fatalf("send_message:\n%s", text)
	}
	posted := strings.TrimPrefix(strings.SplitN(text, "]", 2)[0], "Posted [")
	if text, failed = tool("react", map[string]any{"message_id": posted, "emoji": "👍"}); failed {
		t.Fatalf("react:\n%s", text)
	}
	if text, failed = tool("send_message", map[string]any{"channel": "board", "text": "hi"}); !failed {
		t.Fatalf("posted to a channel the agent is not in:\n%s", text)
	}
	text, _ = tool("read_messages", map[string]any{"channel": "general", "topic": "yesterday"})
	if !strings.Contains(text, "nothing broke") || strings.Contains(text, "noon") {
		t.Fatalf("read a topic:\n%s", text)
	}
	if answer, _ := call(botToken, "tools/call", map[string]any{"name": "rm_rf"}); answer["error"] == nil {
		t.Fatalf("an unknown tool: %v", answer)
	}
}
