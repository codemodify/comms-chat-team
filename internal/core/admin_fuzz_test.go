package core

import (
	"bytes"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// FuzzInviteCode: a code as typed is read the same however it is typed
// (case, spaces, the prefix left out), and reading it again changes
// nothing.
func FuzzInviteCode(f *testing.F) {
	for _, seed := range []string{inviteCode(), "", " ", chatapi.InvitePrefix, "CCT-INV-ABC", "abc", "\x00", "cct-inv-cct-inv-x"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, typed string) {
		code := normalCode(typed)
		if normalCode(code) != code {
			t.Fatalf("read again: %q, then %q", code, normalCode(code))
		}
		if !strings.HasPrefix(code, chatapi.InvitePrefix) {
			t.Fatalf("no prefix: %q", code)
		}
		if !bytes.Equal(codeHash(typed), codeHash(" "+strings.ToUpper(typed)+"\n")) && strings.ToLower(strings.ToUpper(typed)) == strings.ToLower(typed) {
			t.Fatalf("%q in capitals is another code", typed)
		}
	})
}

// FuzzExportName: an export's name is its base name only, of the kind's
// file types, or refused; never a path.
func FuzzExportName(f *testing.F) {
	for _, seed := range []string{"export.zip", "../../etc/passwd", "a/b/c.tar.gz", "x.jsonl", "", ".", "..\\x.zip", "x.ZIP"} {
		f.Add("slack", seed)
		f.Add("mattermost", seed)
		f.Add("zulip", seed)
	}
	f.Fuzz(func(t *testing.T, kind, name string) {
		got, err := exportName(chatapi.ImportKind(kind), name)
		if err != nil {
			return
		}
		if strings.ContainsAny(got, "/\\") || got == "." || got == ".." || got == "" {
			t.Fatalf("%q made %q", name, got)
		}
	})
}

// FuzzPreviewMattermost: any .jsonl previews or is refused, never panics,
// and counts nothing below zero.
func FuzzPreviewMattermost(f *testing.F) {
	f.Add(`{"type":"version","version":1}
{"type":"team","team":{"name":"t"}}
{"type":"channel","channel":{"team":"t","name":"c"}}
{"type":"user","user":{"username":"ana"}}
{"type":"post","post":{"team":"t","channel":"c","user":"ana","message":"hi","replies":[{"message":"r"}]}}`)
	f.Add(`{"type":"post"}`)
	f.Add("not json")
	f.Add("")
	f.Fuzz(func(t *testing.T, export string) {
		handles, channels, messages, err := previewMattermost(strings.NewReader(export))
		if err != nil {
			return
		}
		if messages < 0 || len(handles) > strings.Count(export, "\n")+1 || len(channels) > strings.Count(export, "\n")+1 {
			t.Fatalf("counted %d people, %d channels, %d messages", len(handles), len(channels), messages)
		}
	})
}
