package clientd

import (
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestRender(t *testing.T) {
	for text, want := range map[string]string{
		"**bold** and `code`":            "<p><strong>bold</strong> and <code>code</code></p>\n",
		"<script>alert(1)</script> hi":   "&lt;script&gt;alert(1)&lt;/script&gt; hi\n",
		"[x](javascript:alert(1))":       `<p><a href="">x</a></p>` + "\n",
		"see https://example.com/a?b=1.": `<p>see <a href="https://example.com/a?b=1">https://example.com/a?b=1</a>.</p>` + "\n",
	} {
		m := chatapi.Message{Text: text}
		if render(&m); m.HTML != want {
			t.Errorf("%q: %q, not %q", text, m.HTML, want)
		}
	}
	deleted := chatapi.Message{Text: "gone", Deleted: true, HTML: "<p>gone</p>"}
	if render(&deleted); deleted.HTML != "" {
		t.Errorf("a deleted message's HTML: %q", deleted.HTML)
	}
}
