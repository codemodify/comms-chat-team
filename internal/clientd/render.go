package clientd

import (
	"github.com/codemodify/comms-chat-team/chatapi"
	markdown "goframework.io/codecs-text-markdown"
)

// render fills a message's HTML from its text, Markdown as GitHub reads
// it, its typed line endings line breaks (HardBreaks), safe: raw HTML shown
// as text, unsafe links emptied.
func render(message *chatapi.Message) {
	message.HTML = ""
	if message.Deleted || message.Text == "" {
		return
	}
	message.HTML = markdown.HTML(message.Text, markdown.GFM|markdown.HardBreaks, markdown.HTMLOptions{HTML: markdown.EscapeHTML})
}

func rendered(page chatapi.HistoryPage) chatapi.HistoryPage {
	for i := range page.Messages {
		render(&page.Messages[i])
	}
	return page
}
