package chatmd

import (
	"strings"
	"testing"

	markdown "goframework.io/codecs-text-markdown"
)

func TestBreaks(t *testing.T) {
	text := "first line\nsecond line\n\n```\ncode\nmore code\n```\n\n- one\n- two\n\n| a | b |\n|---|---|\n| 1 | 2 |"
	got := markdown.HTML(Breaks(text), markdown.GFM, markdown.HTMLOptions{})
	for _, want := range []string{"<p>first line<br />\nsecond line</p>", "<pre><code>code\nmore code\n</code></pre>", "<li>one</li>\n<li>two</li>", "<td>1</td>"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in:\n%s", want, got)
		}
	}
}

func TestFences(t *testing.T) {
	text := "````\n```\ninside\n````\nafter\nline"
	if got := Breaks(text); got != "````\n```\ninside\n````\nafter  \nline" {
		t.Fatalf("%q", got)
	}
}
