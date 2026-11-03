package tui

import (
	"strings"
	"testing"

	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	"goframework.io/terminal/cells"
)

// rowsOf lays an item out in the pane, each row as its text, and the
// spans of all the rows.
func rowsOf(t *testing.T, it item, width int) ([]string, []ui.Span) {
	t.Helper()
	var model cells.Model
	pane := &messagePane{model: model, items: []item{it}}
	pane.wrap(width, ui.ANSITheme())
	var rows []string
	var all []ui.Span
	for _, line := range pane.lines {
		var text strings.Builder
		for _, span := range line.spans {
			text.WriteString(span.Text)
		}
		rows = append(rows, text.String())
		all = append(all, line.spans...)
	}
	return rows, all
}

func TestMarkdownInThePane(t *testing.T) {
	text := "Deploy **today** at 5, see [the plan](https://acme.example/plan) and `make ship`\n" +
		"second line\n\n> quoted words that go on long enough to wrap\n\n- one\n- [x] two\n\n```\ncode  stays\n```"
	rows, spans := rowsOf(t, item{id: "m1", time: "09:00", author: "@ana", text: text, markdown: true, suffix: " (edited)"}, 40)
	want := []string{
		"09:00 @ana Deploy today at 5, see the",
		"           plan",
		"           (https://acme.example/plan)",
		"           and make ship",
		"           second line",
		"           ",
		"           │ quoted words that go on",
		"           │ long enough to wrap",
		"           ",
		"           • one",
		"           • ☑ two",
		"           ",
		"           code  stays (edited)",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the rows:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	styled := map[string]ui.Span{}
	for _, span := range spans {
		styled[strings.TrimSpace(span.Text)] = span
	}
	if styled["today"].Style.Attributes&colors.Bold == 0 || styled["plan"].Link != "https://acme.example/plan" ||
		styled["plan"].Style.Attributes&colors.Underline == 0 || styled["make ship"].Style != ui.ANSITheme().Accent {
		t.Fatalf("the styles: %+v", styled)
	}

	// Not Markdown: as it is.
	rows, _ = rowsOf(t, item{text: "**as is**"}, 40)
	if len(rows) != 1 || rows[0] != "**as is**" {
		t.Fatalf("plain: %q", rows)
	}
}
