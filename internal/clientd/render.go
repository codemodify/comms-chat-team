package clientd

import (
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/chatmd"
	markdown "goframework.io/codecs-text-markdown"
)

// render fills a message's HTML from its text, Markdown as GitHub reads
// it, its typed line endings line breaks (chatmd), safe: raw HTML shown
// as text, unsafe links emptied.
func render(message *chatapi.Message) {
	message.HTML = ""
	if message.Deleted || message.Text == "" {
		return
	}
	message.HTML = markdown.HTML(chatmd.Breaks(message.Text), markdown.GFM, markdown.HTMLOptions{HTML: markdown.EscapeHTML})
}

func rendered(page chatapi.HistoryPage) chatapi.HistoryPage {
	for i := range page.Messages {
		render(&page.Messages[i])
	}
	return page
}
