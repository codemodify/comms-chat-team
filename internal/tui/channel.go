package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// The channel dialog (Alt+C): the channel open's name, purpose,
// notifications, archived, members (added by handle), leaving or joining,
// and the topic open resolved or reopened.
func (thisRef *TUI) showChannel() {
	channel := thisRef.current()
	if channel == nil {
		return
	}
	c := *channel
	var dialog *widgets.Dialog
	var rows []ui.Widget
	field := func(title string, input *widgets.Input) ui.Widget {
		label := widgets.NewLabel(title)
		label.SetWidth(ui.Cells(10))
		input.SetWidth(ui.Cells(48))
		return ui.Row(label, input)
	}
	name, purpose := widgets.NewInput("name"), widgets.NewInput("what the channel is for")
	name.SetText(c.Name)
	purpose.SetText(c.Purpose)
	if !c.Direct {
		rows = append(rows, field("Name", name), field("Purpose", purpose))
	}
	levels := make([]string, len(live.Levels))
	for i, level := range live.Levels {
		levels[i] = level.Words
	}
	notify := widgets.NewChoiceField(levels...)
	notify.SetValue(live.LevelIndex(thisRef.state.Prefs.Level(c.ID)))
	notifyLabel := widgets.NewLabel("Notifications")
	notifyLabel.SetTone(widgets.ToneAccent)
	rows = append(rows, notifyLabel, notify)
	archived := widgets.NewCheckbox("Archived: kept, read-only", c.Archived, nil)
	if !c.Direct {
		rows = append(rows, archived)
	}
	var members []string
	for _, id := range c.Members {
		members = append(members, thisRef.presenceMark(id)+" @"+thisRef.handles[id])
	}
	slices.Sort(members)
	list := widgets.NewLabel(fmt.Sprintf("Members (%d): %s", len(members), strings.Join(members, ", ")))
	list.SetWrap(true)
	rows = append(rows, list)
	var actions []ui.Widget
	if c.Member && !c.Direct {
		actions = append(actions, widgets.NewButton("Add members…", func() {
			dialog.Close()
			thisRef.addMembers(c)
		}), widgets.NewButton("Leave", func() {
			dialog.Close()
			thisRef.background(func(ctx context.Context) error { return thisRef.client.LeaveChannel(ctx, c.ID) }, "Not left", "You left #"+c.Name+".")
		}))
	}
	// The topic open: resolved or reopened here (no key of its own).
	if topic := thisRef.topicByID(thisRef.topic); topic != nil && c.Member {
		id, resolved, title := topic.ID, !topic.Resolved, topic.Title
		words := "Resolve topic"
		if topic.Resolved {
			words = "Reopen topic"
		}
		actions = append(actions, widgets.NewButton(words, func() {
			dialog.Close()
			thisRef.background(func(ctx context.Context) error {
				_, err := thisRef.client.UpdateTopic(ctx, chatapi.TopicUpdate{ID: id, Resolved: &resolved})
				return err
			}, "Not changed", map[bool]string{true: "Resolved: ", false: "Reopened: "}[resolved]+title)
		}))
	}
	if !c.Member && !c.Private {
		actions = append(actions, widgets.NewButton("Join", func() {
			dialog.Close()
			thisRef.join()
		}))
	}
	if len(actions) > 0 {
		row := ui.Row(actions...)
		row.SetGap(1)
		rows = append(rows, row)
	}
	save := func() {
		update := chatapi.ChannelUpdate{ID: c.ID}
		changed := false
		if typed := strings.TrimPrefix(strings.TrimSpace(name.Text()), "#"); !c.Direct && typed != "" && typed != c.Name {
			update.Name, changed = &typed, true
		}
		if typed := strings.TrimSpace(purpose.Text()); !c.Direct && typed != c.Purpose {
			update.Purpose, changed = &typed, true
		}
		if on := archived.Checked(); !c.Direct && on != c.Archived {
			update.Archived, changed = &on, true
		}
		level := live.Levels[max(notify.Index(), 0)].Level
		dialog.Close()
		client := thisRef.client
		thisRef.app.Go(func(ctx context.Context) {
			var err error
			if changed {
				_, err = client.UpdateChannel(ctx, update)
			}
			if err == nil && level != thisRef.state.Prefs.Level(c.ID) {
				err = client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: c.ID, Level: level})
			}
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Not saved: "+message(err), widgets.Failure)
				}
			})
		})
	}
	name.OnSubmit(func(string) { save() })
	purpose.OnSubmit(func(string) { save() })
	ok := widgets.NewButton("Save", save)
	ok.SetPrimary(true)
	content := ui.Column(rows...)
	content.SetGap(1)
	title := "#" + c.Name
	if c.Direct {
		title = "@" + thisRef.directName(channel)
	}
	dialog = widgets.ShowDialog(thisRef.app, title, content, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	if c.Direct {
		notify.Focus()
	} else {
		name.Focus()
	}
}

// addMembers asks for handles, and adds them to the channel.
func (thisRef *TUI) addMembers(c clientapi.Channel) {
	thisRef.askLine("Add to #"+c.Name, "@handle, @handle", "", func(typed string) {
		var ids, unknown []string
		for _, handle := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' }) {
			handle = strings.TrimPrefix(handle, "@")
			found := ""
			for id, h := range thisRef.handles {
				if strings.EqualFold(h, handle) {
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
			widgets.Notify(thisRef.app, "No one is "+strings.Join(unknown, ", "), widgets.Failure)
			return
		}
		thisRef.background(func(ctx context.Context) error {
			return thisRef.client.AddMembers(ctx, chatapi.Members{ChannelID: c.ID, UserIDs: ids})
		}, "Not added", fmt.Sprintf("Added %d to #%s.", len(ids), c.Name))
	})
}
