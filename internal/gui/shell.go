package gui

import (
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// The window's frame: the title bar (the org, the search field, Admin and
// Settings, before the caption buttons), the problem strip, the sidebar,
// the conversation's place (the conversation, Browse channels, a search's
// results) and the details panel.

// view is what the conversation's place shows.
type view int

const (
	viewChat view = iota
	viewExplore
	viewSearch
)

// panel is what the details panel shows; panelNone closes it.
type panel int

const (
	panelNone panel = iota
	panelThread
	panelThreads
	panelMembers
	panelFiles
	panelAbout
)

// Window is the window the GUI is shown in, for its title bar: a
// desktop-ui window (ui.Window). Without one, the title bar is the first
// row of the content (tests, a headless frame).
type Window interface {
	SetTitleBar(widget.Component)
	SetCaptionStyle(style.CaptionStyle)
	SetTitle(string)
}

type shell struct {
	root        widget.Component
	frame       *widgets.FlexBox // the chat, or the sign-in screen
	chat        *widgets.FlexBox // the title bar (without a window), the strip, the panes
	win         Window
	windowTitle string // the window's

	head        *widgets.HeaderBar
	org         *widgets.Label
	search      *widgets.TextField
	adminButton *widgets.IconButton
	gear        *widgets.IconButton

	problemBar  *widgets.Box
	problemText *widgets.Label
	daemonLost  bool

	channelList *widgets.ListView
	dmList      *widgets.ListView
	dmStart     int            // the rows' index of the direct messages' header
	panes       *widgets.Stack // the rail's: direct messages, channels, search
	pane        int
	rail        []*widgets.IconButton
	rows        []sideRow
	me          *meCard

	split       *widgets.Splitter
	mainArea    *widgets.FlexBox // the conversation, or it beside the details panel
	panelSplit  *widgets.Splitter
	placesSlot  *widgets.FlexBox
	detailsSlot *widgets.FlexBox
	places      *widgets.Stack // the conversation, Browse channels, search results
	view        view
	details     *widgets.Box
	panel       panel

	pop *popover // the popover up, if any
}

// SetWindow puts the title bar in the window's caption (desktop-ui's merged
// caption, as comms-chat-lan's), the window's title kept to the org's.
func (thisRef *GUI) SetWindow(w Window) {
	if w == nil || thisRef.win != nil {
		return
	}
	thisRef.win = w
	thisRef.chat.Remove(thisRef.head)
	w.SetTitleBar(thisRef.head)
	w.SetCaptionStyle(style.CaptionMerged)
	w.SetTitle(thisRef.windowTitle)
}

func (thisRef *GUI) buildShell() {
	thisRef.windowTitle = "comms-chat-team"
	thisRef.org = widgets.NewLabel("comms-chat-team")
	thisRef.org.Bold = true
	thisRef.org.Scale = 1.08
	thisRef.org.Truncate = widgets.TruncateEnd
	thisRef.search = widgets.NewTextField("", "Search", nil)
	thisRef.search.SetAccessibleName("Search")
	thisRef.search.OnSubmit = func(text string) { thisRef.runSearch(text) }
	thisRef.adminButton = widgets.NewIconButton(style.IconShield, "Admin: people, invites, groups, channels, bridges, imports, agents, the server", thisRef.openAdmin)
	thisRef.adminButton.SetVisible(false)
	thisRef.me = newMeCard(thisRef)
	thisRef.gear = widgets.NewIconButton(style.IconSettings, "Settings (Ctrl+,)", func() { thisRef.openSettings("") })
	start := widgets.NewRow(widgets.NewWidthBox(200, thisRef.org)).WithPadding(6, 0, 0, 0).WithAlign(layout.AlignCenter)
	thisRef.head = widgets.NewHeaderBar([]widget.Component{start}, nil,
		[]widget.Component{thisRef.me, thisRef.adminButton, thisRef.gear})

	thisRef.problemText = widgets.NewLabel("")
	thisRef.problemText.Tone = widgets.ToneWarning
	thisRef.problemText.Wrap = true
	thisRef.problemText.SetAccessibleName("Problem")
	thisRef.problemBar = widgets.NewBox(widgets.BackgroundSurfaceAlt, thisRef.problemText).WithPadding(16, 7, 16, 7).WithRules(style.EdgeBottom)
	thisRef.problemBar.SetVisible(false)

	thisRef.buildConversation()
	thisRef.places = widgets.NewStack(thisRef.chatView, thisRef.buildExplore(), thisRef.buildSearch())
	thisRef.details = widgets.NewBox(widgets.BackgroundWindow, thisRef.buildDetails())
	thisRef.details.SetVisible(false)
	// The details panel beside the conversation, resizable (the owner,
	// 2026-11-16): half the width until the user sets it, then theirs.
	thisRef.placesSlot = widgets.NewColumn().WithGap(0)
	thisRef.detailsSlot = widgets.NewColumn().WithGap(0)
	thisRef.panelSplit = widgets.NewSplitter(widgets.SplitColumns, thisRef.placesSlot, thisRef.detailsSlot)
	thisRef.panelSplit.Ratio, thisRef.panelSplit.MinA, thisRef.panelSplit.MinB = 0.5, 360, 320
	thisRef.panelSplit.OnRatioChanged = func(_, ratio float32) { thisRef.ui.PanelRatio = ratio; thisRef.saveState() }
	main := widgets.NewColumn().WithGap(0)
	main.AddFlex(thisRef.places, 1)
	thisRef.mainArea = main

	thisRef.split = widgets.NewSplitter(widgets.SplitColumns, thisRef.buildSidebar(), main)
	thisRef.split.Ratio, thisRef.split.MinA, thisRef.split.MinB = 0.24, 270, 560

	thisRef.chat = widgets.NewColumn(thisRef.head, thisRef.problemBar).WithGap(0)
	thisRef.chat.AddFlex(thisRef.split, 1)
	thisRef.signIn = newSignInScreen(thisRef)
	thisRef.frame = widgets.NewColumn().WithGap(0)
	thisRef.frame.AddFlex(thisRef.chat, 1)
	thisRef.root = newRoot(thisRef, thisRef.frame)
	thisRef.showView(viewChat)
	thisRef.showPane(paneChannels)
}

// drawTitle names the window after the org, and shows Admin to those who
// administer it.
func (thisRef *GUI) drawTitle() {
	title, org := "comms-chat-team", "comms-chat-team"
	if thisRef.state.Known && thisRef.state.Org.Name != "" {
		org = thisRef.state.Org.Name
		title = org + " · comms-chat-team"
	}
	if thisRef.org.Text != org {
		thisRef.org.SetText(org)
		thisRef.search.Placeholder = "Search " + org
		thisRef.search.Invalidate()
	}
	if title != thisRef.windowTitle {
		thisRef.windowTitle = title
		if thisRef.win != nil {
			thisRef.win.SetTitle(title)
		}
	}
	admin := thisRef.state.Known && thisRef.state.Me.Role.Admin()
	if thisRef.adminButton.Visible() != admin {
		thisRef.adminButton.SetVisible(admin)
		thisRef.head.RequestLayout()
	}
}

// showView puts a view in the conversation's place.
func (thisRef *GUI) showView(v view) {
	thisRef.view = v
	for i, page := range thisRef.places.Children() {
		page.SetVisible(view(i) == v)
	}
	thisRef.places.RequestLayout()
	thisRef.places.Invalidate()
}

// showPanel opens the details panel on p, or closes it for panelNone.
func (thisRef *GUI) showPanel(p panel) {
	thisRef.panel = p
	if p != panelThread {
		thisRef.closeThread()
	}
	thisRef.details.SetVisible(p != panelNone)
	thisRef.placePanel(p != panelNone)
	thisRef.drawDetails()
	thisRef.drawHeaderButtons()
	if p != panelThread && thisRef.topicListShown() {
		thisRef.drawTopicList()
	}
	thisRef.details.RequestLayout()
	thisRef.split.RequestLayout()
}

// placePanel puts the conversation beside the details panel in the
// splitter, or alone.
func (thisRef *GUI) placePanel(open bool) {
	if open == (thisRef.places.Parent() == widget.Component(thisRef.placesSlot)) {
		return
	}
	thisRef.mainArea.ClearChildren()
	if open {
		thisRef.placesSlot.AddFlex(thisRef.places, 1)
		thisRef.detailsSlot.AddFlex(thisRef.details, 1)
		thisRef.mainArea.AddFlex(thisRef.panelSplit, 1)
	} else {
		thisRef.placesSlot.Remove(thisRef.places)
		thisRef.detailsSlot.Remove(thisRef.details)
		thisRef.mainArea.AddFlex(thisRef.places, 1)
	}
	thisRef.mainArea.RequestLayout()
}

// togglePanel opens the details panel on p, or closes it when it shows p.
func (thisRef *GUI) togglePanel(p panel) {
	if thisRef.panel == p {
		thisRef.showPanel(panelNone)
		thisRef.composer.RequestFocus()
		return
	}
	thisRef.showPanel(p)
}

// back takes one step back, as Escape does: a popover, the details panel,
// search results or Browse, a topic.
func (thisRef *GUI) back() bool {
	switch {
	case thisRef.pop != nil && thisRef.pop.IsOpen():
		thisRef.pop.close()
	case thisRef.adminOpen:
		thisRef.closeAdmin()
	case thisRef.panel != panelNone:
		thisRef.showPanel(panelNone)
		thisRef.composer.RequestFocus()
	case thisRef.view != viewChat:
		if thisRef.view == viewSearch {
			thisRef.search.SetText("")
		}
		thisRef.showView(viewChat)
		thisRef.draw()
		thisRef.composer.RequestFocus()
	case !thisRef.whole():
		thisRef.openTopic("")
		thisRef.composer.RequestFocus()
	default:
		return false
	}
	return true
}

// problem is what is wrong now, in a sentence, or "": the worst first.
func (thisRef *GUI) problem() string {
	c := thisRef.state.Connection
	waiting := 0
	for _, item := range thisRef.state.Outbox {
		if item.State == clientapi.Pending {
			waiting++
		}
	}
	server := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c.Server, "wss://"), "ws://"), "/clients")
	switch {
	case thisRef.daemonLost:
		return "Reconnecting to comms-chat-teamd…"
	case c.State == clientapi.Connecting && waiting > 0:
		return fmt.Sprintf("Offline. %d %s will send when %s is back.", waiting, plural(waiting, "message", "messages"), server)
	case c.State == clientapi.Connecting:
		text := "Can't reach " + server + " · trying again"
		if c.Error != "" {
			text += " (" + c.Error + ")"
		}
		return text
	case c.State == clientapi.Syncing && time.Since(c.Since) > 2*time.Second:
		return "Catching up…"
	}
	return ""
}

// drawProblem shows the problem strip while there is one.
func (thisRef *GUI) drawProblem() {
	text := thisRef.problem()
	if c := thisRef.state.Connection; c.State == clientapi.Syncing && text == "" {
		go func() { // said if it lasts
			sleep(thisRef.ctx, 2100*time.Millisecond)
			thisRef.requestReload()
		}()
	}
	if text == "" {
		if thisRef.problemBar.Visible() {
			thisRef.problemBar.SetVisible(false)
			thisRef.chat.RequestLayout()
		}
		return
	}
	if thisRef.problemText.Text != text || !thisRef.problemBar.Visible() {
		thisRef.problemText.SetText(text)
		thisRef.problemBar.SetVisible(true)
		thisRef.chat.RequestLayout()
	}
}

// switcher is Ctrl+K: every conversation and every person, found as typed;
// a person opens the direct conversation with them.
func (thisRef *GUI) switcher() {
	var items []widgets.PaletteItem
	direct := map[string]bool{}
	for _, row := range thisRef.rows {
		c := row.channel
		if c == nil {
			continue
		}
		id := c.ID
		item := widgets.PaletteItem{Title: "# " + c.Name, Detail: c.Purpose, Icon: style.IconHash, Run: func() { thisRef.openChannel(id); thisRef.composer.RequestFocus() }}
		if c.Private {
			item.Icon = style.IconLock
		}
		if c.Direct {
			item.Title, item.Detail, item.Icon = thisRef.directName(c), "Direct message", style.IconUser
			if others := thisRef.others(c); len(others) == 1 {
				direct[others[0]] = true
			}
		}
		if c.Mentions > 0 {
			item.Shortcut = fmt.Sprintf("@%d", c.Mentions)
		} else if c.Unread > 0 {
			item.Shortcut = fmt.Sprint(c.Unread)
		}
		items = append(items, item)
	}
	for _, user := range thisRef.people() {
		if direct[user.ID] {
			continue
		}
		id := user.ID
		items = append(items, widgets.PaletteItem{Title: nameOf(user), Detail: "@" + user.Handle + " · new direct message", Icon: style.IconUser,
			Run: func() { thisRef.openDirect([]string{id}) }})
	}
	widgets.ShowCommandPalette(thisRef.root, items, widgets.PaletteOptions{Placeholder: "Jump to a channel or a person", MaxShown: 12})
}

// dip is v design pixels in c's look.
func dip(c widget.Component, v float32) float32 { return style.Dip(c.Look(), v) }
