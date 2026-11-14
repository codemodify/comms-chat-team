package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
)

// channelSettings opens the channel open's settings: name, purpose,
// notifications, archived, members (added by handle), leaving or joining.
func (thisRef *GUI) channelSettings() {
	current := thisRef.current()
	if current == nil {
		return
	}
	c := *current
	body := widgets.NewColumn().WithGap(10)
	name := widgets.NewTextField(c.Name, "name", nil)
	name.SetAccessibleName("Channel name")
	purpose := widgets.NewTextField(c.Purpose, "what the channel is for", nil)
	purpose.SetAccessibleName("Purpose")
	var first widget.Component = name
	if !c.Direct {
		body.Add(widgets.NewLabel("Name"))
		body.Add(name)
		body.Add(widgets.NewLabel("Purpose"))
		body.Add(purpose)
	}
	words := make([]string, len(live.Levels))
	for i, level := range live.Levels {
		words[i] = level.Words
	}
	levels := widgets.NewRadioGroup(words, live.LevelIndex(thisRef.state.Prefs.Level(c.ID)), nil)
	body.Add(widgets.NewTitle("Notifications"))
	body.Add(levels)
	if c.Direct {
		first = levels
	}
	archived := widgets.NewCheckbox("Archived: kept, read-only", c.Archived, nil)
	if !c.Direct {
		body.Add(archived)
	}
	var members []string
	for _, id := range c.Members {
		members = append(members, live.Mark(thisRef.presence[id])+" @"+thisRef.handles[id].Handle)
	}
	slices.Sort(members)
	list := widgets.NewLabel(fmt.Sprintf("Members (%d): %s", len(members), strings.Join(members, ", ")))
	list.Wrap = true
	body.Add(list)
	actions := widgets.NewRow().WithGap(8)
	if c.Member && !c.Direct {
		actions.Add(widgets.NewButton("Add members…", func() {
			thisRef.close()
			thisRef.addMembers(c.ID, c.Name)
		}))
		actions.Add(widgets.NewButton("Leave", func() {
			thisRef.close()
			thisRef.background(func(ctx context.Context) error { return thisRef.client.LeaveChannel(ctx, c.ID) }, "Not left", "You left #"+c.Name+".")
		}))
	}
	if !c.Member && !c.Private {
		actions.Add(widgets.NewButton("Join", func() {
			thisRef.close()
			thisRef.join()
		}))
	}
	body.Add(actions)
	save := func() {
		update := chatapi.ChannelUpdate{ID: c.ID}
		changed := false
		if typed := strings.TrimPrefix(strings.TrimSpace(name.Text), "#"); !c.Direct && typed != "" && typed != c.Name {
			update.Name, changed = &typed, true
		}
		if typed := strings.TrimSpace(purpose.Text); !c.Direct && typed != c.Purpose {
			update.Purpose, changed = &typed, true
		}
		if on := archived.Checked; !c.Direct && on != c.Archived {
			update.Archived, changed = &on, true
		}
		level := live.Levels[max(levels.Selected(), 0)].Level
		was := thisRef.state.Prefs.Level(c.ID)
		thisRef.close()
		thisRef.background(func(ctx context.Context) error {
			if changed {
				if _, err := thisRef.client.UpdateChannel(ctx, update); err != nil {
					return err
				}
			}
			if level != was {
				return thisRef.client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: c.ID, Level: level})
			}
			return nil
		}, "Not saved", "")
	}
	name.OnSubmit = func(string) { save() }
	purpose.OnSubmit = func(string) { save() }
	title := "# " + c.Name
	if c.Direct {
		title = "@ " + thisRef.directName(current)
	}
	thisRef.dialog(title, body, first, widgets.NewButton("Cancel", thisRef.close), widgets.NewButton("Save", save))
}

// addMembers asks for handles, and adds them to the channel.
func (thisRef *GUI) addMembers(channelID, channelName string) {
	thisRef.ask("Add to #"+channelName, "Their handles: @ana, @bob", "Add", func(typed string) {
		var ids, unknown []string
		for _, handle := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' }) {
			handle = strings.TrimPrefix(handle, "@")
			found := ""
			for id, user := range thisRef.handles {
				if strings.EqualFold(user.Handle, handle) {
					found = id
				}
			}
			if found == "" {
				unknown = append(unknown, "@"+handle)
				continue
			}
			ids = append(ids, found)
		}
		if len(unknown) > 0 {
			thisRef.toast("No one is " + strings.Join(unknown, ", "))
			return
		}
		thisRef.background(func(ctx context.Context) error {
			return thisRef.client.AddMembers(ctx, chatapi.Members{ChannelID: channelID, UserIDs: ids})
		}, "Not added", fmt.Sprintf("Added %d to #%s.", len(ids), channelName))
	})
}

// --- presence and typing (clientapi.LiveUI)

// Presence is told who is there: the direct conversations, the channel
// settings' members and the status bar show it.
func (thisRef *GUI) Presence(list []chatapi.Presence) {
	thisRef.post(func() {
		thisRef.presence = live.PresenceOf(list)
		thisRef.channelList.Invalidate()
		thisRef.drawStatus()
	})
}

// Typing is told who is typing: the line above the composer says it for
// the conversation open.
func (thisRef *GUI) Typing(list []chatapi.Typing) {
	thisRef.post(func() {
		thisRef.typing = list
		thisRef.drawTyping()
	})
}

func (thisRef *GUI) drawTyping() {
	text := live.TypingLine(thisRef.typing, thisRef.channel, thisRef.topic, func(id string) string { return "@" + thisRef.handles[id].Handle })
	if text == thisRef.typingLine.Text {
		return
	}
	thisRef.typingLine.SetText(text)
	thisRef.typingLine.RequestLayout()
}

// typed tells the daemon the user is typing, every half of
// chatapi.TypingFor at most.
func (thisRef *GUI) typed(text string) {
	c := thisRef.current()
	if text == "" || c == nil || !c.Member || time.Since(thisRef.lastTyping) < chatapi.TypingFor/2 {
		return
	}
	thisRef.lastTyping = time.Now()
	typing := chatapi.Typing{ChannelID: c.ID, TopicID: thisRef.topic}
	go thisRef.client.Typing(thisRef.ctx, typing)
}
