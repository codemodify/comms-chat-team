package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// Admin (the owner, 2026-11-16: the TUI and WUI get the GUI's admin
// features; the TUI's in its Settings, no key of its own): Settings (Ctrl+,)
// shows admins and owners Admin's pages after the account's, as the GUI's
// Admin page has them: People, Invites, Roles, Groups, Channels, Bridges,
// Imports (owners), Agents, Server. Each is a dialog of rows, a line and
// its buttons, over the client daemon's admin calls; Back to Settings
// returns. The sensitive changes ask the password again first; the grant is
// kept for its five minutes.

var adminSections = []struct{ key, title string }{
	{"people", "People"}, {"invites", "Invites"}, {"roles", "Roles"}, {"groups", "Groups"}, {"channels", "Channels"},
	{"bridges", "Bridges"}, {"imports", "Imports"}, {"agents", "Agents"}, {"server", "Server"},
}

func (thisRef *TUI) adminSection(key string) {
	switch key {
	case "people":
		thisRef.adminPeople()
	case "invites":
		thisRef.adminInvites()
	case "roles":
		thisRef.adminRoles()
	case "groups":
		thisRef.adminGroups()
	case "channels":
		thisRef.adminChannels()
	case "bridges":
		thisRef.adminBridges()
	case "imports":
		thisRef.adminImports()
	case "agents":
		thisRef.adminAgents()
	case "server":
		thisRef.adminServer()
	}
}

// adminRow is a row of a section: its line, and its buttons.
type adminRow struct {
	text    string
	buttons []*widgets.Button
}

// rowsDialog opens a section's dialog: its intro, its rows (scrolled when
// they are more than the screen holds), the buttons under them, and
// Back to Settings.
func (thisRef *TUI) rowsDialog(title, intro string, rows []adminRow, empty string, buttons ...*widgets.Button) *widgets.Dialog {
	return thisRef.listDialog(title, intro, rows, empty, "Back to Settings", thisRef.showAccount, buttons...)
}

// listDialog is a dialog of rows (a line, its buttons), scrolled when they
// are more than the screen holds, the buttons under them, a button back to
// where it came from, and Close.
func (thisRef *TUI) listDialog(title, intro string, rows []adminRow, empty, backTitle string, back func(), buttons ...*widgets.Button) *widgets.Dialog {
	var dialog *widgets.Dialog
	var lines []ui.Widget
	if intro != "" {
		label := widgets.NewLabel(intro)
		label.SetWrap(true)
		label.SetWidth(ui.Cells(76))
		label.SetTone(widgets.ToneMuted)
		lines = append(lines, label)
	}
	var first ui.Widget
	for _, row := range rows {
		label := widgets.NewLabel(row.text)
		label.SetWidth(ui.Cells(52))
		label.SetTruncate(widgets.TruncateEnd)
		children := []ui.Widget{label}
		for _, button := range row.buttons {
			press := button
			children = append(children, press)
			if first == nil {
				first = press
			}
		}
		line := ui.Row(children...)
		line.SetGap(1)
		lines = append(lines, line)
	}
	if len(rows) == 0 && empty != "" {
		label := widgets.NewLabel(empty)
		label.SetTone(widgets.ToneMuted)
		lines = append(lines, label)
	}
	content := ui.Column(lines...)
	content.SetGap(1)
	backButton := widgets.NewButton(backTitle, func() { dialog.Close(); back() })
	all := append(append([]*widgets.Button{}, buttons...), backButton, widgets.NewButton("Close", func() { dialog.Close() }))
	dialog = widgets.ShowDialog(thisRef.app, title, widgets.NewScrollView(content), all...)
	dialog.OnCancel(func() { dialog.Close() })
	if len(buttons) > 0 {
		buttons[0].Focus()
	} else if f, ok := first.(interface{ Focus() }); ok {
		f.Focus()
	}
	return dialog
}

// reading reads in the background, then fills a section with what came.
func reading[T any](tui *TUI, what string, read func(ctx context.Context) (T, error), fill func(T)) {
	tui.app.Go(func(ctx context.Context) {
		got, err := read(ctx)
		tui.app.Do(func() {
			if err != nil {
				widgets.Notify(tui.app, what+": "+message(err), widgets.Failure)
				return
			}
			fill(got)
		})
	})
}

// sensitive runs an admin change that asks the password again: the grant
// kept while it lasts, else asked first; again when the server wants it.
func (thisRef *TUI) sensitive(change func(ctx context.Context, reauth string) error, failed, done string, then func()) {
	if thisRef.grant.Token != "" && time.Until(thisRef.grant.Expires) > 15*time.Second {
		thisRef.adminRun(thisRef.grant.Token, change, failed, done, then)
		return
	}
	thisRef.askSecrets("Confirm it's you: your password (it holds for five minutes)", "Continue", []string{"Your password"}, func(secrets []string) {
		thisRef.app.Go(func(ctx context.Context) {
			grant, err := thisRef.client.Reauthenticate(ctx, chatapi.Reauth{Password: secrets[0]})
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Not confirmed: "+message(err), widgets.Failure)
					return
				}
				thisRef.grant = grant
				thisRef.adminRun(grant.Token, change, failed, done, then)
			})
		})
	})
}

// plain runs an admin change needing no confirmation (asked if the server
// wants one after all).
func (thisRef *TUI) plain(change func(ctx context.Context) error, failed, done string, then func()) {
	thisRef.adminRun("", func(ctx context.Context, _ string) error { return change(ctx) }, failed, done, then)
}

func (thisRef *TUI) adminRun(token string, change func(ctx context.Context, reauth string) error, failed, done string, then func()) {
	thisRef.app.Go(func(ctx context.Context) {
		err := change(ctx, token)
		thisRef.app.Do(func() {
			switch {
			case errors.Is(err, chatapi.ErrReauth):
				thisRef.grant = chatapi.ReauthGrant{}
				thisRef.sensitive(change, failed, done, then)
			case err != nil:
				widgets.Notify(thisRef.app, failed+": "+message(err), widgets.Failure)
			default:
				if done != "" {
					widgets.Notify(thisRef.app, done, widgets.Success)
				}
				if then != nil {
					then()
				}
			}
		})
	})
}

// shownOnce shows a secret (an invite's code, a token) that is shown only
// now, and an extra line (the agent's `claude mcp add`).
func (thisRef *TUI) shownOnce(title, what, secret, extra string) {
	var dialog *widgets.Dialog
	about := widgets.NewLabel(what)
	about.SetWrap(true)
	about.SetWidth(ui.Cells(72))
	lines := []ui.Widget{about}
	value := widgets.NewInput("")
	value.SetText(secret)
	value.SetWidth(ui.Cells(72))
	lines = append(lines, value)
	if extra != "" {
		line := widgets.NewLabel(extra)
		line.SetWrap(true)
		line.SetWidth(ui.Cells(72))
		lines = append(lines, line)
	}
	content := ui.Column(lines...)
	content.SetGap(1)
	done := widgets.NewButton("Done", func() { dialog.Close() })
	done.SetPrimary(true)
	dialog = widgets.ShowDialog(thisRef.app, title, content, done)
	value.Focus()
}

// confirmAction asks before a change nothing undoes.
// Every one asks before something is lost or taken away (a leave, a
// remove, a delete, a deactivate), so Cancel is the default (R211, the
// owner 2026-11-20): the focus on it as it opens, pressed by an Enter; the
// action keeps its accent (the owner's answer, 2026-11-20). proceed is a
// question that loses nothing (an import), its action the default.
func (thisRef *TUI) confirmAction(title, text, action string, run func()) {
	thisRef.question(title, text, action, true, run)
}

func (thisRef *TUI) proceed(title, text, action string, run func()) {
	thisRef.question(title, text, action, false, run)
}

func (thisRef *TUI) question(title, text, action string, cancelDefault bool, run func()) {
	label := widgets.NewLabel(text)
	label.SetWrap(true)
	label.SetWidth(ui.Cells(64))
	var dialog *widgets.Dialog
	ok := widgets.NewButton(action, func() { dialog.Close(); run() })
	cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
	ok.SetPrimary(true) // the action keeps its accent (the owner, 2026-11-20)
	first := ok
	if cancelDefault {
		first = cancel
		ok.SetDefault(false)
	}
	first.SetDefault(true)
	dialog = widgets.ShowDialog(thisRef.app, title, label, cancel, ok)
	first.Focus()
}

func roleName(r chatapi.Role) string {
	if r == "" {
		return "Member"
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

func personStatus(p chatapi.Person) string {
	switch {
	case p.Deactivated:
		return "deactivated"
	case p.LastSeen.IsZero():
		return "never seen"
	}
	return "seen " + live.Ago(p.LastSeen, time.Now())
}

// --- People

func (thisRef *TUI) adminPeople() {
	reading(thisRef, "People", thisRef.client.People, func(people []chatapi.Person) {
		var rows []adminRow
		var dialog *widgets.Dialog
		for _, p := range people {
			person := p
			rows = append(rows, adminRow{fmt.Sprintf("@%s · %s · %s · %s", p.Handle, p.Name, roleName(p.Role), personStatus(p)),
				[]*widgets.Button{widgets.NewButton("Manage…", func() { dialog.Close(); thisRef.managePerson(person) })}})
		}
		invite := widgets.NewButton("Invite people…", func() { dialog.Close(); thisRef.createInvite() })
		dialog = thisRef.rowsDialog("People", "Everyone in the org but the bridged platforms' people. Manage… changes a role, signs devices out, sets a password, deactivates.",
			rows, "No one yet.", invite)
	})
}

var givenRoles = []chatapi.Role{chatapi.RoleOwner, chatapi.RoleAdmin, chatapi.RoleMember, chatapi.RoleGuest, chatapi.RoleBot}

func (thisRef *TUI) managePerson(p chatapi.Person) {
	reading(thisRef, "Devices", func(ctx context.Context) ([]chatapi.Device, error) { return thisRef.client.UserDevices(ctx, p.ID) }, func(devices []chatapi.Device) {
		var dialog *widgets.Dialog
		names := make([]string, len(givenRoles))
		chosen := 2
		for i, r := range givenRoles {
			names[i] = roleName(r)
			if r == p.Role {
				chosen = i
			}
		}
		roles := widgets.NewRadioGroup(names, chosen, nil)
		reopen := func() { thisRef.adminPeople() }
		saveRole := widgets.NewButton("Save role", func() {
			role := givenRoles[roles.Selected()]
			if role == p.Role {
				return
			}
			dialog.Close()
			update := chatapi.UserUpdate{ID: p.ID, Role: &role}
			change := func(ctx context.Context, reauth string) error {
				update.Reauth = reauth
				_, err := thisRef.client.UpdateUser(ctx, update)
				return err
			}
			if role.Admin() || p.Role.Admin() {
				thisRef.sensitive(change, "Role not changed", "@"+p.Handle+" is "+roleName(role)+" now.", reopen)
			} else {
				thisRef.adminRun("", change, "Role not changed", "@"+p.Handle+" is "+roleName(role)+" now.", reopen)
			}
		})
		lines := []ui.Widget{widgets.NewLabel(fmt.Sprintf("@%s, %s · %s · %d devices · password %s · two-step %s", p.Handle, p.Name, personStatus(p), p.Devices,
			map[bool]string{true: "set", false: "none"}[p.Password], map[bool]string{true: "on", false: "off"}[p.TwoStep])),
			widgets.NewLabel("Role"), roles, saveRole}
		if len(devices) == 0 {
			lines = append(lines, widgets.NewLabel("No device signed in."))
		}
		for _, d := range devices {
			device := d
			label := widgets.NewLabel(fmt.Sprintf("%s · signed in %s · seen %s", d.Name, d.Created.Local().Format("2006-01-02"), live.Ago(d.LastSeen, time.Now())))
			label.SetWidth(ui.Cells(56))
			row := ui.Row(label, widgets.NewButton("Sign out", func() {
				dialog.Close()
				// asked first (the owner, 2026-11-20), as one's own devices are
				thisRef.confirmAction("Sign "+device.Name+" out?", "It needs to sign in again.", "Sign out", func() {
					thisRef.plain(func(ctx context.Context) error {
						return thisRef.client.RevokeUserDevice(ctx, chatapi.UserDevice{UserID: p.ID, DeviceID: device.ID})
					}, "Not signed out", "That device is signed out.", nil)
				})
			}))
			row.SetGap(1)
			lines = append(lines, row)
		}
		var actions []ui.Widget
		if p.Role == chatapi.RoleBot {
			actions = append(actions, widgets.NewButton("Issue a token…", func() { dialog.Close(); thisRef.issueToken(p.User) }))
		} else {
			actions = append(actions, widgets.NewButton("Set a password…", func() {
				dialog.Close()
				thisRef.askSecrets("A password for @"+p.Handle, "Set", []string{"New password", "Again"}, func(secrets []string) {
					if secrets[0] != secrets[1] {
						widgets.Notify(thisRef.app, "The two were not the same.", widgets.Failure)
						return
					}
					thisRef.sensitive(func(ctx context.Context, reauth string) error {
						return thisRef.client.SetUserPassword(ctx, chatapi.UserPassword{UserID: p.ID, New: secrets[0], Reauth: reauth})
					}, "Password not set", "@"+p.Handle+"'s password is set.", nil)
				})
			}))
		}
		if p.ID != thisRef.state.Me.ID {
			word := "Deactivate…"
			if p.Deactivated {
				word = "Reactivate"
			}
			actions = append(actions, widgets.NewButton(word, func() {
				dialog.Close()
				off := !p.Deactivated
				change := func(ctx context.Context, reauth string) error {
					_, err := thisRef.client.UpdateUser(ctx, chatapi.UserUpdate{ID: p.ID, Deactivated: &off, Reauth: reauth})
					return err
				}
				if !off {
					thisRef.adminRun("", change, "Not reactivated", "@"+p.Handle+" is active again.", reopen)
					return
				}
				thisRef.confirmAction("Deactivate @"+p.Handle+"?", "Every device of theirs is signed out at once, and they cannot sign in until reactivated.", "Deactivate", func() {
					if p.Role.Admin() {
						thisRef.sensitive(change, "Not deactivated", "@"+p.Handle+" is deactivated.", reopen)
					} else {
						thisRef.adminRun("", change, "Not deactivated", "@"+p.Handle+" is deactivated.", reopen)
					}
				})
			}))
		}
		bar := ui.Row(actions...)
		bar.SetGap(1)
		lines = append(lines, bar)
		content := ui.Column(lines...)
		content.SetGap(1)
		dialog = widgets.ShowDialog(thisRef.app, p.Name, content,
			widgets.NewButton("Back to People", func() { dialog.Close(); reopen() }))
		roles.Focus()
	})
}

// --- Invites

func (thisRef *TUI) adminInvites() {
	reading(thisRef, "Invites", thisRef.client.Invites, func(invites []chatapi.Invite) {
		var rows []adminRow
		var dialog *widgets.Dialog
		now := time.Now()
		for _, i := range invites {
			invite := i
			state := fmt.Sprintf("%d/%d used, until %s", i.Used, i.Uses, i.Expires.Local().Format("2006-01-02 15:04"))
			switch {
			case i.Revoked:
				state = "revoked"
			case i.Used >= i.Uses:
				state = "spent"
			case !now.Before(i.Expires):
				state = "expired"
			}
			title := roleName(i.Role)
			if i.Handle != "" {
				title += " · @" + i.Handle
			}
			var buttons []*widgets.Button
			if i.Open(now) {
				buttons = append(buttons, widgets.NewButton("Revoke", func() {
					dialog.Close()
					thisRef.plain(func(ctx context.Context) error { return thisRef.client.RevokeInvite(ctx, invite.ID) }, "Not revoked", "The invite is revoked.", thisRef.adminInvites)
				}))
			}
			rows = append(rows, adminRow{title + " · " + state, buttons})
		}
		create := widgets.NewButton("Create invite…", func() { dialog.Close(); thisRef.createInvite() })
		dialog = thisRef.rowsDialog("Invites", "People come in by invite: a code, shown once, that makes their account on the sign-in screen (I have an invite…). Tokens stay for bots (Agents).",
			rows, "No invites yet.", create)
	})
}

func (thisRef *TUI) createInvite() {
	roles := []chatapi.Role{chatapi.RoleMember, chatapi.RoleGuest, chatapi.RoleAdmin}
	role := widgets.NewRadioGroup([]string{"Member", "Guest", "Admin"}, 0, nil)
	lengths := []time.Duration{24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour}
	length := widgets.NewRadioGroup([]string{"1 day", "7 days", "30 days"}, 1, nil)
	uses := widgets.NewInput("1")
	uses.SetText("1")
	uses.SetWidth(ui.Cells(8))
	handle := widgets.NewInput("their handle (optional, one use only)")
	handle.SetWidth(ui.Cells(40))
	var dialog *widgets.Dialog
	create := widgets.NewButton("Create", func() {
		n, err := strconv.Atoi(strings.TrimSpace(uses.Text()))
		if err != nil || n < 1 {
			widgets.Notify(thisRef.app, "Uses: a number, 1 or more.", widgets.Failure)
			return
		}
		invite := chatapi.NewInvite{Role: roles[role.Selected()], Expires: lengths[length.Selected()], Uses: n, Handle: strings.TrimPrefix(strings.TrimSpace(handle.Text()), "@")}
		dialog.Close()
		var created chatapi.InviteCreated
		change := func(ctx context.Context, reauth string) error {
			invite.Reauth = reauth
			var err error
			created, err = thisRef.client.CreateInvite(ctx, invite)
			return err
		}
		show := func() {
			thisRef.shownOnce("Invite code", fmt.Sprintf("Give this code to the person (%s, %d use(s), until %s). It is shown only now; they redeem it on the sign-in screen with I have an invite….",
				roleName(created.Invite.Role), created.Invite.Uses, created.Invite.Expires.Local().Format("2006-01-02 15:04")), created.Code, "")
		}
		if invite.Role == chatapi.RoleAdmin {
			thisRef.sensitive(change, "No invite made", "", show)
		} else {
			thisRef.adminRun("", change, "No invite made", "", show)
		}
	})
	create.SetPrimary(true)
	field := func(title string, w ui.Widget) ui.Widget {
		label := widgets.NewLabel(title)
		label.SetWidth(ui.Cells(14))
		row := ui.Row(label, w)
		row.SetGap(1)
		return row
	}
	content := ui.Column(field("Role", role), field("Good for", length), field("Uses", uses), field("Handle", handle))
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Create an invite", content, widgets.NewButton("Cancel", func() { dialog.Close() }), create)
	create.Focus() // Enter makes the default invite; Shift+Tab reaches the fields
}

// --- Roles

func (thisRef *TUI) adminRoles() {
	count := map[chatapi.Role]int{}
	for _, u := range thisRef.state.Users {
		count[u.Role]++
	}
	var rows []adminRow
	for _, r := range []struct {
		role chatapi.Role
		does string
	}{
		{chatapi.RoleOwner, "everything an admin does; makes or unmakes owners; imports"},
		{chatapi.RoleAdmin, "manages people, invites, channels, groups, bridges, the org"},
		{chatapi.RoleMember, "joins public channels, makes channels and direct messages"},
		{chatapi.RoleGuest, "sees only the channels they are added to"},
		{chatapi.RoleBot, "an agent: signs in with a token, over MCP or the API"},
		{chatapi.RoleContact, "a bridged platform's person: never signs in"},
	} {
		rows = append(rows, adminRow{fmt.Sprintf("%s (%d): %s", roleName(r.role), count[r.role], r.does), nil})
	}
	thisRef.rowsDialog("Roles", "The roles are fixed; People changes who holds which.", rows, "")
}

// --- Groups

func (thisRef *TUI) adminGroups() {
	var rows []adminRow
	var dialog *widgets.Dialog
	for _, g := range thisRef.state.Groups {
		group := g
		n := 0
		for _, c := range thisRef.state.Channels {
			if c.GroupID == g.ID {
				n++
			}
		}
		rows = append(rows, adminRow{fmt.Sprintf("%s · %d %s · %s", g.Name, n, plural(n, "channel", "channels"), g.Description), []*widgets.Button{
			widgets.NewButton("Rename", func() {
				dialog.Close()
				thisRef.askLine("Rename "+group.Name, "name", group.Name, func(name string) {
					thisRef.plain(func(ctx context.Context) error {
						_, err := thisRef.client.UpdateGroup(ctx, chatapi.GroupUpdate{ID: group.ID, Name: &name})
						return err
					}, "Not renamed", "Renamed.", thisRef.adminGroupsLater)
				})
			}),
			widgets.NewButton("Delete", func() {
				dialog.Close()
				thisRef.confirmAction("Delete "+group.Name+"?", "Its channels move to the top level; nothing else changes.", "Delete", func() {
					thisRef.plain(func(ctx context.Context) error { return thisRef.client.DeleteGroup(ctx, group.ID) }, "Not deleted", group.Name+" is deleted.", thisRef.adminGroupsLater)
				})
			}),
		}})
	}
	add := widgets.NewButton("New group…", func() {
		dialog.Close()
		thisRef.askLine("New group", "name", "", func(name string) {
			thisRef.plain(func(ctx context.Context) error {
				_, err := thisRef.client.CreateGroup(ctx, chatapi.NewGroup{Name: name})
				return err
			}, "No group made", name+" is made.", thisRef.adminGroupsLater)
		})
	})
	dialog = thisRef.rowsDialog("Groups", "A group gathers channels under its name in everyone's sidebar.", rows, "No groups yet.", add)
}

// adminGroupsLater reopens Groups once the state has the change.
func (thisRef *TUI) adminGroupsLater() {
	thisRef.app.Go(func(ctx context.Context) {
		sleep(ctx, 400*time.Millisecond)
		thisRef.app.Do(thisRef.adminGroups)
	})
}

// --- Channels

func (thisRef *TUI) adminChannels() {
	reading(thisRef, "Channels", func(ctx context.Context) ([]chatapi.DirectoryEntry, error) {
		return thisRef.client.Directory(ctx, chatapi.DirectoryQuery{All: true, Archived: true})
	}, func(entries []chatapi.DirectoryEntry) {
		var rows []adminRow
		var dialog *widgets.Dialog
		for _, e := range entries {
			entry := e
			bits := []string{fmt.Sprintf("%d %s", e.Members, plural(e.Members, "member", "members"))}
			if e.Channel.Private {
				bits = append(bits, "private")
			}
			if e.Channel.Archived {
				bits = append(bits, "archived")
			}
			if e.Channel.Bridge != "" {
				bits = append(bits, "bridged")
			}
			var buttons []*widgets.Button
			if !strings.EqualFold(e.Channel.Name, "general") && e.Channel.Bridge == "" {
				buttons = append(buttons, widgets.NewButton("Delete…", func() {
					dialog.Close()
					thisRef.deleteChannel(entry.Channel.ID, entry.Channel.Name, thisRef.adminChannels, thisRef.adminChannels)
				}))
			}
			rows = append(rows, adminRow{"#" + e.Channel.Name + " · " + strings.Join(bits, " · "), buttons})
		}
		dialog = thisRef.rowsDialog("Channels", "Every channel, private and archived ones too. A channel's own settings are in its About (Ctrl+I).", rows, "No channels yet.")
	})
}

// deleteChannel deletes a channel for everyone, once its name is typed back
// and the password asked again; back is where Cancel goes (nil: nowhere),
// then what follows the delete.
func (thisRef *TUI) deleteChannel(id, name string, back, then func()) {
	field := widgets.NewInput(name)
	field.SetWidth(ui.Cells(40))
	text := widgets.NewLabel("Every message, topic, thread, reaction and file of #" + name + " goes from the server for everyone. It can't be undone; archiving keeps it read-only instead. Type its name to confirm.")
	text.SetWrap(true)
	text.SetWidth(ui.Cells(64))
	text.SetTone(widgets.ToneDanger)
	var dialog *widgets.Dialog
	remove := func() {
		if strings.TrimPrefix(strings.TrimSpace(field.Text()), "#") != name {
			widgets.Notify(thisRef.app, "Type the channel's name, "+name+", to delete it.", widgets.Warning)
			return
		}
		dialog.Close()
		thisRef.sensitive(func(ctx context.Context, reauth string) error {
			return thisRef.client.DeleteChannel(ctx, chatapi.ChannelDelete{ID: id, Reauth: reauth})
		}, "Not deleted", "#"+name+" is deleted.", then)
	}
	field.OnSubmit(func(string) { remove() })
	ok := widgets.NewButton("Delete #"+name, remove)
	content := ui.Column(text, field)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Delete #"+name+"?", content, widgets.NewButton("Cancel", func() {
		dialog.Close()
		if back != nil {
			back()
		}
	}), ok)
	field.Focus()
}

// --- Bridges

func bridgeStateWords(b chatapi.Bridge) string {
	switch b.State {
	case chatapi.BridgePaused:
		return "paused"
	case chatapi.BridgeFailing:
		return "failing: " + b.LastError
	case chatapi.BridgeRetrying:
		return "retrying: " + b.LastError
	}
	if b.LastRead.IsZero() {
		return "working"
	}
	return "working · read " + live.Ago(b.LastRead, time.Now())
}

func (thisRef *TUI) channelName(id string) string {
	for _, c := range thisRef.state.Channels {
		if c.ID == id {
			return c.Name
		}
	}
	return id
}

type bridgesView struct {
	bridges    []chatapi.Bridge
	connectors []chatapi.Connector
	names      map[string]string // channels' names by ID, from the server (one just made may not be in the state yet)
}

func (thisRef *TUI) adminBridges() {
	reading(thisRef, "Bridges", func(ctx context.Context) (bridgesView, error) {
		bridges, err := thisRef.client.Bridges(ctx)
		if err != nil {
			return bridgesView{}, err
		}
		connectors, err := thisRef.client.Connectors(ctx)
		if err != nil {
			return bridgesView{}, err
		}
		names := map[string]string{}
		if entries, err := thisRef.client.Directory(ctx, chatapi.DirectoryQuery{All: true, Archived: true, Limit: 1000}); err == nil {
			for _, e := range entries {
				names[e.Channel.ID] = e.Channel.Name
			}
		}
		return bridgesView{bridges, connectors, names}, nil
	}, func(view bridgesView) {
		var rows []adminRow
		var dialog *widgets.Dialog
		for _, b := range view.bridges {
			bridge := b
			queue := ""
			if b.Queued+b.Failed > 0 {
				queue = fmt.Sprintf(" · %d waiting, %d failed", b.Queued, b.Failed)
			}
			pause := "Pause"
			if b.State == chatapi.BridgePaused {
				pause = "Resume"
			}
			name := view.names[b.ChannelID]
			if name == "" {
				name = thisRef.channelName(b.ChannelID)
			}
			rows = append(rows, adminRow{fmt.Sprintf("#%s ⇄ %s · %s%s", name, strings.TrimPrefix(b.Connector, "bridge-"), bridgeStateWords(b), queue),
				[]*widgets.Button{
					widgets.NewButton("Edit…", func() { dialog.Close(); thisRef.bridgeEditor(view.connectors, &bridge, view.names[bridge.ChannelID]) }),
					widgets.NewButton(pause, func() {
						dialog.Close()
						thisRef.plain(func(ctx context.Context) error {
							_, err := thisRef.client.PauseBridge(ctx, chatapi.BridgePause{ID: bridge.ID, Paused: bridge.State != chatapi.BridgePaused})
							return err
						}, "Not changed", "", thisRef.adminBridges)
					}),
					widgets.NewButton("Retry", func() {
						dialog.Close()
						thisRef.plain(func(ctx context.Context) error {
							_, err := thisRef.client.RetryBridge(ctx, bridge.ID)
							return err
						}, "Not retried", "Started again.", thisRef.adminBridges)
					}),
					widgets.NewButton("Test", func() { thisRef.testBridge(chatapi.BridgeTest{ID: bridge.ID}) }),
				}})
		}
		add := widgets.NewButton("New bridge…", func() { dialog.Close(); thisRef.bridgeEditor(view.connectors, nil, "") })
		dialog = thisRef.rowsDialog("Bridges", "A bridged channel follows an account on another platform: its posts are topics here, a public reply goes back there.",
			rows, "No bridges yet. Bridge a channel to Mastodon, Bluesky or a web feed.", add)
	})
}

func (thisRef *TUI) testBridge(test chatapi.BridgeTest) {
	widgets.Notify(thisRef.app, "Testing…", widgets.Info)
	reading(thisRef, "Not working", func(ctx context.Context) (chatapi.BridgeTested, error) { return thisRef.client.TestBridge(ctx, test) },
		func(tested chatapi.BridgeTested) {
			widgets.Notify(thisRef.app, fmt.Sprintf("Working: %s, %d %s read.", tested.Platform, tested.Events, plural(tested.Events, "event", "events")), widgets.Success)
		})
}

// bridgeEditor adds a bridge (editing nil) or edits one: the connector
// (fixed once saved), its form's fields (credentials write-only: blank
// keeps them), the channel, replies public or internal by default.
func (thisRef *TUI) bridgeEditor(connectors []chatapi.Connector, editing *chatapi.Bridge, channelName string) {
	if editing == nil && len(connectors) == 0 {
		widgets.Notify(thisRef.app, "This server found no connectors (bridge-* programs beside it).", widgets.Warning)
		return
	}
	if editing == nil {
		names := make([]string, len(connectors))
		for i, c := range connectors {
			names[i] = firstNonEmpty(c.Platform, c.Name)
		}
		choice := widgets.NewRadioGroup(names, 0, nil)
		var dialog *widgets.Dialog
		next := widgets.NewButton("Next", func() { dialog.Close(); thisRef.bridgeForm(connectors[choice.Selected()], nil, "") })
		next.SetPrimary(true)
		dialog = widgets.ShowDialog(thisRef.app, "New bridge: the platform", choice, widgets.NewButton("Cancel", func() { dialog.Close() }), next)
		choice.Focus()
		return
	}
	connector := chatapi.Connector{Name: editing.Connector}
	for _, c := range connectors {
		if c.Name == editing.Connector {
			connector = c
		}
	}
	thisRef.bridgeForm(connector, editing, channelName)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (thisRef *TUI) bridgeForm(connector chatapi.Connector, editing *chatapi.Bridge, channelName string) {
	type field struct {
		def   chatapi.ConnectorField
		input *widgets.Input
	}
	var fields []field
	var lines []ui.Widget
	row := func(title string, w ui.Widget) {
		label := widgets.NewLabel(title)
		label.SetWidth(ui.Cells(22))
		r := ui.Row(label, w)
		r.SetGap(1)
		lines = append(lines, r)
	}
	if connector.Help != "" {
		help := widgets.NewLabel(connector.Help)
		help.SetWrap(true)
		help.SetWidth(ui.Cells(76))
		help.SetTone(widgets.ToneMuted)
		lines = append(lines, help)
	}
	defs := connector.Fields
	if len(defs) == 0 {
		// An old connector: its settings as key=value lines.
		defs = []chatapi.ConnectorField{{Key: "", Label: "Settings (k=v,k=v)", Kind: chatapi.FieldText}}
	}
	for _, def := range defs {
		input := widgets.NewInput(def.Help)
		input.SetWidth(ui.Cells(52))
		switch {
		case def.Credential && editing != nil && slices.Contains(editing.Credentials, def.Key):
			input = widgets.NewInput("set · type to replace")
			input.SetWidth(ui.Cells(52))
		case editing != nil && def.Key != "":
			input.SetText(editing.Settings[def.Key])
		case def.Key == "" && editing != nil:
			var pairs []string
			for k, v := range editing.Settings {
				pairs = append(pairs, k+"="+v)
			}
			slices.Sort(pairs)
			input.SetText(strings.Join(pairs, ","))
		default:
			input.SetText(def.Default)
		}
		title := def.Label
		if def.Required {
			title += " *"
		}
		if def.Credential {
			title += " (secret)"
		}
		row(title, input)
		fields = append(fields, field{def, input})
	}
	// The channel: an existing one not bridged nor direct, or a new one.
	var options []clientapi.Channel
	names := []string{"A new channel (named below)"}
	selected := 0
	for _, c := range thisRef.state.Channels {
		if c.Direct || (c.Bridge != "" && (editing == nil || c.ID != editing.ChannelID)) {
			continue
		}
		options = append(options, c)
		names = append(names, "#"+c.Name)
		if editing != nil && c.ID == editing.ChannelID {
			selected = len(names) - 1
		}
	}
	if editing != nil && selected == 0 {
		// Its channel, not in the state yet (just made).
		options = append(options, clientapi.Channel{Channel: chatapi.Channel{ID: editing.ChannelID, Name: firstNonEmpty(channelName, editing.ChannelID)}})
		names = append(names, "#"+firstNonEmpty(channelName, editing.ChannelID))
		selected = len(names) - 1
	}
	channel := widgets.NewRadioGroup(names, selected, nil)
	newName := widgets.NewInput("new channel's name")
	newName.SetWidth(ui.Cells(40))
	row("Channel", channel)
	row("New channel", newName)
	public := widgets.NewRadioGroup([]string{"Internal notes (support)", "Public (marketing)"}, map[bool]int{true: 1, false: 0}[editing != nil && editing.PublicDefault], nil)
	row("Replies by default", public)
	collect := func() (settings, credentials map[string]string, missing string) {
		settings, credentials = map[string]string{}, map[string]string{}
		for _, f := range fields {
			value := strings.TrimSpace(f.input.Text())
			switch {
			case f.def.Key == "":
				for _, pair := range strings.Split(value, ",") {
					if k, v, ok := strings.Cut(strings.TrimSpace(pair), "="); ok {
						settings[strings.TrimSpace(k)] = v
					}
				}
			case f.def.Credential:
				if value != "" {
					credentials[f.def.Key] = value
				} else if f.def.Required && (editing == nil || !slices.Contains(editing.Credentials, f.def.Key)) {
					missing = f.def.Label
				}
			default:
				if value == "" && f.def.Required {
					missing = f.def.Label
				}
				if value != "" {
					settings[f.def.Key] = value
				}
			}
		}
		if len(credentials) == 0 {
			credentials = nil
		}
		return settings, credentials, missing
	}
	var dialog *widgets.Dialog
	var ref string // an OAuth authorization's credentials, kept by the server
	save := func() {
		settings, credentials, missing := collect()
		if missing != "" && ref == "" {
			widgets.Notify(thisRef.app, missing+" is needed.", widgets.Warning)
			return
		}
		pick := channel.Selected()
		name := strings.TrimPrefix(strings.TrimSpace(newName.Text()), "#")
		if pick == 0 && name == "" {
			widgets.Notify(thisRef.app, "Pick a channel, or name the new one.", widgets.Warning)
			return
		}
		publicDefault := public.Selected() == 1
		dialog.Close()
		sensitive := credentials != nil || ref != "" || (editing != nil && len(editing.Credentials) > 0)
		change := func(ctx context.Context, reauth string) error {
			channelID := ""
			if pick > 0 {
				channelID = options[pick-1].ID
			} else {
				made, err := thisRef.client.CreateChannel(ctx, chatapi.NewChannel{Name: name})
				if err != nil {
					return err
				}
				channelID = made.ID
				pick = len(options) + 1 // made: not again on a retry
				options = append(options, clientapi.Channel{Channel: made})
			}
			if editing == nil {
				_, err := thisRef.client.AddBridge(ctx, chatapi.NewBridge{ChannelID: channelID, Connector: connector.Name, Settings: settings,
					Credentials: credentials, CredentialsRef: ref, PublicDefault: publicDefault, Reauth: reauth})
				return err
			}
			update := chatapi.BridgeUpdate{ID: editing.ID, Settings: settings, Credentials: credentials, CredentialsRef: ref, PublicDefault: &publicDefault, Reauth: reauth}
			if channelID != editing.ChannelID {
				update.ChannelID = &channelID
			}
			_, err := thisRef.client.UpdateBridge(ctx, update)
			return err
		}
		if sensitive {
			thisRef.sensitive(change, "Not saved", "The bridge is saved.", thisRef.adminBridges)
		} else {
			thisRef.adminRun("", change, "Not saved", "The bridge is saved.", thisRef.adminBridges)
		}
	}
	test := widgets.NewButton("Test", func() {
		settings, credentials, _ := collect()
		test := chatapi.BridgeTest{Connector: connector.Name, Settings: settings, Credentials: credentials, CredentialsRef: ref}
		if editing != nil {
			test.ID, test.Connector = editing.ID, ""
			test.Reauth = thisRef.grant.Token
		}
		thisRef.testBridge(test)
	})
	buttons := []*widgets.Button{widgets.NewButton("Cancel", func() { dialog.Close(); thisRef.adminBridges() }), test}
	if connector.OAuth {
		buttons = append(buttons, widgets.NewButton("Authorize…", func() {
			settings, _, _ := collect()
			thisRef.sensitive(func(ctx context.Context, reauth string) error {
				start, err := thisRef.client.StartBridgeAuthorize(ctx, clientapi.BridgeAuthorizeStart{Connector: connector.Name, Settings: settings, Reauth: reauth})
				if err != nil {
					return err
				}
				thisRef.app.Do(func() {
					thisRef.shownOnce("Authorize in a browser", "Open this address in a browser on this machine and allow the app there; this dialog can be closed meanwhile.", start.URL, "")
				})
				authorized, err := thisRef.client.FinishBridgeAuthorize(ctx)
				if err == nil {
					ref = authorized.Ref
				}
				return err
			}, "Not authorized", "Authorized: Save keeps it.", nil)
		}))
	}
	if editing != nil {
		buttons = append(buttons, widgets.NewButton("Remove…", func() {
			dialog.Close()
			thisRef.confirmAction("Remove the bridge?", "The channel stays with its history; nothing more comes from or goes to the platform; the messages waiting to go are dropped.", "Remove", func() {
				thisRef.plain(func(ctx context.Context) error { return thisRef.client.RemoveBridge(ctx, editing.ID) }, "Not removed", "The bridge is removed.", thisRef.adminBridges)
			})
		}))
	}
	ok := widgets.NewButton("Save", save)
	ok.SetPrimary(true)
	buttons = append(buttons, ok)
	content := ui.Column(lines...)
	content.SetGap(1)
	title := "New bridge: " + firstNonEmpty(connector.Platform, connector.Name)
	if editing != nil {
		title = "Bridge of #" + firstNonEmpty(channelName, thisRef.channelName(editing.ChannelID))
	}
	dialog = widgets.ShowDialog(thisRef.app, title, content, buttons...)
	if len(fields) > 0 {
		fields[0].input.Focus()
	}
}

// --- Imports

func (thisRef *TUI) adminImports() {
	if thisRef.state.Me.Role != chatapi.RoleOwner {
		thisRef.rowsDialog("Imports", "Imports are the owners': they bring people, channels and messages in at once.", nil, "")
		return
	}
	kinds := []chatapi.ImportKind{chatapi.ImportSlack, chatapi.ImportMattermost, chatapi.ImportZulip}
	kind := widgets.NewRadioGroup([]string{"Slack (its export's zip)", "Mattermost (mmctl's zip, or its .jsonl)", "Zulip (its export's .tar.gz)"}, 0, nil)
	path := widgets.NewInput("the export's file, on this machine")
	path.SetWidth(ui.Cells(60))
	var dialog *widgets.Dialog
	next := widgets.NewButton("Upload", func() {
		file := strings.TrimSpace(path.Text())
		if strings.HasPrefix(file, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				file = filepath.Join(home, file[2:])
			}
		}
		k := kinds[kind.Selected()]
		dialog.Close()
		var preview chatapi.ImportPreview
		thisRef.sensitive(func(ctx context.Context, reauth string) error {
			data, err := os.Open(file)
			if err != nil {
				return err
			}
			defer data.Close()
			preview, err = thisRef.client.Import(ctx, chatapi.ImportStart{Kind: k, Name: filepath.Base(file), Reauth: reauth}, data)
			return err
		}, "Not uploaded", "", func() {
			thisRef.proceed("Import "+preview.Name+"?", fmt.Sprintf("It holds %d people (%d new), %d channels (%d new) and %d messages. Running it again imports nothing twice.",
				preview.Users, preview.NewUsers, preview.Channels, preview.NewChannels, preview.Messages), "Import", func() {
				var imported chatapi.Imported
				thisRef.sensitive(func(ctx context.Context, reauth string) error {
					var err error
					imported, err = thisRef.client.RunImport(ctx, chatapi.ImportRun{ID: preview.ID, Reauth: reauth})
					return err
				}, "Not imported", "", func() {
					widgets.Notify(thisRef.app, fmt.Sprintf("Imported: %d people, %d channels, %d messages.", imported.Users, imported.Channels, imported.Messages), widgets.Success)
				})
			})
		})
	})
	next.SetPrimary(true)
	help := widgets.NewLabel("Bring an export in: its people (matched by handle; invite the new ones after), channels and messages. The file is uploaded to the server; a preview comes first.")
	help.SetWrap(true)
	help.SetWidth(ui.Cells(72))
	content := ui.Column(help, kind, path)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Imports", content, widgets.NewButton("Back to Settings", func() { dialog.Close(); thisRef.showAccount() }), next)
	kind.Focus()
}

// --- Agents

func (thisRef *TUI) adminAgents() {
	reading(thisRef, "Agents", thisRef.client.People, func(people []chatapi.Person) {
		var rows []adminRow
		var dialog *widgets.Dialog
		for _, p := range people {
			if p.Role != chatapi.RoleBot {
				continue
			}
			person := p
			rows = append(rows, adminRow{fmt.Sprintf("%s · @%s · %d %s · %s", p.Name, p.Handle, p.Devices, plural(p.Devices, "token", "tokens"), personStatus(p)),
				[]*widgets.Button{
					widgets.NewButton("Issue a token…", func() { dialog.Close(); thisRef.issueToken(person.User) }),
					widgets.NewButton("Tokens…", func() { dialog.Close(); thisRef.managePerson(person) }),
				}})
		}
		add := widgets.NewButton("New agent…", func() { dialog.Close(); thisRef.newAgent() })
		dialog = thisRef.rowsDialog("Agents", "Agents are bots: they sign in with a token over MCP or the API, and post as themselves.", rows, "No agents yet.", add)
	})
}

func (thisRef *TUI) newAgent() {
	handle := widgets.NewInput("handle")
	handle.SetWidth(ui.Cells(32))
	name := widgets.NewInput("name")
	name.SetWidth(ui.Cells(32))
	var dialog *widgets.Dialog
	create := widgets.NewButton("Create", func() {
		h, n := strings.TrimPrefix(strings.TrimSpace(handle.Text()), "@"), strings.TrimSpace(name.Text())
		if h == "" {
			widgets.Notify(thisRef.app, "An agent needs a handle.", widgets.Warning)
			return
		}
		dialog.Close()
		var added chatapi.BotAdded
		thisRef.sensitive(func(ctx context.Context, reauth string) error {
			var err error
			added, err = thisRef.client.AddBot(ctx, chatapi.NewBot{Handle: h, Name: n, Device: "agent", Reauth: reauth})
			return err
		}, "No agent made", "", func() { thisRef.showToken(added.User, added.Token) })
	})
	create.SetPrimary(true)
	content := ui.Column(handle, name)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "New agent", content, widgets.NewButton("Cancel", func() { dialog.Close() }), create)
	handle.Focus()
}

func (thisRef *TUI) issueToken(user chatapi.User) {
	var token string
	thisRef.sensitive(func(ctx context.Context, reauth string) error {
		var err error
		token, err = thisRef.client.IssueToken(ctx, chatapi.TokenIssue{UserID: user.ID, Device: "agent", Reauth: reauth})
		return err
	}, "No token issued", "", func() { thisRef.showToken(user, token) })
}

// showToken shows an agent's token once, with the line that adds it to
// Claude Code when the server serves MCP.
func (thisRef *TUI) showToken(user chatapi.User, token string) {
	reading(thisRef, "Server", thisRef.client.ServerInfo, func(info chatapi.ServerInfo) {
		line := ""
		if info.MCP != "" && info.MCP != "off" {
			line = fmt.Sprintf("claude mcp add --transport http chat %s --header \"Authorization: Bearer %s\"", info.MCP, token)
		}
		thisRef.shownOnce("Token for @"+user.Handle, "The agent signs in with this token. It is shown only now.", token, line)
	})
}

// --- Server

func (thisRef *TUI) adminServer() {
	reading(thisRef, "Server", thisRef.client.ServerInfo, func(info chatapi.ServerInfo) {
		org := thisRef.state.Org
		name := widgets.NewInput("the org's name")
		name.SetText(org.Name)
		name.SetWidth(ui.Cells(40))
		edit := widgets.NewInput("0")
		edit.SetText(strconv.Itoa(int(org.EditLimit / time.Minute)))
		edit.SetWidth(ui.Cells(8))
		remove := widgets.NewInput("0")
		remove.SetText(strconv.Itoa(int(org.DeleteLimit / time.Minute)))
		remove.SetWidth(ui.Cells(8))
		var dialog *widgets.Dialog
		save := widgets.NewButton("Save", func() {
			e, err1 := strconv.Atoi(strings.TrimSpace(edit.Text()))
			d, err2 := strconv.Atoi(strings.TrimSpace(remove.Text()))
			if err1 != nil || err2 != nil || e < 0 || d < 0 {
				widgets.Notify(thisRef.app, "The limits are minutes: 0 or more.", widgets.Warning)
				return
			}
			n := strings.TrimSpace(name.Text())
			el, dl := time.Duration(e)*time.Minute, time.Duration(d)*time.Minute
			dialog.Close()
			thisRef.plain(func(ctx context.Context) error {
				_, err := thisRef.client.UpdateOrg(ctx, chatapi.OrgUpdate{Name: &n, EditLimit: &el, DeleteLimit: &dl})
				return err
			}, "Not saved", "Saved.", nil)
		})
		save.SetPrimary(true)
		field := func(title string, w ui.Widget) ui.Widget {
			label := widgets.NewLabel(title)
			label.SetWidth(ui.Cells(40))
			row := ui.Row(label, w)
			row.SetGap(1)
			return row
		}
		yes := map[bool]string{true: "on", false: "off"}
		facts := []string{"Set in the server's settings file:",
			"Version: " + info.Version, fmt.Sprintf("Largest file: %d MiB", info.MaxFileMiB), "Events kept for: " + info.KeepEvents.String(),
			"Sign-in providers: " + firstNonEmpty(strings.Join(info.Providers, ", "), "none"), "Passkeys: " + yes[info.Passkeys] + " " + info.PasskeysID,
			"MCP (agents): " + firstNonEmpty(info.MCP, "off"), "Connectors: " + firstNonEmpty(strings.Join(info.Connectors, ", "), "none")}
		about := widgets.NewLabel(strings.Join(facts, "\n"))
		about.SetTone(widgets.ToneMuted)
		content := ui.Column(field("Org name", name), field("Edits allowed for, minutes (0: always)", edit),
			field("Deletes allowed for, minutes (0: always)", remove), about)
		content.SetGap(1)
		dialog = widgets.ShowDialog(thisRef.app, "Server", content, widgets.NewButton("Back to Settings", func() { dialog.Close(); thisRef.showAccount() }), save)
		name.Focus()
	})
}
