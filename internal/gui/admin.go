package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// Admin (the title bar's shield, admins and owners only): a full page in the
// window (the owner, 2026-11-15), its sections on the left in place of the
// sidebar, Back to chat at their top (Escape): People, Invites, Roles,
// Groups, Channels, Bridges, Imports (owners), Agents, Server; each over the
// client daemon's admin calls (clientapi 0.4.0). The sensitive ones ask the
// password again first; the grant is kept for its five minutes.

type adminState struct {
	adminOpen  bool
	adminView  *widgets.FlexBox
	adminList  *widgets.ListView
	adminPage  *widgets.FlexBox
	adminRows  []chatapi.Person // People's rows
	adminShow  int              // People's filter
	adminQuery string
	grant      chatapi.ReauthGrant
}

var adminSections = []struct{ key, title string }{
	{"people", "People"}, {"invites", "Invites"}, {"roles", "Roles"}, {"groups", "Groups"}, {"channels", "Channels"},
	{"bridges", "Bridges"}, {"imports", "Imports"}, {"agents", "Agents"}, {"server", "Server"},
}

func (thisRef *GUI) buildAdmin() {
	back := widgets.NewButton("Back to chat", thisRef.closeAdmin)
	back.Icon, back.Tip = style.IconArrowLeft, "Back to chat (Escape)"
	thisRef.adminList = widgets.NewListView(len(adminSections), func(i int) string { return adminSections[i].title }, nil)
	thisRef.adminList.Sidebar, thisRef.adminList.DisableTypeAhead, thisRef.adminList.Frameless = true, true, true
	thisRef.adminList.RowHeight = 32
	thisRef.adminList.Selected = 0
	thisRef.adminList.OnSelect = func(int) { thisRef.drawAdmin() }
	thisRef.adminList.SetAccessibleName("Admin")
	side := widgets.NewColumn(widgets.NewColumn(back).WithPadding(10, 10, 10, 6)).WithGap(0)
	side.AddFlex(widgets.NewColumn(thisRef.adminList).WithPadding(6, 0, 6, 0), 1)
	thisRef.adminPage = widgets.NewColumn().WithGap(14).WithPadding(28, 20, 28, 20)
	thisRef.adminView = widgets.NewRow().WithGap(0)
	thisRef.adminView.Add(widgets.NewWidthBox(240, newGround(side)))
	thisRef.adminView.AddFlex(widgets.NewBox(widgets.BackgroundField, widgets.NewScrollView(thisRef.adminPage)).WithRules(style.EdgeLeft), 1)
}

// openAdmin shows Admin in place of the chat.
func (thisRef *GUI) openAdmin() {
	if !thisRef.state.Known || !thisRef.state.Me.Role.Admin() || thisRef.adminOpen {
		return
	}
	if thisRef.adminView == nil {
		thisRef.buildAdmin()
	}
	widget.DismissPopup(thisRef.root)
	thisRef.adminOpen = true
	thisRef.chat.Remove(thisRef.split)
	thisRef.chat.AddFlex(thisRef.adminView, 1)
	thisRef.chat.RequestLayout()
	thisRef.drawAdmin()
	thisRef.focus(thisRef.adminList)
}

func (thisRef *GUI) closeAdmin() {
	if !thisRef.adminOpen {
		return
	}
	thisRef.adminOpen = false
	thisRef.chat.Remove(thisRef.adminView)
	thisRef.chat.AddFlex(thisRef.split, 1)
	thisRef.chat.RequestLayout()
	thisRef.composer.RequestFocus()
}

// openAdminOn opens Admin on a section.
func (thisRef *GUI) openAdminOn(key string) {
	thisRef.openAdmin()
	if i := slices.IndexFunc(adminSections, func(s struct{ key, title string }) bool { return s.key == key }); i >= 0 && thisRef.adminList != nil {
		thisRef.adminList.Selected = i
		thisRef.drawAdmin()
	}
}

func (thisRef *GUI) drawAdmin() {
	if !thisRef.adminOpen {
		return
	}
	i := max(0, thisRef.adminList.Selected)
	page := thisRef.adminPage
	page.ClearChildren()
	page.Add(heading(adminSections[i].title))
	switch adminSections[i].key {
	case "people":
		thisRef.adminPeople(page)
	case "invites":
		thisRef.adminInvites(page)
	case "roles":
		thisRef.adminRoles(page)
	case "groups":
		thisRef.adminGroups(page)
	case "channels":
		thisRef.adminChannels(page)
	case "bridges":
		thisRef.adminBridges(page)
	case "imports":
		thisRef.adminImports(page)
	case "agents":
		thisRef.adminAgents(page)
	case "server":
		thisRef.adminServer(page)
	}
	page.RequestLayout()
}

// loading reads in the background and fills the page with what came; a
// line says it is reading, or why it could not.
func loading[T any](g *GUI, page *widgets.FlexBox, read func(ctx context.Context) (T, error), fill func(T)) {
	line := muted("Reading…")
	page.Add(line)
	go func() {
		got, err := read(g.ctx)
		g.post(func() {
			if err != nil {
				line.SetText("Not read: " + reason(err))
				return
			}
			page.Remove(line)
			fill(got)
			page.RequestLayout()
		})
	}()
}

// sensitive runs an admin change that asks the password again: the grant
// kept while it lasts, else asked first.
func (thisRef *GUI) sensitive(change func(ctx context.Context, reauth string) error, failed, done string) {
	if thisRef.grant.Token != "" && time.Until(thisRef.grant.Expires) > 15*time.Second {
		thisRef.adminRun(thisRef.grant.Token, change, failed, done)
		return
	}
	thisRef.askSecrets("Confirm it's you", "Your password: changes like this ask it again, and it holds for five minutes.", "Continue", []string{"Your password"},
		func(secrets []string) {
			go func() {
				grant, err := thisRef.client.Reauthenticate(thisRef.ctx, chatapi.Reauth{Password: secrets[0]})
				thisRef.post(func() {
					if err != nil {
						thisRef.toast("Not confirmed: " + reason(err))
						return
					}
					thisRef.grant = grant
					thisRef.adminRun(grant.Token, change, failed, done)
				})
			}()
		})
}

// plain runs an admin change that needs no confirmation (asked when the
// server wants one after all).
func (thisRef *GUI) plain(change func(ctx context.Context) error, failed, done string) {
	thisRef.sensitiveOr(false, func(ctx context.Context, _ string) error { return change(ctx) }, failed, done)
}

func (thisRef *GUI) sensitiveOr(ask bool, change func(ctx context.Context, reauth string) error, failed, done string) {
	if ask {
		thisRef.sensitive(change, failed, done)
		return
	}
	thisRef.adminRun("", change, failed, done)
}

func (thisRef *GUI) adminRun(token string, change func(ctx context.Context, reauth string) error, failed, done string) {
	go func() {
		err := change(thisRef.ctx, token)
		thisRef.post(func() {
			switch {
			case errors.Is(err, chatapi.ErrReauth):
				thisRef.grant = chatapi.ReauthGrant{}
				thisRef.sensitive(change, failed, done)
			case err != nil:
				thisRef.toast(failed + ": " + reason(err))
			default:
				if done != "" {
					thisRef.told(done)
				}
				thisRef.drawAdmin()
			}
		})
	}()
}

// shownOnce shows a secret made now (an invite's code, a bot's token) with
// Copy: it is never shown again.
func (thisRef *GUI) shownOnce(title, what, secret, extra string) {
	value := widgets.NewLabel(secret)
	value.Mono, value.Wrap = true, true
	value.SetAccessibleName(title)
	body := widgets.NewColumn(muted(what), value).WithGap(10)
	copied := secret
	if extra != "" {
		line := widgets.NewLabel(extra)
		line.Mono, line.Wrap, line.Scale = true, true, 0.9
		body.Add(line)
		copied = extra
	}
	copyButton := widgets.NewButton("Copy", func() {
		platform.ClipboardSetSecret([]byte(copied), 2*time.Minute)
		thisRef.told("Copied: the clipboard forgets it in two minutes.")
	})
	done := widgets.NewButton("Done", thisRef.close)
	done.Primary = true
	thisRef.dialog(title, widgets.NewWidthBox(480, body), done, copyButton, done)
}

func roleName(r chatapi.Role) string {
	if r == "" {
		return ""
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// --- people

func (thisRef *GUI) adminPeople(page *widgets.FlexBox) {
	invite := widgets.NewButton("Invite people", func() { thisRef.openAdminOn("invites") })
	invite.Icon, invite.Primary = style.IconPlus, true
	query := widgets.NewTextField(thisRef.adminQuery, "Find someone", nil)
	query.SetAccessibleName("Find someone")
	show := widgets.NewSegmented([]string{"Everyone", "Admins", "Members", "Guests", "Bots", "Deactivated"}, thisRef.adminShow, nil)
	show.SetAccessibleName("Show")
	top := widgets.NewRow().WithGap(10).WithAlign(layout.AlignCenter)
	top.AddFlex(query, 1)
	top.Add(invite)
	page.Add(top)
	page.Add(widgets.NewRow(show))
	list := newClickList(nil, nil)
	list.RowHeight = 50
	list.SetAccessibleName("People")
	var people []chatapi.Person
	fill := func() {
		thisRef.adminRows = thisRef.adminRows[:0]
		q := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(query.Text), "@"))
		for _, p := range people {
			keep := [...]bool{true, p.Role.Admin(), p.Role == chatapi.RoleMember, p.Role == chatapi.RoleGuest, p.Role == chatapi.RoleBot, p.Deactivated}[show.Selected]
			if !keep || q != "" && !strings.Contains(strings.ToLower(nameOf(p.User)+" "+p.Handle), q) {
				continue
			}
			thisRef.adminRows = append(thisRef.adminRows, p)
		}
		list.Count = len(thisRef.adminRows)
		list.RequestLayout()
		list.Invalidate()
	}
	query.OnChange = func(text string) { thisRef.adminQuery = text; fill() }
	show.OnChange = func(i int) { thisRef.adminShow = i; fill() }
	list.ItemText = func(i int) string {
		if i >= len(thisRef.adminRows) {
			return ""
		}
		p := thisRef.adminRows[i]
		return nameOf(p.User) + ", @" + p.Handle + ", " + roleName(p.Role) + ", " + personStatus(p)
	}
	list.RowPaint = func(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
		if i < len(thisRef.adminRows) {
			thisRef.paintAdminPerson(ctx, list.Look(), b, thisRef.adminRows[i], st)
		}
		return true
	}
	list.OnActivate = func(i int) {
		if i >= 0 && i < len(thisRef.adminRows) {
			thisRef.personDrawer(thisRef.adminRows[i])
		}
	}
	loading(thisRef, page, thisRef.client.People, func(got []chatapi.Person) {
		people = got
		slices.SortFunc(people, func(a, b chatapi.Person) int {
			return strings.Compare(strings.ToLower(nameOf(a.User)), strings.ToLower(nameOf(b.User)))
		})
		fill()
		page.Add(list)
	})
}

func personStatus(p chatapi.Person) string {
	switch {
	case p.Deactivated:
		return "deactivated"
	case p.LastSeen.IsZero():
		return "never signed in"
	}
	return "seen " + live.Ago(p.LastSeen, time.Now())
}

// paintAdminPerson is People's row: the person, then their role, two-step
// and when they were last seen.
func (thisRef *GUI) paintAdminPerson(ctx *paint2d.Context, lk style.LookAndFeel, b paint2d.Rect, p chatapi.Person, st style.ControlState) {
	palette := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	thisRef.paintPerson(ctx, lk, paint2d.XYWH(b.Min.X, b.Min.Y, b.Dx()-d(250), b.Dy()), p.User, st)
	small := face(lk, style.WeightRegular, 0.88)
	var words []string // the role is the person's badge
	if p.TwoStep {
		words = append(words, "two-step")
	}
	words = append(words, personStatus(p))
	ink := palette.TextMuted
	if p.Deactivated {
		ink = palette.Danger
	}
	text := small.Fit(strings.Join(words, " · "), d(234))
	small.Draw(ctx, text, paint2d.Pt(b.Max.X-d(16)-small.Advance(text), b.Min.Y+(b.Dy()-small.Height())/2), ink)
}

// personDrawer is a person's details for an admin: their role, devices,
// a password, deactivating.
func (thisRef *GUI) personDrawer(p chatapi.Person) {
	me := thisRef.state.Me
	body := widgets.NewColumn().WithGap(12)
	body.Add(newPersonRow(thisRef, p.User))
	roles := []chatapi.Role{chatapi.RoleMember, chatapi.RoleGuest, chatapi.RoleAdmin}
	if me.Role == chatapi.RoleOwner {
		roles = append(roles, chatapi.RoleOwner)
	}
	if p.Role == chatapi.RoleBot || p.Role == chatapi.RoleOwner && me.Role != chatapi.RoleOwner || p.ID == me.ID {
		body.Add(settingRow(roleName(p.Role), "Not changed here."))
	} else {
		names := make([]string, len(roles))
		at := 0
		for i, r := range roles {
			names[i] = roleName(r)
			if r == p.Role {
				at = i
			}
		}
		role := widgets.NewComboBox(names, at, func(i int) {
			to := roles[i]
			if to == p.Role {
				return
			}
			id := p.ID
			thisRef.sensitiveOr(to.Admin() || p.Role.Admin(), func(ctx context.Context, reauth string) error {
				_, err := thisRef.client.UpdateUser(ctx, chatapi.UserUpdate{ID: id, Role: &to, Reauth: reauth})
				return err
			}, "Role not changed", nameOf(p.User)+" is "+roleName(to)+" now.")
		})
		role.SetAccessibleName("Role")
		body.Add(labelled("Role", role))
	}
	devices := widgets.NewColumn().WithGap(8)
	body.Add(labelled("Devices", devices))
	loading(thisRef, devices, func(ctx context.Context) ([]chatapi.Device, error) { return thisRef.client.UserDevices(ctx, p.ID) }, func(list []chatapi.Device) {
		if len(list) == 0 {
			devices.Add(muted("No device signed in."))
		}
		for _, device := range list {
			id, user, name := device.ID, p.ID, device.Name
			var out *widgets.Button
			out = widgets.NewButton("Sign out", func() {
				// asked first (the owner, 2026-11-20), as one's own devices are
				thisRef.confirm(anchorOf(out), "Sign "+name+" out?", "It needs to sign in again.", "Sign out", func() {
					thisRef.close()
					thisRef.plain(func(ctx context.Context) error {
						return thisRef.client.RevokeUserDevice(ctx, chatapi.UserDevice{UserID: user, DeviceID: id})
					}, "Not signed out", "That device is signed out.")
				})
			})
			devices.Add(settingRow(device.Name, fmt.Sprintf("Signed in %s · seen %s", device.Created.Local().Format("2006-01-02"), live.Ago(device.LastSeen, time.Now())), out))
		}
	})
	actions := widgets.NewRow().WithGap(8)
	if p.Role == chatapi.RoleBot {
		actions.Add(widgets.NewButton("Issue a token…", func() { thisRef.close(); thisRef.issueToken(p.User) }))
	} else if p.ID != me.ID {
		actions.Add(widgets.NewButton("Set a password…", func() {
			thisRef.close()
			thisRef.askSecrets("A password for "+nameOf(p.User), "They sign in with it, and change it in their Settings.", "Set", []string{"New password", "New password again"}, func(secrets []string) {
				if secrets[0] != secrets[1] {
					thisRef.toast("Not set: the two differ.")
					return
				}
				id := p.ID
				thisRef.sensitive(func(ctx context.Context, reauth string) error {
					return thisRef.client.SetUserPassword(ctx, chatapi.UserPassword{UserID: id, New: secrets[0], Reauth: reauth})
				}, "Password not set", "Password set.")
			})
		}))
	}
	if p.ID != me.ID {
		word, deactivate := "Deactivate…", true
		if p.Deactivated {
			word, deactivate = "Reactivate", false
		}
		var button *widgets.Button
		button = widgets.NewButton(word, func() {
			do := func() {
				thisRef.close()
				id := p.ID
				thisRef.sensitiveOr(p.Role.Admin(), func(ctx context.Context, reauth string) error {
					_, err := thisRef.client.UpdateUser(ctx, chatapi.UserUpdate{ID: id, Deactivated: &deactivate, Reauth: reauth})
					return err
				}, "Not changed", "")
			}
			if !deactivate {
				do()
				return
			}
			thisRef.confirm(anchorOf(button), "Deactivate "+nameOf(p.User)+"?", "Every device of theirs is signed out at once; their messages stay.", "Deactivate", do)
		})
		actions.Add(button)
	}
	body.Add(actions)
	thisRef.dialog(nameOf(p.User), widgets.NewWidthBox(460, body), nil, widgets.NewButton("Close", thisRef.close))
}

// --- invites

func (thisRef *GUI) adminInvites(page *widgets.FlexBox) {
	role := widgets.NewSegmented([]string{"Member", "Guest", "Admin"}, 0, nil)
	role.SetAccessibleName("Invite as")
	expires := widgets.NewSegmented([]string{"1 day", "7 days", "30 days"}, 1, nil)
	expires.SetAccessibleName("Expires")
	uses := widgets.NewSegmented([]string{"One person", "Many"}, 0, nil)
	uses.SetAccessibleName("Uses")
	handle := widgets.NewTextField("", "their handle (optional, one person only)", nil)
	handle.SetAccessibleName("Handle")
	create := widgets.NewButton("Create invite", func() {
		invite := chatapi.NewInvite{Role: []chatapi.Role{chatapi.RoleMember, chatapi.RoleGuest, chatapi.RoleAdmin}[role.Selected],
			Expires: []time.Duration{24 * time.Hour, chatapi.InviteFor, chatapi.InviteMaxFor}[expires.Selected], Uses: 1,
			Handle: strings.TrimPrefix(strings.TrimSpace(handle.Text), "@")}
		if uses.Selected == 1 {
			invite.Uses, invite.Handle = chatapi.InviteMaxUses, ""
		}
		thisRef.sensitiveOr(invite.Role == chatapi.RoleAdmin, func(ctx context.Context, reauth string) error {
			invite.Reauth = reauth
			made, err := thisRef.client.CreateInvite(ctx, invite)
			if err == nil {
				thisRef.post(func() {
					thisRef.shownOnce("Invite code", "Give this code to whoever is invited: they choose “I have an invite” when signing in. It is shown only now.", made.Code, "")
				})
			}
			return err
		}, "No invite made", "")
	})
	create.Primary, create.Icon = true, style.IconPlus
	form := widgets.NewColumn(labelled("Invite as", role), labelled("Expires", expires), labelled("Uses", uses), handle, widgets.NewRow(create)).WithGap(10)
	page.Add(widgets.NewColumn(muted("People come in by invite: a code, shown once, that makes their account on the sign-in screen. Tokens stay for bots (Agents)."), form).WithGap(10))
	page.Add(widgets.NewSeparator())
	loading(thisRef, page, thisRef.client.Invites, func(invites []chatapi.Invite) {
		if len(invites) == 0 {
			page.Add(muted("No invites yet."))
		}
		now := time.Now()
		for _, invite := range invites {
			id := invite.ID
			status := fmt.Sprintf("%s · by %s %s · used %d of %d · until %s", roleName(invite.Role), nameOf(thisRef.handles[invite.CreatedBy]),
				live.Ago(invite.Created, now), invite.Used, invite.Uses, invite.Expires.Local().Format("Jan 2"))
			title := "Invite"
			if invite.Handle != "" {
				title += " for @" + invite.Handle
			}
			if !invite.Open(now) {
				page.Add(settingRow(title+" · closed", status))
				continue
			}
			page.Add(settingRow(title, status, widgets.NewButton("Revoke", func() {
				thisRef.plain(func(ctx context.Context) error { return thisRef.client.RevokeInvite(ctx, id) }, "Not revoked", "Revoked.")
			})))
		}
	})
}

// --- roles, groups, channels

func (thisRef *GUI) adminRoles(page *widgets.FlexBox) {
	count := map[chatapi.Role]int{}
	for _, u := range thisRef.state.Users {
		count[u.Role]++
	}
	for _, r := range []struct {
		role chatapi.Role
		does string
		show int
	}{
		{chatapi.RoleOwner, "Everything an admin does; makes or unmakes owners; imports.", 1},
		{chatapi.RoleAdmin, "Manages people, invites, channels, groups, bridges and the org; deletes any message.", 1},
		{chatapi.RoleMember, "Joins public channels, makes channels and direct messages.", 2},
		{chatapi.RoleGuest, "Sees only the channels they are added to, and their people.", 3},
		{chatapi.RoleBot, "An agent: signs in with a token, over MCP or the API.", 4},
		{chatapi.RoleContact, "A person on a bridged platform who wrote to a bridged channel; never signs in.", 0},
	} {
		title := fmt.Sprintf("%s · %d", roleName(r.role), count[r.role])
		if r.show == 0 {
			page.Add(settingRow(title, r.does))
			continue
		}
		show := r.show
		page.Add(settingRow(title, r.does, widgets.NewButton("Show", func() { thisRef.adminShow = show; thisRef.openAdminOn("people") })))
	}
}

func (thisRef *GUI) adminGroups(page *widgets.FlexBox) {
	add := widgets.NewButton("New group…", func() {
		thisRef.ask("New group", "The group's name: its channels show under it in everyone's sidebar.", "Create", func(name string) {
			thisRef.plain(func(ctx context.Context) error {
				_, err := thisRef.client.CreateGroup(ctx, chatapi.NewGroup{Name: name})
				return err
			}, "Not made", "Group "+name+" made.")
		})
	})
	add.Icon, add.Primary = style.IconPlus, true
	page.Add(widgets.NewRow(add))
	groups := slices.Clone(thisRef.state.Groups)
	slices.SortFunc(groups, func(a, b chatapi.Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	if len(groups) == 0 {
		page.Add(muted("No groups yet. A group gathers channels under its name in everyone's sidebar."))
	}
	for _, g := range groups {
		n := 0
		for _, c := range thisRef.state.Channels {
			if c.GroupID == g.ID {
				n++
			}
		}
		line := fmt.Sprintf("%d %s", n, plural(n, "channel", "channels"))
		if g.Description != "" {
			line = g.Description + " · " + line
		}
		id, name, description := g.ID, g.Name, g.Description
		var rename, describe, remove *widgets.Button
		rename = widgets.NewButton("Rename", func() {
			thisRef.editInPlace(anchorOf(rename), "Group name", name, func(typed string) {
				thisRef.plain(func(ctx context.Context) error {
					_, err := thisRef.client.UpdateGroup(ctx, chatapi.GroupUpdate{ID: id, Name: &typed})
					return err
				}, "Not renamed", "")
			})
		})
		describe = widgets.NewButton("Describe", func() {
			thisRef.editInPlace(anchorOf(describe), "Description", description, func(typed string) {
				thisRef.plain(func(ctx context.Context) error {
					_, err := thisRef.client.UpdateGroup(ctx, chatapi.GroupUpdate{ID: id, Description: &typed})
					return err
				}, "Not saved", "")
			})
		})
		remove = widgets.NewButton("Delete", func() {
			thisRef.confirm(anchorOf(remove), "Delete "+name+"?", "Its channels move to the top level; nothing else changes.", "Delete", func() {
				thisRef.plain(func(ctx context.Context) error { return thisRef.client.DeleteGroup(ctx, id) }, "Not deleted", "Group deleted.")
			})
		})
		page.Add(settingRow(g.Name, line, rename, describe, remove))
	}
}

func (thisRef *GUI) adminChannels(page *widgets.FlexBox) {
	page.Add(muted("Every channel, private and archived ones too. A channel's settings are in its About."))
	loading(thisRef, page, func(ctx context.Context) ([]chatapi.DirectoryEntry, error) {
		return thisRef.client.Directory(ctx, chatapi.DirectoryQuery{All: true, Archived: true, Limit: 1000})
	}, func(entries []chatapi.DirectoryEntry) {
		slices.SortFunc(entries, func(a, b chatapi.DirectoryEntry) int { return strings.Compare(a.Channel.Name, b.Channel.Name) })
		for _, e := range entries {
			c := e.Channel
			bits := []string{"public"}
			if c.Private {
				bits[0] = "private"
			}
			if c.Topics == chatapi.TopicsRequired {
				bits = append(bits, "topics")
			}
			if g := thisRef.groupName(c.GroupID); g != "" {
				bits = append(bits, g)
			}
			if c.Bridge != "" {
				bits = append(bits, "⇄ "+platformName(c.Bridge))
			}
			if c.Archived {
				bits = append(bits, "archived")
			}
			bits = append(bits, fmt.Sprintf("%d %s", e.Members, plural(e.Members, "member", "members")))
			if !e.LastActive.IsZero() {
				bits = append(bits, "active "+live.Ago(e.LastActive, time.Now()))
			}
			id := c.ID
			var controls []widget.Component
			if channelIn(thisRef.state, id) != nil {
				controls = append(controls, widgets.NewButton("Open", func() {
					thisRef.closeAdmin()
					thisRef.openChannel(id)
					thisRef.showPanel(panelAbout)
				}))
			}
			page.Add(settingRow("# "+c.Name, strings.Join(bits, " · "), controls...))
		}
	})
}

// --- agents

func (thisRef *GUI) adminAgents(page *widgets.FlexBox) {
	add := widgets.NewButton("New agent…", thisRef.newAgent)
	add.Icon, add.Primary = style.IconPlus, true
	page.Add(widgets.NewColumn(muted("Agents are bots: they sign in with a token over MCP or the API, and post as themselves."), widgets.NewRow(add)).WithGap(10))
	loading(thisRef, page, thisRef.client.People, func(people []chatapi.Person) {
		n := 0
		for _, p := range people {
			if p.Role != chatapi.RoleBot {
				continue
			}
			n++
			person := p
			page.Add(settingRow(nameOf(p.User)+" · @"+p.Handle, fmt.Sprintf("%d %s · %s", p.Devices, plural(p.Devices, "token", "tokens"), personStatus(p)),
				widgets.NewButton("Issue a token…", func() { thisRef.issueToken(person.User) }),
				widgets.NewButton("Tokens…", func() { thisRef.personDrawer(person) })))
		}
		if n == 0 {
			page.Add(muted("No agents yet."))
		}
	})
}

// newAgent asks for a bot's name and handle, and shows its first token
// once, with the line that gives it to an MCP client.
func (thisRef *GUI) newAgent() {
	name := widgets.NewTextField("", "e.g. Release bot", nil)
	name.SetAccessibleName("Name")
	handle := widgets.NewTextField("", "e.g. releasebot", nil)
	handle.SetAccessibleName("Handle")
	add := func() {
		bot := chatapi.NewBot{Name: strings.TrimSpace(name.Text), Handle: strings.TrimPrefix(strings.TrimSpace(handle.Text), "@"), Device: "agent"}
		if bot.Handle == "" {
			thisRef.focus(handle)
			return
		}
		thisRef.close()
		thisRef.sensitive(func(ctx context.Context, reauth string) error {
			bot.Reauth = reauth
			added, err := thisRef.client.AddBot(ctx, bot)
			if err == nil {
				thisRef.post(func() { thisRef.showToken(added.User, added.Token) })
			}
			return err
		}, "No agent made", "")
	}
	handle.OnSubmit = func(string) { add() }
	ok := widgets.NewButton("Create", add)
	ok.Primary = true
	thisRef.dialog("New agent", widgets.NewWidthBox(400, widgets.NewColumn(labelled("Name", name), labelled("Handle", handle)).WithGap(12)), name,
		widgets.NewButton("Cancel", thisRef.close), ok)
}

func (thisRef *GUI) issueToken(user chatapi.User) {
	id := user.ID
	thisRef.sensitive(func(ctx context.Context, reauth string) error {
		token, err := thisRef.client.IssueToken(ctx, chatapi.TokenIssue{UserID: id, Device: "agent", Reauth: reauth})
		if err == nil {
			thisRef.post(func() { thisRef.showToken(user, token) })
		}
		return err
	}, "No token issued", "")
}

func (thisRef *GUI) showToken(user chatapi.User, token string) {
	go func() {
		info, _ := thisRef.client.ServerInfo(thisRef.ctx)
		thisRef.post(func() {
			line := ""
			if info.MCP != "" {
				line = fmt.Sprintf("claude mcp add --transport http chat %s --header \"Authorization: Bearer %s\"", info.MCP, token)
			}
			thisRef.shownOnce("Token for @"+user.Handle, "The agent signs in with this token. It is shown only now.", token, line)
		})
	}()
}

// --- the server

func (thisRef *GUI) adminServer(page *widgets.FlexBox) {
	org := thisRef.state.Org
	name := widgets.NewTextField(org.Name, "the org's name", nil)
	name.SetAccessibleName("Org name")
	edit := widgets.NewNumberField(0, 10080, float64(org.EditLimit/time.Minute), 1, nil)
	edit.SetAccessibleName("Edit limit in minutes")
	remove := widgets.NewNumberField(0, 10080, float64(org.DeleteLimit/time.Minute), 1, nil)
	remove.SetAccessibleName("Delete limit in minutes")
	receipts := widgets.NewSwitch("Read receipts in the org", !org.NoReceipts, nil)
	save := widgets.NewButton("Save", func() {
		typed := strings.TrimSpace(name.Text)
		editLimit, deleteLimit := time.Duration(edit.Value)*time.Minute, time.Duration(remove.Value)*time.Minute
		off := !receipts.On
		update := chatapi.OrgUpdate{EditLimit: &editLimit, DeleteLimit: &deleteLimit, NoReceipts: &off}
		if typed != "" && typed != org.Name {
			update.Name = &typed
		}
		thisRef.plain(func(ctx context.Context) error {
			_, err := thisRef.client.UpdateOrg(ctx, update)
			return err
		}, "Not saved", "Saved.")
	})
	save.Primary = true
	page.Add(widgets.NewColumn(labelled("Org name", name), labelled("Messages can be edited for, in minutes (0: always)", edit),
		labelled("Messages can be deleted for, in minutes (0: always)", remove), receipts, widgets.NewRow(save)).WithGap(12))
	page.Add(widgets.NewSeparator())
	page.Add(muted("Set in the server's settings file:"))
	loading(thisRef, page, thisRef.client.ServerInfo, func(info chatapi.ServerInfo) {
		passkeys := "off"
		if info.Passkeys {
			passkeys = "on, for " + info.PasskeysID
		}
		providers, mcp := strings.Join(info.Providers, ", "), info.MCP
		if providers == "" {
			providers = "none"
		}
		if mcp == "" {
			mcp = "off"
		}
		for _, row := range [][2]string{
			{"Version", info.Version}, {"Largest file", fmt.Sprintf("%d MiB", info.MaxFileMiB)}, {"Events kept", info.KeepEvents.String()},
			{"Sign-in providers", providers}, {"Passkeys", passkeys}, {"MCP for agents", mcp}, {"Connectors found", strings.Join(info.Connectors, ", ")},
		} {
			page.Add(settingRow(row[0], row[1]))
		}
	})
}

// --- imports

func (thisRef *GUI) adminImports(page *widgets.FlexBox) {
	if thisRef.state.Me.Role != chatapi.RoleOwner {
		page.Add(muted("Imports are the owner's: they bring people, channels and messages in at once."))
		return
	}
	page.Add(muted("Bring an export in: its people (matched by handle; the new ones invited after), channels and messages. Running it again imports nothing twice."))
	for _, k := range []struct {
		kind       chatapi.ImportKind
		name, from string
	}{
		{chatapi.ImportSlack, "Slack", "Workspace settings › Import/Export Data › Export: a .zip."},
		{chatapi.ImportMattermost, "Mattermost", "System Console › Exports, or mmctl export create: a .zip or .jsonl."},
		{chatapi.ImportZulip, "Zulip", "Organization settings › Export organization: a .tar.gz."},
	} {
		kind, name := k.kind, k.name
		page.Add(settingRow(name, k.from, widgets.NewButton("Choose the export…", func() {
			widgets.ShowFileDialog(thisRef.root, widgets.FileDialogOptions{Title: "The " + name + " export", OnPick: func(path string) { thisRef.importFile(kind, path) }})
		})))
	}
}

// importFile uploads an export, shows what it holds, and imports it once
// confirmed.
func (thisRef *GUI) importFile(kind chatapi.ImportKind, path string) {
	thisRef.sensitive(func(ctx context.Context, reauth string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		thisRef.post(func() {
			widgets.ShowToast(thisRef.root, "Uploading "+filepath.Base(path)+"…", widgets.ToastInfo, 4*time.Second)
		})
		preview, err := thisRef.client.Import(ctx, chatapi.ImportStart{Kind: kind, Name: filepath.Base(path), Reauth: reauth}, f)
		if err != nil {
			return err
		}
		thisRef.post(func() {
			text := muted(fmt.Sprintf("%s holds %d people (%d new), %d channels (%d new) and %d messages.", preview.Name, preview.Users, preview.NewUsers,
				preview.Channels, preview.NewChannels, preview.Messages))
			run := widgets.NewButton("Import", func() {
				thisRef.close()
				thisRef.sensitive(func(ctx context.Context, reauth string) error {
					done, err := thisRef.client.RunImport(ctx, chatapi.ImportRun{ID: preview.ID, Reauth: reauth})
					if err == nil {
						thisRef.post(func() {
							thisRef.told(fmt.Sprintf("Imported %d people, %d channels, %d messages.", done.Users, done.Channels, done.Messages))
						})
					}
					return err
				}, "Not imported", "")
			})
			run.Primary = true
			thisRef.dialog("Import "+preview.Name+"?", widgets.NewWidthBox(420, text), run, widgets.NewButton("Cancel", thisRef.close), run)
		})
		return nil
	}, "Not imported", "")
}
