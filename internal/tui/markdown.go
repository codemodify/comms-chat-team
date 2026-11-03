package tui

import (
	"github.com/codemodify/comms-chat-team/internal/mdlines"
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	"goframework.io/terminal/cells"
)

// spanOf is a run of a message's text in the terminal's styles: strong
// text bold, emphasis italic, code in the accent, links underlined, the
// marks (bars, bullets, addresses) muted; base the text's own.
func spanOf(run mdlines.Run, base ui.Style, theme *ui.Theme) ui.Span {
	style := base
	switch {
	case run.Muted:
		style = theme.Muted
	case run.Code:
		style = theme.Accent
	}
	if run.Bold {
		style.Attributes |= colors.Bold
	}
	if run.Italic {
		style.Attributes |= colors.Italic
	}
	if run.Strike {
		style.Attributes |= colors.Strikethrough
	}
	if run.Link != "" && !run.Muted {
		style.Attributes |= colors.Underline
	}
	return ui.Span{Text: run.Text, Style: style, Link: run.Link}
}

func spansOf(runs []mdlines.Run, base ui.Style, theme *ui.Theme) []ui.Span {
	spans := make([]ui.Span, len(runs))
	for i, run := range runs {
		spans[i] = spanOf(run, base, theme)
	}
	return spans
}

// cellWidth measures runs in cells.
func cellWidth(model cells.Model) mdlines.Width {
	return func(_ mdlines.Run, text string) float32 { return float32(model.Width(text)) }
}
