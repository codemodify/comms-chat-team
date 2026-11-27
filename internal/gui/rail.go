package gui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// The rail (the owner, 2026-11-16, after Slack's): a narrow column of icons
// at the far left that switches the sidebar's pane between the direct
// messages, the channels and search; the last one is remembered, with the
// details panel's width and the recent searches, in the window's own file
// in the data folder (comms-chat-team-gui-state.json, StateFile): what it
// remembers is state, not a setting (the owner, 2026-11-26).

const (
	paneDirect = iota
	paneChannels
	paneSearch
)

var paneNames = []string{"direct", "channels", "search"}

// uiState is what the window remembers of itself between runs.
type uiState struct {
	Pane       string   `json:"pane,omitempty"`
	PanelRatio float32  `json:"panelRatio,omitempty"` // the conversation's share beside the details panel
	Searches   []string `json:"searches,omitempty"`
}

func (thisRef *GUI) stateFile() string {
	if thisRef.statePath != "" {
		return thisRef.statePath
	}
	if thisRef.themeFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(thisRef.themeFile), stateFileName)
}

// SetStateFile names the file the window remembers itself in (StateFile's,
// in the data folder); before SetAppearance, which reads it. Without it,
// the file is beside the theme's.
func (thisRef *GUI) SetStateFile(path string) { thisRef.statePath = path }

// loadState reads what the window remembers (SetAppearance gives the
// folder); nothing changes when there is none.
func (thisRef *GUI) loadState() {
	path := thisRef.stateFile()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var kept uiState
	if json.Unmarshal(data, &kept) != nil {
		return
	}
	thisRef.ui = kept
	if i := slices.Index(paneNames, kept.Pane); i >= 0 {
		thisRef.showPane(i)
	}
	if kept.PanelRatio > 0.15 && kept.PanelRatio < 0.85 {
		thisRef.panelSplit.Ratio = kept.PanelRatio
	}
	thisRef.drawRecent()
}

func (thisRef *GUI) saveState() {
	path := thisRef.stateFile()
	if path == "" {
		return
	}
	data, err := json.MarshalIndent(thisRef.ui, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, data, 0o600)
}

func (thisRef *GUI) buildRail() widget.Component {
	button := func(icon style.ToolIcon, tip string, pane int) *widgets.IconButton {
		b := widgets.NewFlatIconButton(icon, tip, func() { thisRef.showPane(pane); thisRef.ui.Pane = paneNames[pane]; thisRef.saveState() })
		b.SetFocusOnClick(false)
		return b
	}
	thisRef.rail = []*widgets.IconButton{
		button(style.IconAt, "Direct messages", paneDirect),
		button(style.IconHash, "Channels", paneChannels),
		button(style.IconSearch, "Search (Ctrl+F)", paneSearch),
	}
	column := widgets.NewColumn().WithGap(6).WithPadding(8, 10, 8, 10)
	for _, b := range thisRef.rail {
		column.Add(b)
	}
	return widgets.NewBox(widgets.BackgroundSurface, column).WithRules(style.EdgeRight)
}

// showPane puts a pane of the rail's in the sidebar.
func (thisRef *GUI) showPane(pane int) {
	thisRef.pane = pane
	for i, page := range thisRef.panes.Children() {
		page.SetVisible(i == pane)
	}
	thisRef.panes.RequestLayout()
	thisRef.panes.Invalidate()
	thisRef.drawRail()
}

// drawRail marks the pane shown and counts what is unread on the rail's
// buttons: direct messages, mentions in the channels.
func (thisRef *GUI) drawRail() {
	if len(thisRef.rail) == 0 {
		return
	}
	direct, mentions, unread := 0, 0, 0
	for _, c := range thisRef.state.Channels {
		if !c.Member {
			continue
		}
		switch {
		case c.Direct:
			direct += int(c.Unread)
		default:
			mentions += int(c.Mentions)
			if c.Unread > 0 {
				unread++
			}
		}
	}
	badge := func(n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprint(n)
	}
	thisRef.rail[paneDirect].Badge = badge(direct)
	thisRef.rail[paneDirect].SetAction(strings.TrimSuffix(fmt.Sprintf("Direct messages (%d unread)", direct), " (0 unread)"))
	thisRef.rail[paneChannels].Badge = badge(mentions)
	thisRef.rail[paneChannels].SetAction(strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("Channels (%d mentions, %d with unread)", mentions, unread),
		" (0 mentions, 0 with unread)"), ""))
	for i, b := range thisRef.rail {
		b.Flat = i != thisRef.pane
		b.Invalidate()
	}
}

// --- the search pane

func (thisRef *GUI) buildSearchPane() widget.Component {
	help := muted("Words, and from:@handle, in:#channel, topic:title, before:2026-11-03, after:2026-11-01.")
	help.Scale = 0.88
	recent := widgets.NewLabel("RECENT")
	recent.Bold, recent.Tone, recent.Scale = true, widgets.ToneMuted, 0.8
	thisRef.recentList = newClickList(func(i int) string {
		if i < len(thisRef.ui.Searches) {
			return thisRef.ui.Searches[i]
		}
		return ""
	}, func(i int) {
		if i >= 0 && i < len(thisRef.ui.Searches) {
			thisRef.search.SetText(thisRef.ui.Searches[i])
			thisRef.runSearch(thisRef.ui.Searches[i])
		}
	})
	thisRef.recentList.Sidebar = true
	thisRef.recentList.SetAccessibleName("Recent searches")
	column := widgets.NewColumn(widgets.NewColumn(thisRef.search, help).WithGap(8).WithPadding(6, 6, 6, 4), widgets.NewColumn(recent).WithPadding(6, 8, 6, 2)).WithGap(4)
	column.AddFlex(thisRef.recentList, 1)
	return column
}

// noteSearch keeps a query first among the recent searches.
func (thisRef *GUI) noteSearch(query string) {
	kept := []string{query}
	for _, q := range thisRef.ui.Searches {
		if q != query && len(kept) < 12 {
			kept = append(kept, q)
		}
	}
	thisRef.ui.Searches = kept
	thisRef.drawRecent()
	thisRef.saveState()
}

func (thisRef *GUI) drawRecent() {
	if thisRef.recentList == nil {
		return
	}
	thisRef.recentList.Count = len(thisRef.ui.Searches)
	thisRef.recentList.RequestLayout()
	thisRef.recentList.Invalidate()
}
