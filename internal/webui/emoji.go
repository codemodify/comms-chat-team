package webui

import (
	"encoding/json"
	"net/http"
	"sync"

	"goframework.io/desktop-ui-widgets/emoji"
)

// The page's emoji picker takes its emoji from goframework's table
// (desktop-ui-widgets/emoji, R271: Unicode's emoji-test.txt, the desktop
// UI's picker's), served once as JSON at /emoji.json: the groups in
// Unicode's order, each emoji's base form and its name. The page fetches
// it the first time a picker opens.

type emojiGroup struct {
	Name  string      `json:"name"`
	Emoji [][2]string `json:"emoji"` // [text, name]
}

var emojiTable = sync.OnceValue(func() []byte {
	var groups []emojiGroup
	for _, g := range emoji.Groups() {
		group := emojiGroup{Name: g.Name}
		for _, e := range g.Emoji() {
			group.Emoji = append(group.Emoji, [2]string{e.Text, e.Name})
		}
		groups = append(groups, group)
	}
	data, _ := json.Marshal(groups)
	return data
})

func serveEmoji(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(emojiTable())
}
