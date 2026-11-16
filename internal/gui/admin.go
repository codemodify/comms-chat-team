package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// Admin (the title bar's shield, admins and owners only): a full page in the
// window (the owner, 2026-11-15), its sections on the left in place of the
// sidebar, ← Back to chat at their top (Escape). People, Roles, Groups and
// Channels show what the client daemon has today; the rest wait for the
// server's admin calls (design.md section 5), and say so.

type adminState struct {
	adminOpen  bool
	adminView  *widgets.FlexBox
	adminList  *widgets.ListView
	adminPage  *widgets.FlexBox
	adminUsers []chatapi.User
}

var adminSections = []struct{ key, title, waiting string }{
	{"people", "People", ""},
	{"invites", "Invites", "Invites (a code and a link, shown once, with a role and an expiry) come with the server's invite calls (design A3). Until then an admin adds people with comms-chat-team-server user add."},
	{"roles", "Roles", ""},
	{"groups", "Groups", ""},
	{"channels", "Channels", ""},
	{"bridges", "Bridges", "Bridges (each channel's account on Mastodon, Bluesky or a feed, its status, Edit, Pause, Remove, and New bridge) come with the server's bridge calls (design A1). Until then: comms-chat-team-server bridge add and bridge list."},
	{"imports", "Imports", "Imports of a Slack, Mattermost or Zulip export (upload, preview, import) come with the server's import calls (design A7). Until then: comms-chat-team-server import."},
	{"agents", "Agents", "Agents (bots with their tokens and the MCP address) come with the server's people calls (design A2, A6). Until then: comms-chat-team-server user add --role bot."},
	{"server", "Server", "The org's name, the edit and delete limits and the org's read receipts come with the server's org calls (design A6). Until then they are the server's settings file and commands."},
}

func (thisRef *GUI) buildAdmin() {
	back := widgets.NewButton("Back to chat", thisRef.closeAdmin)
	back.Icon = style.IconArrowLeft
	back.Tip = "Back to chat (Escape)"
	thisRef.adminList = widgets.NewListView(len(adminSections), func(i int) string { return adminSections[i].title }, nil)
	thisRef.adminList.Sidebar, thisRef.adminList.DisableTypeAhead, thisRef.adminList.Frameless = true, true, true
	thisRef.adminList.RowHeight = 32
	thisRef.adminList.Selected = 0
	thisRef.adminList.OnSelect = func(int) { thisRef.drawAdmin() }
	thisRef.adminList.SetAccessibleName("Admin")
	side := widgets.NewColumn(widgets.NewPad(8, back)).WithGap(0)
	side.AddFlex(widgets.NewPad(6, thisRef.adminList), 1)
	thisRef.adminPage = widgets.NewColumn().WithGap(14).WithPadding(28, 20, 28, 20)
	thisRef.adminView = widgets.NewRow().WithGap(0)
	thisRef.adminView.Add(widgets.NewWidthBox(240, widgets.NewBox(widgets.BackgroundSurface, side).WithRules(style.EdgeRight)))
	thisRef.adminView.AddFlex(widgets.NewBox(widgets.BackgroundField, widgets.NewScrollView(thisRef.adminPage)), 1)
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

func (thisRef *GUI) drawAdmin() {
	if !thisRef.adminOpen {
		return
	}
	i := max(0, thisRef.adminList.Selected)
	s := adminSections[i]
	page := thisRef.adminPage
	page.ClearChildren()
	page.Add(heading(s.title))
	switch {
	case s.waiting != "":
		page.Add(muted(s.waiting))
	case s.key == "people":
		thisRef.adminPeople(page)
	case s.key == "roles":
		thisRef.adminRoles(page)
	case s.key == "groups":
		thisRef.adminGroups(page)
	case s.key == "channels":
		thisRef.adminChannels(page)
	}
	page.RequestLayout()
}

func (thisRef *GUI) adminPeople(page *widgets.FlexBox) {
	users := slices.Clone(thisRef.state.Users)
	slices.SortFunc(users, func(a, b chatapi.User) int {
		return strings.Compare(strings.ToLower(nameOf(a)), strings.ToLower(nameOf(b)))
	})
	thisRef.adminUsers = users[:0]
	for _, u := range users {
		if u.Role != chatapi.RoleContact {
			thisRef.adminUsers = append(thisRef.adminUsers, u)
		}
	}
	page.Add(muted(fmt.Sprintf("%d people. Roles, devices, tokens, passwords and deactivating come with the server's people calls (design A2).", len(thisRef.adminUsers))))
	list := widgets.NewListView(len(thisRef.adminUsers), func(i int) string {
		u := thisRef.adminUsers[i]
		return nameOf(u) + ", @" + u.Handle + ", " + string(u.Role)
	}, nil)
	list.Frameless, list.RowHeight = true, 46
	list.RowPaint = func(ctx *paint2d.Context, b paint2d.Rect, i int, st style.ControlState) bool {
		if i < len(thisRef.adminUsers) {
			thisRef.paintPerson(ctx, list.Look(), b, thisRef.adminUsers[i], st)
		}
		return true
	}
	list.SetAccessibleName("People")
	page.Add(list)
}

func (thisRef *GUI) adminRoles(page *widgets.FlexBox) {
	count := map[chatapi.Role]int{}
	for _, u := range thisRef.state.Users {
		count[u.Role]++
	}
	for _, r := range []struct {
		role chatapi.Role
		name string
		does string
	}{
		{chatapi.RoleOwner, "Owner", "Everything an admin does, and makes or unmakes owners."},
		{chatapi.RoleAdmin, "Admin", "Manages people, channels, groups, bridges and the org; deletes any message."},
		{chatapi.RoleMember, "Member", "Joins public channels, makes channels and direct messages."},
		{chatapi.RoleGuest, "Guest", "Sees only the channels they are added to, and their people."},
		{chatapi.RoleBot, "Bot", "An agent: signs in with a token, over MCP or the API."},
		{chatapi.RoleContact, "Contact", "A person on a bridged platform who wrote to a bridged channel; never signs in."},
	} {
		page.Add(settingRow(fmt.Sprintf("%s · %d", r.name, count[r.role]), r.does))
	}
}

func (thisRef *GUI) adminGroups(page *widgets.FlexBox) {
	add := widgets.NewButton("New group…", func() {
		thisRef.ask("New group", "The group's name: its channels show under it in the sidebar.", "Create", func(name string) {
			thisRef.background(func(ctx context.Context) error {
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
		var rename, describe *widgets.Button
		rename = widgets.NewButton("Rename", func() {
			thisRef.editInPlace(anchorOf(rename), "Group name", name, func(typed string) {
				thisRef.background(func(ctx context.Context) error {
					_, err := thisRef.client.UpdateGroup(ctx, chatapi.GroupUpdate{ID: id, Name: &typed})
					return err
				}, "Not renamed", "")
			})
		})
		describe = widgets.NewButton("Describe", func() {
			thisRef.editInPlace(anchorOf(describe), "Description", description, func(typed string) {
				thisRef.background(func(ctx context.Context) error {
					_, err := thisRef.client.UpdateGroup(ctx, chatapi.GroupUpdate{ID: id, Description: &typed})
					return err
				}, "Not saved", "")
			})
		})
		page.Add(settingRow(g.Name, line, rename, describe))
	}
}

func (thisRef *GUI) adminChannels(page *widgets.FlexBox) {
	var channels []clientapi.Channel
	for _, c := range thisRef.state.Channels {
		if !c.Direct {
			channels = append(channels, c)
		}
	}
	slices.SortFunc(channels, func(a, b clientapi.Channel) int { return strings.Compare(a.Name, b.Name) })
	page.Add(muted("The channels you can see. A channel's settings are in its About (ⓘ in its header)."))
	for _, c := range channels {
		var bits []string
		if c.Private {
			bits = append(bits, "private")
		} else {
			bits = append(bits, "public")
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
		if n := len(c.Members); n > 0 {
			bits = append(bits, fmt.Sprintf("%d members", n))
		}
		id := c.ID
		open := widgets.NewButton("Open", func() {
			thisRef.closeAdmin()
			thisRef.openChannel(id)
			thisRef.showPanel(panelAbout)
		})
		page.Add(settingRow("# "+c.Name, strings.Join(bits, " · "), open))
	}
}

var _ layout.Align
