// Package chatmd is Markdown as a chat reads it: the line endings typed
// in a paragraph are line breaks (as GitHub's comments and Slack read
// them), where CommonMark joins the lines. Each UI reads a message's
// Markdown through Breaks first (goframework-gaps.md #15).
package chatmd

import "strings"

// Breaks marks each line ending typed in a paragraph as a line break:
// two spaces before it, outside code fences, where the next line is not
// blank. A break at a block's end is nothing in Markdown, so lists,
// headings and tables are as they were.
func Breaks(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	fence := ""
	for i, line := range lines {
		if mark := fenceOf(line); mark != "" {
			switch {
			case fence == "":
				fence = mark
			case strings.HasPrefix(mark, fence) && strings.TrimSpace(strings.TrimLeft(line, " "+fence[:1])) == "":
				fence = "" // a closing fence: at least as long, nothing after it
			}
			continue
		}
		if fence != "" || i == len(lines)-1 || strings.TrimSpace(line) == "" || strings.TrimSpace(lines[i+1]) == "" ||
			strings.HasSuffix(line, "  ") || strings.HasSuffix(line, "\\") {
			continue
		}
		lines[i] = line + "  "
	}
	return strings.Join(lines, "\n")
}

// fenceOf is a line's code fence (three or more ` or ~, indented 3 spaces
// at most), "" for none.
func fenceOf(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return ""
	}
	n := len(trimmed) - len(strings.TrimLeft(trimmed, trimmed[:1]))
	if n < 3 {
		return ""
	}
	return trimmed[:n]
}
