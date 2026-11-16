package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// Admin › Bridges: a card per bridge (its channel and platform, its state:
// working, retrying, failing with the error and Fix, paused; what waits to
// send), Edit, Pause or Resume, Retry; New bridge. The editor, in four
// steps: the platform (the connectors the server found), the account (the
// connector's own form, credentials write-only, Mastodon's Authorize in the
// browser), the channel and how replies go by default, Test connection and
// Save; Remove bridge at its foot.

func (thisRef *GUI) adminBridges(page *widgets.FlexBox) {
	add := widgets.NewButton("New bridge…", func() { thisRef.bridgeEditor(nil) })
	add.Icon, add.Primary = style.IconPlus, true
	page.Add(widgets.NewRow(add))
	loading(thisRef, page, thisRef.client.Bridges, func(bridges []chatapi.Bridge) {
		if len(bridges) == 0 {
			page.Add(muted("No bridges yet. Bridge a channel to Mastodon, Bluesky or a web feed: its posts and replies come in as topics, your public replies go out."))
		}
		for _, b := range bridges {
			page.Add(thisRef.bridgeCard(b))
		}
	})
}

// bridgeState is a bridge's state in words, and its tone.
func bridgeState(b chatapi.Bridge) (string, widgets.LabelTone) {
	switch b.State {
	case chatapi.BridgeRetrying:
		return "Retrying", widgets.ToneWarning
	case chatapi.BridgeFailing:
		return "Failing", widgets.ToneDanger
	case chatapi.BridgePaused:
		return "Paused", widgets.ToneMuted
	}
	return "Working", widgets.ToneSuccess
}

func (thisRef *GUI) bridgeCard(b chatapi.Bridge) widget.Component {
	channel := "#" + channelName(thisRef.state, b.ChannelID)
	account := b.Settings["account"]
	for _, key := range []string{"handle", "instance", "url", "feed"} {
		if account == "" {
			account = b.Settings[key]
		}
	}
	title := widgets.NewLabel(channel + "  ⇄  " + platformName(b.Connector))
	title.Bold = true
	words, tone := bridgeState(b)
	state := widgets.NewLabel("● " + words)
	state.Tone, state.Bold = tone, true
	head := widgets.NewRow().WithGap(10).WithAlign(layout.AlignCenter)
	head.AddFlex(title, 1)
	head.Add(state)
	replies := "replies internal by default"
	if b.PublicDefault {
		replies = "replies public by default"
	}
	line := []string{replies}
	if account != "" {
		line = append([]string{account}, line...)
	}
	if !b.LastRead.IsZero() {
		line = append(line, "read "+live.Ago(b.LastRead, time.Now()))
	}
	line = append(line, fmt.Sprintf("%d waiting to send · %d failed", b.Queued, b.Failed))
	body := widgets.NewColumn(head, muted(strings.Join(line, " · "))).WithGap(6)
	if b.LastError != "" && b.State != chatapi.BridgeWorking {
		e := widgets.NewLabel(b.LastError)
		e.Tone, e.Wrap = tone, true
		body.Add(e)
	}
	buttons := widgets.NewRow().WithGap(8)
	edit := widgets.NewButton("Edit…", func() { thisRef.bridgeEditor(&b) })
	if b.State == chatapi.BridgeFailing {
		edit.Text, edit.Primary = "Fix…", true
	}
	buttons.Add(edit)
	pause := widgets.NewButton("Pause", nil)
	paused := b.State != chatapi.BridgePaused
	if !paused {
		pause.Text = "Resume"
	}
	id := b.ID
	pause.OnClick = func() {
		thisRef.plain(func(ctx context.Context) error {
			_, err := thisRef.client.PauseBridge(ctx, chatapi.BridgePause{ID: id, Paused: paused})
			return err
		}, "Not changed", "")
	}
	buttons.Add(pause)
	if b.Failed > 0 || b.State == chatapi.BridgeFailing {
		buttons.Add(widgets.NewButton("Retry", func() {
			thisRef.plain(func(ctx context.Context) error {
				_, err := thisRef.client.RetryBridge(ctx, id)
				return err
			}, "Not retried", "Sending again.")
		}))
	}
	body.Add(buttons)
	return widgets.NewBox(widgets.BackgroundSurfaceAlt, body).WithPadding(16, 12, 16, 12).WithRules(style.EdgeTop | style.EdgeBottom | style.EdgeLeft | style.EdgeRight)
}

// bridgeEditor makes a bridge (editing nil) or edits one.
func (thisRef *GUI) bridgeEditor(editing *chatapi.Bridge) {
	go func() {
		connectors, err := thisRef.client.Connectors(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Connectors: " + reason(err))
				return
			}
			if len(connectors) == 0 {
				thisRef.toast("The server found no connectors (bridge-* programs).")
				return
			}
			thisRef.bridgeForm(connectors, editing)
		})
	}()
}

// bridgeField is a form's control for a connector's field, and how to read
// it back.
type bridgeField struct {
	field chatapi.ConnectorField
	value func() (string, bool) // the value, and whether it was given
}

func (thisRef *GUI) bridgeForm(connectors []chatapi.Connector, editing *chatapi.Bridge) {
	at := 0
	if editing != nil {
		at = max(0, slices.IndexFunc(connectors, func(c chatapi.Connector) bool { return c.Name == editing.Connector }))
	}
	var names []string
	for _, c := range connectors {
		name := c.Platform
		if name == "" {
			name = platformName(c.Name)
		}
		names = append(names, name)
	}
	var cards []widgets.Choice
	for i, c := range connectors {
		icon, line := style.IconGlobe, c.Help
		if c.ReadOnly {
			icon = style.IconFeed
		}
		if line == "" {
			line = c.Name
		}
		if len([]rune(line)) > 60 {
			line = string([]rune(line)[:59]) + "…"
		}
		cards = append(cards, widgets.Choice{Icon: icon, Title: names[i], Line: line})
	}
	platformChoice := widgets.NewChoiceCards(cards, at, nil)
	platformChoice.Columns = min(3, len(cards))
	platformChoice.SetAccessibleName("Platform")
	if editing != nil {
		platformChoice.SetEnabled(false)
	}
	account := widgets.NewColumn().WithGap(10)
	var fields []bridgeField
	var credentialsRef string
	authorized := muted("")
	result := muted("")
	// the channel: an unbridged one, or a new one
	var choices []string
	var channelIDs []string
	for _, c := range thisRef.state.Channels {
		if c.Direct || c.Bridge != "" && (editing == nil || c.ID != editing.ChannelID) {
			continue
		}
		choices = append(choices, "#"+c.Name)
		channelIDs = append(channelIDs, c.ID)
	}
	choices = append(choices, "A new channel…")
	selected := len(choices) - 1
	if editing != nil {
		selected = max(0, slices.Index(channelIDs, editing.ChannelID))
	}
	channel := widgets.NewComboBox(choices, selected, nil)
	channel.SetAccessibleName("Channel")
	newName := widgets.NewTextField("", "the new channel's name", nil)
	newName.SetAccessibleName("New channel")
	newName.SetVisible(selected == len(choices)-1)
	channel.OnChange = func(i int) { newName.SetVisible(i == len(choices)-1); newName.RequestLayout() }
	public := 0
	if editing != nil && editing.PublicDefault {
		public = 1
	}
	replies := widgets.NewSegmented([]string{"Internal notes", "Public"}, public, nil)
	replies.SetAccessibleName("Replies by default")

	fillAccount := func() {
		account.ClearChildren()
		fields = fields[:0]
		c := connectors[platformChoice.Selected]
		if c.Help != "" {
			account.Add(muted(c.Help))
		}
		advanced := widgets.NewColumn().WithGap(10)
		for _, f := range c.Fields {
			field := f
			current := ""
			if editing != nil {
				current = editing.Settings[f.Key]
			}
			if current == "" {
				current = f.Default
			}
			label := f.Label
			if f.Required {
				label += " *"
			}
			var control widget.Component
			var value func() (string, bool)
			switch {
			case f.Kind == chatapi.FieldSecret || f.Credential:
				secret := widgets.NewSecretField("")
				if editing != nil && slices.Contains(editing.Credentials, f.Key) {
					secret = widgets.NewSecretField("Set · type to replace")
				}
				secret.SetAccessibleName(f.Label)
				control = secret
				value = func() (string, bool) {
					if secret.Empty() {
						return "", false
					}
					b := secret.Bytes()
					defer clear(b)
					return string(b), true
				}
			case f.Kind == chatapi.FieldSwitch:
				sw := widgets.NewSwitch(f.Label, current == "true", nil)
				control, label = sw, ""
				value = func() (string, bool) { return fmt.Sprint(sw.On), true }
			case f.Kind == chatapi.FieldChoice && len(f.Choices) > 0:
				combo := widgets.NewComboBox(f.Choices, max(0, slices.Index(f.Choices, current)), nil)
				combo.SetAccessibleName(f.Label)
				control = combo
				value = func() (string, bool) { return f.Choices[max(0, combo.Selected)], true }
			default:
				text := widgets.NewTextField(current, f.Default, nil)
				text.SetAccessibleName(f.Label)
				control = text
				value = func() (string, bool) { return strings.TrimSpace(text.Text), strings.TrimSpace(text.Text) != "" }
			}
			row := widget.Component(control)
			if label != "" {
				row = labelled(label, control)
			}
			holder := widgets.NewColumn(row).WithGap(2)
			if f.Help != "" {
				l := muted(f.Help)
				l.Scale = 0.88
				holder.Add(l)
			}
			if f.Advanced {
				advanced.Add(holder)
			} else {
				account.Add(holder)
			}
			fields = append(fields, bridgeField{field: field, value: value})
		}
		if len(c.Fields) == 0 {
			account.Add(muted("This connector describes no form: set it up with comms-chat-team-server bridge add."))
		}
		if c.OAuth {
			authorize := widgets.NewButton("Authorize in the browser…", nil)
			authorize.OnClick = func() {
				settings := map[string]string{}
				for _, f := range fields {
					if v, ok := f.value(); ok && !f.field.Credential && f.field.Kind != chatapi.FieldSecret {
						settings[f.field.Key] = v
					}
				}
				connector := c.Name
				thisRef.sensitive(func(ctx context.Context, reauth string) error {
					start, err := thisRef.client.StartBridgeAuthorize(ctx, clientapi.BridgeAuthorizeStart{Connector: connector, Settings: settings, Reauth: reauth, Open: true})
					if err != nil {
						return err
					}
					thisRef.post(func() { authorized.SetText("Finish in your browser… If none opened: " + start.URL) })
					done, err := thisRef.client.FinishBridgeAuthorize(ctx)
					if err != nil {
						return err
					}
					thisRef.post(func() {
						credentialsRef = done.Ref
						authorized.SetText("Authorized: Save keeps it (good for 15 minutes).")
						authorized.Tone = widgets.ToneSuccess
					})
					return nil
				}, "Not authorized", "")
			}
			account.Add(widgets.NewColumn(widgets.NewRow(authorize), authorized).WithGap(4))
		}
		if len(advanced.Children()) > 0 {
			account.Add(widgets.NewExpander("Advanced", false, advanced))
		}
		account.RequestLayout()
	}
	platformChoice.OnChange = func(int) { fillAccount() }
	fillAccount()

	// what the form says
	collect := func() (settings, credentials map[string]string, missing []string) {
		settings, credentials = map[string]string{}, map[string]string{}
		for _, f := range fields {
			v, ok := f.value()
			switch {
			case !ok && f.field.Required && !(editing != nil && slices.Contains(editing.Credentials, f.field.Key)) && credentialsRef == "":
				missing = append(missing, f.field.Label)
			case !ok:
			case f.field.Credential || f.field.Kind == chatapi.FieldSecret:
				credentials[f.field.Key] = v
			default:
				settings[f.field.Key] = v
			}
		}
		if len(credentials) == 0 {
			credentials = nil
		}
		return settings, credentials, missing
	}
	test := widgets.NewButton("Test connection", func() {
		settings, credentials, missing := collect()
		if len(missing) > 0 {
			result.SetText("Fill in " + strings.Join(missing, ", ") + " first.")
			return
		}
		probe := chatapi.BridgeTest{Connector: connectors[platformChoice.Selected].Name, Settings: settings, Credentials: credentials, CredentialsRef: credentialsRef}
		if editing != nil {
			probe.ID = editing.ID
		}
		result.SetText("Testing…")
		thisRef.sensitiveOr(credentials != nil || credentialsRef != "" || editing != nil && len(editing.Credentials) > 0, func(ctx context.Context, reauth string) error {
			probe.Reauth = reauth
			tested, err := thisRef.client.TestBridge(ctx, probe)
			thisRef.post(func() {
				if err != nil {
					result.SetText("It did not connect: " + reason(err))
					result.Tone = widgets.ToneDanger
					return
				}
				result.SetText(fmt.Sprintf("Connected to %s: posts up to %d characters, %d events read.", tested.Platform, tested.MaxText, tested.Events))
				result.Tone = widgets.ToneSuccess
			})
			return nil
		}, "Not tested", "")
	})
	step := func(n, title string, c widget.Component) widget.Component {
		l := widgets.NewLabel(n + "  " + title)
		l.Bold = true
		return widgets.NewColumn(l, c).WithGap(8)
	}
	body := widgets.NewColumn(
		step("1", "Platform", platformChoice),
		step("2", "Account", account),
		step("3", "Channel", widgets.NewColumn(channel, newName, muted("Its posts and conversations come in as topics."), labelled("Replies by default", replies)).WithGap(8)),
		step("4", "Check and save", widgets.NewColumn(widgets.NewRow(test), result).WithGap(6)),
	).WithGap(18)
	save := widgets.NewButton("Save", func() {
		settings, credentials, missing := collect()
		if len(missing) > 0 {
			result.SetText("Fill in " + strings.Join(missing, ", ") + " first.")
			return
		}
		connector := connectors[platformChoice.Selected].Name
		chosen, name := channel.Selected, channelSlug(newName.Text)
		if chosen == len(choices)-1 && name == "" {
			thisRef.focus(newName)
			return
		}
		isPublic := replies.Selected == 1
		ref := credentialsRef
		thisRef.close()
		thisRef.sensitiveOr(credentials != nil || ref != "" || editing != nil && len(editing.Credentials) > 0, func(ctx context.Context, reauth string) error {
			channelID := ""
			if chosen < len(channelIDs) {
				channelID = channelIDs[chosen]
			} else {
				made, err := thisRef.client.CreateChannel(ctx, chatapi.NewChannel{Name: name, Topics: chatapi.TopicsRequired})
				if err != nil {
					return err
				}
				channelID = made.ID
			}
			if editing == nil {
				_, err := thisRef.client.AddBridge(ctx, chatapi.NewBridge{ChannelID: channelID, Connector: connector, Settings: settings, Credentials: credentials,
					CredentialsRef: ref, PublicDefault: isPublic, Reauth: reauth})
				return err
			}
			update := chatapi.BridgeUpdate{ID: editing.ID, Settings: settings, Credentials: credentials, CredentialsRef: ref, PublicDefault: &isPublic, Reauth: reauth}
			if channelID != editing.ChannelID {
				update.ChannelID = &channelID
			}
			_, err := thisRef.client.UpdateBridge(ctx, update)
			return err
		}, "Not saved", "Bridge saved.")
	})
	save.Primary = true
	actions := []widget.Component{widgets.NewButton("Cancel", thisRef.close), save}
	title := "New bridge"
	if editing != nil {
		title = "Bridge of #" + channelName(thisRef.state, editing.ChannelID)
		id := editing.ID
		var remove *widgets.Button
		remove = widgets.NewButton("Remove bridge…", func() {
			thisRef.confirm(anchorOf(remove), "Remove the bridge?", fmt.Sprintf("The channel stays with its history; nothing more comes from or goes to %s. Messages waiting to send are dropped (%d).",
				platformName(editing.Connector), editing.Queued), "Remove", func() {
				thisRef.close()
				thisRef.plain(func(ctx context.Context) error { return thisRef.client.RemoveBridge(ctx, id) }, "Not removed", "Bridge removed.")
			})
		})
		actions = append([]widget.Component{remove}, actions...)
	}
	thisRef.dialog(title, widgets.NewWidthBox(560, widgets.NewHeightBox(520, widgets.NewScrollView(body))), platformChoice, actions...)
}
