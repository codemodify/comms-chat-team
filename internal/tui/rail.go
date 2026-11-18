package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// The rail, as the GUI's (the owner, 2026-11-16, after Slack's): a narrow
// column at the far left that switches the sidebar between the direct
// messages, the channels and search, with what is unread on its buttons;
// the pane last shown is remembered with the recent searches. Search's
// results and Browse channels (Ctrl+Shift+J) take the conversation's
// place, as in the GUI; Escape goes back.

const (
	paneDirect = iota
	paneChannels
	paneSearch
)

var paneNames = []string{"direct", "channels", "search"}

// What the middle shows: the conversation, search's results, or Browse.
const (
	viewChat = iota
	viewSearch
	viewBrowse
)

// railState is what the rail and its panes hold.
type railState struct {
	shownPane int
	rail      []*widgets.Button
	side      *ui.Flex // the rail's panes, one shown
	panes     []*ui.Flex
	dmStart   int // where the direct conversations start in entries
	channels  *widgets.List
	directs   *widgets.List
	newDirect *widgets.Button

	searchField *widgets.Input
	recentList  *widgets.List

	view        int
	middle      *ui.Flex // the conversation, the results or Browse
	chatView    *ui.Flex
	searchView  *ui.Flex
	searchTitle *widgets.Label
	searchNote  *widgets.Label
	hitList     *widgets.List
	hits        []chatapi.SearchHit
	searchQuery string

	browseView   *ui.Flex
	browseQuery  *widgets.Input
	browseShow   []*widgets.Button // All, Not joined, Joined, Archived
	browseShown  int
	browseNone   *widgets.Label
	browseList   *widgets.List
	browseRows   []*clientapi.Channel
	browseButton *widgets.Button
	directory    map[string]chatapi.DirectoryEntry
}

// heading is a pane's header: its words in capitals, muted and bold, as
// the GUI's, with its buttons at the right.
func heading(title string, buttons ...ui.Widget) *ui.Flex {
	label := widgets.NewLabel(strings.ToUpper(title))
	label.SetTone(widgets.ToneMuted)
	label.SetTruncate(widgets.TruncateEnd)
	label.SetWidth(ui.Fill(1))
	row := ui.Row(append([]ui.Widget{label}, buttons...)...)
	row.SetGap(1)
	return row
}

func flatButton(title string, press func()) *widgets.Button {
	b := widgets.NewButton(title, press)
	b.SetFlat(true)
	return b
}

// buildRail makes the rail, the sidebar's three panes and the middle's
// views; New puts them in the row.
func (thisRef *TUI) buildRail(center *ui.Flex) (rail *ui.Flex, side *ui.Flex, middle *ui.Flex) {
	r := &thisRef.railState
	button := func(title, name string, pane int) *widgets.Button {
		b := flatButton(title, func() { thisRef.choosePane(pane) })
		b.SetName(name)
		return b
	}
	r.rail = []*widgets.Button{button("@", "rail.direct", paneDirect), button("#", "rail.channels", paneChannels), button("⌕", "rail.search", paneSearch)}
	rail = ui.Column(r.rail[0], r.rail[1], r.rail[2])
	rail.SetWidth(ui.Cells(5))

	// Direct messages: + a new one (Ctrl+O).
	r.directs = widgets.NewList(0, func(painter *ui.Painter, index int, style ui.Style) {
		thisRef.paintEntry(painter, r.dmStart+index, style)
	})
	r.directs.OnSelect(func(index int) { thisRef.openEntry(r.dmStart + index) })
	r.directs.OnActivate(func(index int) { thisRef.openEntry(r.dmStart + index); thisRef.composer.Focus() })
	r.directs.SetHeight(ui.Fill(1))
	r.newDirect = flatButton("+", thisRef.showNewDirect)
	direct := ui.Column(heading("Direct messages", r.newDirect), r.directs)

	// Channels: + a new one (Ctrl+N), Browse (Ctrl+Shift+J).
	r.channels = widgets.NewList(0, thisRef.paintEntry)
	r.channels.OnSelect(func(index int) { thisRef.openEntry(index) })
	r.channels.OnActivate(func(index int) { thisRef.openEntry(index); thisRef.composer.Focus() })
	r.channels.SetHeight(ui.Fill(1))
	channels := ui.Column(heading("Channels", flatButton("+", thisRef.showNewChannel), flatButton("Browse", thisRef.openBrowse)), r.channels)

	// Search: the field, what it understands, the recent searches.
	r.searchField = widgets.NewInput("Search")
	r.searchField.OnSubmit(thisRef.runSearch)
	help := widgets.NewLabel("Words, and from:@handle, in:#channel, topic:title, before:2026-11-03, after:2026-11-01.")
	help.SetWrap(true)
	help.SetTone(widgets.ToneMuted)
	recent := widgets.NewLabel("RECENT")
	recent.SetTone(widgets.ToneMuted)
	r.recentList = widgets.NewList(0, func(painter *ui.Painter, index int, style ui.Style) {
		if index < len(thisRef.searches) {
			painter.Text(1, 0, thisRef.searches[index], style)
		}
	})
	r.recentList.OnActivate(func(index int) {
		if index >= 0 && index < len(thisRef.searches) {
			q := thisRef.searches[index]
			r.searchField.SetText(q)
			thisRef.runSearch(q)
		}
	})
	r.recentList.SetHeight(ui.Fill(1))
	search := ui.Column(r.searchField, help, recent, r.recentList)
	search.SetGap(1)

	r.panes = []*ui.Flex{direct, channels, search}
	side = ui.Column(direct, channels, search)
	side.SetBorder(true, "")
	r.side = side

	r.chatView = center
	r.chatView.SetHeight(ui.Fill(1))
	thisRef.buildSearchView()
	thisRef.buildBrowseView()
	middle = ui.Column(r.chatView, r.searchView, r.browseView)
	middle.SetWidth(ui.Fill(1))
	r.middle = middle
	thisRef.showPane(paneChannels)
	thisRef.showView(viewChat)
	return rail, side, middle
}

// choosePane shows a pane of the rail's and remembers it.
func (thisRef *TUI) choosePane(pane int) {
	thisRef.showPane(pane)
	thisRef.saveState()
	// as the GUI's rail, which takes no focus: the keyboard stays in the
	// composer, but in search's field for the search pane
	if pane == paneSearch {
		thisRef.searchField.Focus()
	} else {
		thisRef.composer.Focus()
	}
}

func (thisRef *TUI) showPane(pane int) {
	thisRef.shownPane = pane
	for i, p := range thisRef.panes {
		p.SetHidden(i != pane)
	}
	thisRef.drawRail()
}

// drawRail marks the pane shown and counts what is unread on the rail:
// direct messages, mentions in the channels.
func (thisRef *TUI) drawRail() {
	direct, mentions := 0, 0
	for _, c := range thisRef.state.Channels {
		if !c.Member {
			continue
		}
		if c.Direct {
			direct += int(c.Unread)
		} else {
			mentions += int(c.Mentions)
		}
	}
	title := func(mark string, n int) string {
		if n == 0 {
			return mark
		}
		return fmt.Sprintf("%s%d", mark, min(n, 99))
	}
	thisRef.rail[paneDirect].SetTitle(title("@", direct))
	thisRef.rail[paneChannels].SetTitle(title("#", mentions))
	for i, b := range thisRef.rail {
		b.SetOn(i == thisRef.shownPane)
	}
}

// focusSearch shows the search pane and puts the keyboard in its field
// (Ctrl+F), as the GUI's.
func (thisRef *TUI) focusSearch() {
	thisRef.showPane(paneSearch)
	thisRef.saveState()
	thisRef.searchField.Focus()
	thisRef.searchField.Select(0, len(thisRef.searchField.Text()))
}

// showView puts the conversation, search's results or Browse in the
// middle; the topics' pane is the conversation's.
func (thisRef *TUI) showView(view int) {
	thisRef.view = view
	thisRef.chatView.SetHidden(view != viewChat)
	thisRef.searchView.SetHidden(view != viewSearch)
	thisRef.browseView.SetHidden(view != viewBrowse)
	if thisRef.topicList != nil {
		thisRef.topicList.SetHidden(view != viewChat)
	}
}

// --- search's results

func (thisRef *TUI) buildSearchView() {
	r := &thisRef.railState
	r.searchTitle = widgets.NewLabel("Search")
	r.searchTitle.SetTruncate(widgets.TruncateEnd)
	r.searchTitle.SetWidth(ui.Fill(1))
	r.searchNote = widgets.NewLabel("")
	r.searchNote.SetTone(widgets.ToneMuted)
	r.searchNote.SetWrap(true)
	r.hitList = widgets.NewList(0, thisRef.paintHit)
	r.hitList.SetName("search.results")
	r.hitList.OnActivate(thisRef.openHit)
	r.hitList.SetHeight(ui.Fill(1))
	head := ui.Row(r.searchTitle, flatButton("×", func() { thisRef.back() }))
	r.searchView = ui.Column(head, r.searchNote, r.hitList)
	r.searchView.SetBorder(true, "")
	r.searchView.SetHeight(ui.Fill(1))
}

// runSearch finds the messages a query matches and shows them in the
// conversation's place, newest first.
func (thisRef *TUI) runSearch(query string) {
	query = strings.TrimSpace(query)
	if query == "" || !thisRef.known {
		return
	}
	thisRef.saveDraft()
	thisRef.noteSearch(query)
	thisRef.recentList.SetCount(len(thisRef.searches))
	thisRef.searchQuery = query
	thisRef.searchTitle.SetText(" Results for “" + query + "”")
	thisRef.searchNote.SetText("Searching…")
	thisRef.hits = nil
	thisRef.hitList.SetCount(0)
	thisRef.showView(viewSearch)
	thisRef.app.Go(func(ctx context.Context) {
		results, err := thisRef.client.Search(ctx, chatapi.SearchQuery{Query: query, Limit: 100})
		thisRef.app.Do(func() {
			if query != thisRef.searchQuery {
				return
			}
			if err != nil {
				thisRef.searchNote.SetText("Not searched: " + message(err))
				return
			}
			thisRef.hits = results.Hits
			thisRef.hitList.SetCount(len(results.Hits))
			thisRef.hitList.SetSelected(0)
			switch {
			case len(results.Hits) == 0:
				thisRef.searchNote.SetText("Nothing found for “" + query + "”.")
			case results.More:
				thisRef.searchNote.SetText(fmt.Sprintf("The newest %d found; other words find the rest.", len(results.Hits)))
			default:
				thisRef.searchNote.SetText(fmt.Sprintf("%d found.", len(results.Hits)))
			}
			if thisRef.view == viewSearch && len(results.Hits) > 0 {
				thisRef.hitList.Focus()
			}
		})
	})
}

// hitWhere is a result's conversation: "#general", "ana", "#x › topic".
func (thisRef *TUI) hitWhere(hit chatapi.SearchHit) string {
	where := "#" + nameOf(thisRef.state, hit.Message.ChannelID)
	for i := range thisRef.state.Channels {
		if c := &thisRef.state.Channels[i]; c.ID == hit.Message.ChannelID && c.Direct {
			where = thisRef.directName(c)
		}
	}
	return where
}

// paintHit draws a result: where, who and when, then the words around what
// was found, those found in bold.
func (thisRef *TUI) paintHit(painter *ui.Painter, index int, style ui.Style) {
	if index >= len(thisRef.hits) {
		return
	}
	theme := painter.Theme()
	hit := thisRef.hits[index]
	where := thisRef.hitWhere(hit) + " · @" + thisRef.handles[hit.Message.AuthorID] + " · " + live.Ago(hit.Message.Created, time.Now()) + "  "
	x := painter.Text(1, 0, where, mergeBackground(theme.Muted, style)) + 1
	for i, part := range strings.Split(strings.ReplaceAll(hit.Snippet, "\n", " "), "\x02") {
		found, rest, marked := strings.Cut(part, "\x03")
		if i == 0 || !marked {
			x += painter.Text(x, 0, part, style)
			continue
		}
		x += painter.Text(x, 0, found, bold(style)) // in bold, as the GUI's
		x += painter.Text(x, 0, rest, style)
	}
}

// openHit opens a message found where it is.
func (thisRef *TUI) openHit(index int) {
	if index < 0 || index >= len(thisRef.hits) {
		return
	}
	m := thisRef.hits[index].Message
	thisRef.searchField.SetText("")
	thisRef.showView(viewChat)
	thisRef.openChannel(m.ChannelID)
	if m.TopicID != "" {
		thisRef.openTopic(m.TopicID)
	}
	thisRef.composer.Focus()
}

// --- Browse channels

func (thisRef *TUI) buildBrowseView() {
	r := &thisRef.railState
	title := widgets.NewLabel(" Browse channels")
	title.SetWidth(ui.Fill(1))
	head := ui.Row(title, flatButton("×", func() { thisRef.back() }))
	r.browseQuery = widgets.NewInput("Find a channel by its name or purpose")
	r.browseQuery.OnChange(func(string) { thisRef.drawBrowse() })
	r.browseQuery.OnSubmit(func(string) {
		if len(thisRef.browseRows) > 0 {
			thisRef.browseOpen(max(thisRef.browseList.Selected(), 0))
		}
	})
	r.browseShow = nil
	var show []ui.Widget
	for i, words := range []string{"All", "Not joined", "Joined", "Archived"} {
		b := flatButton(words, func() { thisRef.browseShown = i; thisRef.drawBrowse() })
		r.browseShow = append(r.browseShow, b)
		show = append(show, b)
	}
	showRow := ui.Row(show...)
	showRow.SetGap(1)
	r.browseNone = widgets.NewLabel("")
	r.browseNone.SetTone(widgets.ToneMuted)
	r.browseNone.SetWrap(true)
	r.browseList = widgets.NewList(0, thisRef.paintBrowse)
	r.browseList.SetName("browse.channels")
	r.browseList.OnActivate(thisRef.browseOpen)
	r.browseList.OnSelect(func(int) { thisRef.drawBrowseButton() })
	r.browseList.SetHeight(ui.Fill(1))
	// the GUI's Join (or Open) over the card under the pointer, else the
	// one selected: here the one selected
	r.browseButton = widgets.NewButton("Join", thisRef.browseJoin)
	r.browseButton.SetPrimary(true)
	r.browseView = ui.Column(head, r.browseQuery, showRow, r.browseNone, r.browseList, ui.Row(r.browseButton))
	r.browseView.SetBorder(true, "")
	r.browseView.SetHeight(ui.Fill(1))
}

// openBrowse puts Browse channels in the conversation's place
// (Ctrl+Shift+J).
func (thisRef *TUI) openBrowse() {
	if !thisRef.known {
		return
	}
	thisRef.saveDraft()
	thisRef.browseQuery.SetText("")
	thisRef.showView(viewBrowse)
	thisRef.drawBrowse()
	thisRef.browseQuery.Focus()
	thisRef.app.Go(func(ctx context.Context) {
		entries, err := thisRef.client.Directory(ctx, chatapi.DirectoryQuery{Archived: true, Limit: 1000})
		if err != nil {
			return
		}
		thisRef.app.Do(func() {
			thisRef.directory = map[string]chatapi.DirectoryEntry{}
			for _, e := range entries {
				thisRef.directory[e.Channel.ID] = e
			}
			thisRef.browseList.Invalidate()
		})
	})
}

// drawBrowse lists the channels the find and the choice above show.
func (thisRef *TUI) drawBrowse() {
	if thisRef.browseList == nil {
		return
	}
	query := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(thisRef.browseQuery.Text(), "#")))
	show := thisRef.browseShown
	for i, b := range thisRef.browseShow {
		b.SetOn(i == show)
	}
	thisRef.browseRows = thisRef.browseRows[:0]
	for i := range thisRef.state.Channels {
		c := &thisRef.state.Channels[i]
		if c.Direct || c.Private && !c.Member {
			continue
		}
		switch {
		case show == 0 && c.Archived, show == 1 && (c.Member || c.Archived), show == 2 && (!c.Member || c.Archived), show == 3 && !c.Archived:
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(c.Name+" "+c.Purpose), query) {
			continue
		}
		thisRef.browseRows = append(thisRef.browseRows, c)
	}
	slices.SortFunc(thisRef.browseRows, func(a, b *clientapi.Channel) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	l := thisRef.browseList
	l.SetCount(len(thisRef.browseRows))
	l.SetSelected(min(max(l.Selected(), 0), len(thisRef.browseRows)-1))
	none := ""
	if len(thisRef.browseRows) == 0 {
		none = "No channels here."
		if query != "" {
			none = "No channels match “" + query + "”. New channel (+ in the sidebar, Ctrl+N) makes #" + channelSlug(query) + "."
		}
	}
	thisRef.browseNone.SetText(none)
	thisRef.browseNone.SetHidden(none == "")
	thisRef.drawBrowseButton()
}

// drawBrowseButton names the button for the channel selected: Join, or
// Open one the user is in.
func (thisRef *TUI) drawBrowseButton() {
	i := thisRef.browseList.Selected()
	if i < 0 || i >= len(thisRef.browseRows) {
		thisRef.browseButton.SetHidden(true)
		return
	}
	thisRef.browseButton.SetHidden(false)
	if thisRef.browseRows[i].Member {
		thisRef.browseButton.SetTitle("Open")
	} else {
		thisRef.browseButton.SetTitle("Join")
	}
}

// paintBrowse draws a channel to browse: its name, then its purpose,
// members, when it was last active, its group, topics, its bridge; Joined ✓
// at the right.
func (thisRef *TUI) paintBrowse(painter *ui.Painter, index int, style ui.Style) {
	if index >= len(thisRef.browseRows) {
		return
	}
	theme := painter.Theme()
	c := thisRef.browseRows[index]
	title := "# " + c.Name
	if c.Private {
		title = "🔒 " + c.Name
	}
	x := painter.Text(1, 0, title, bold(style)) + 3
	var line []string
	if c.Purpose != "" {
		line = append(line, c.Purpose)
	}
	n := len(c.Members)
	if e, ok := thisRef.directory[c.ID]; ok {
		n = e.Members
	}
	if n > 0 {
		line = append(line, fmt.Sprintf("%d %s", n, plural(n, "member", "members")))
	}
	if e, ok := thisRef.directory[c.ID]; ok && !e.LastActive.IsZero() {
		line = append(line, "active "+live.Ago(e.LastActive, time.Now()))
	}
	for _, g := range thisRef.state.Groups {
		if g.ID == c.GroupID {
			line = append(line, g.Name)
		}
	}
	if c.Topics == chatapi.TopicsRequired {
		line = append(line, "topics")
	}
	if c.Bridge != "" {
		line = append(line, "⇄ "+platformName(c.Bridge))
	}
	painter.Text(x, 0, strings.Join(line, " · "), mergeBackground(theme.Muted, style))
	if c.Member {
		tag := "Joined ✓"
		painter.Text(painter.Size().Width-painter.Width(tag)-1, 0, tag, bold(mergeBackground(theme.Success, style)))
	}
}

// browseOpen previews a channel (or opens one the user is in).
func (thisRef *TUI) browseOpen(index int) {
	if index < 0 || index >= len(thisRef.browseRows) {
		return
	}
	id := thisRef.browseRows[index].ID
	thisRef.showView(viewChat)
	thisRef.openChannel(id)
	thisRef.composer.Focus()
}

// browseJoin joins the channel selected and opens it, or opens one the user
// is in.
func (thisRef *TUI) browseJoin() {
	i := thisRef.browseList.Selected()
	if i < 0 || i >= len(thisRef.browseRows) {
		return
	}
	c := thisRef.browseRows[i]
	if c.Member {
		thisRef.browseOpen(i)
		return
	}
	id, name := c.ID, c.Name
	thisRef.app.Go(func(ctx context.Context) {
		err := thisRef.client.JoinChannel(ctx, id)
		thisRef.app.Do(func() {
			if err != nil {
				widgets.Notify(thisRef.app, "Not joined: "+message(err), widgets.Failure)
				return
			}
			widgets.Notify(thisRef.app, "You joined #"+name+".", widgets.Success)
			thisRef.showView(viewChat)
			thisRef.openChannel(id)
			thisRef.composer.Focus()
		})
	})
}
