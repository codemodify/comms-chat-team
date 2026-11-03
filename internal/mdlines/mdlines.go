// Package mdlines lays a message's Markdown (GitHub's, as the web UI
// reads it, through goframework.io's codecs-text-markdown) out in lines of
// styled runs, for the UIs that draw text themselves: the terminal's and
// the desktop's. Each UI measures and draws the runs its own way.
package mdlines

import (
	"strconv"
	"strings"

	markdown "goframework.io/codecs-text-markdown"
	"goframework.io/terminal/cells"
)

// Run is a piece of text in one style.
type Run struct {
	Text   string
	Bold   bool
	Italic bool
	Strike bool
	Code   bool   // a code span's or a code block's
	Muted  bool   // the UI's own marks: a quote's bar, a bullet, a link's address
	Bar    bool   // a quote's bar or a table's column rule: "│", which a UI may draw as a line
	Link   string // a link's destination
}

// Line is a line of a message before it is wrapped: its runs, after First
// on its first row and Rest on the rows it wraps to (a quote's bar, a list
// item's bullet and its indent).
type Line struct {
	First, Rest []Run
	Runs        []Run
}

// Lines reads text as Markdown into lines: a blank line between blocks,
// a line break typed kept (as chat keeps it), a link's address after its
// text when that differs, quotes behind a bar, list items behind their
// bullets or numbers, a table's cells between bars. At least one line.
func Lines(text string) []Line {
	document := markdown.Parse(text, markdown.GFM)
	var lines []Line
	for i, block := range document.Children {
		if i > 0 {
			lines = append(lines, Line{})
		}
		lines = blockLines(block, nil, nil, lines)
	}
	if len(lines) == 0 {
		lines = append(lines, Line{})
	}
	return lines
}

// Plain is text as it is, a line a line of it.
func Plain(text string) []Line {
	var lines []Line
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		lines = append(lines, Line{Runs: []Run{{Text: line}}})
	}
	return lines
}

func prefixed(prefix []Run, mark Run) []Run {
	return append(append([]Run{}, prefix...), mark)
}

func blockLines(block *markdown.Block, first, rest []Run, lines []Line) []Line {
	start := len(lines)
	add := func(runs []Run) {
		prefix := rest
		if len(lines) == start {
			prefix = first
		}
		lines = append(lines, Line{First: prefix, Rest: rest, Runs: runs})
	}
	switch block.Kind {
	case markdown.Paragraph, markdown.Heading:
		for _, runs := range inlineLines(block.Inlines, Run{Bold: block.Kind == markdown.Heading}) {
			add(runs)
		}
	case markdown.CodeBlock, markdown.HTMLBlock:
		for _, line := range strings.Split(strings.TrimSuffix(block.Literal, "\n"), "\n") {
			add([]Run{{Text: line, Code: block.Kind == markdown.CodeBlock}})
		}
	case markdown.ThematicBreak:
		add([]Run{{Text: "────────", Muted: true}})
	case markdown.BlockQuote:
		bar := Run{Text: "│ ", Muted: true, Bar: true}
		for i, child := range block.Children {
			childFirst := prefixed(rest, bar)
			if i == 0 {
				childFirst = prefixed(first, bar)
			}
			lines = blockLines(child, childFirst, prefixed(rest, bar), lines)
		}
	case markdown.List:
		for i, item := range block.Children {
			marker := "• "
			if block.List.Ordered {
				marker = strconv.Itoa(block.List.Number+i) + string(block.List.Delimiter) + " "
			}
			switch item.Task {
			case markdown.TaskOpen:
				marker += "☐ "
			case markdown.TaskDone:
				marker += "☑ "
			}
			itemFirst := prefixed(rest, Run{Text: marker, Muted: true})
			if i == 0 {
				itemFirst = prefixed(first, Run{Text: marker, Muted: true})
			}
			itemRest := prefixed(rest, Run{Text: strings.Repeat(" ", len([]rune(marker)))})
			for j, child := range item.Children {
				childFirst := itemFirst
				if j > 0 {
					childFirst = itemRest
				}
				lines = blockLines(child, childFirst, itemRest, lines)
			}
			if len(item.Children) == 0 {
				lines = append(lines, Line{First: itemFirst, Rest: itemRest})
			}
		}
	case markdown.Table:
		for row, cells := range block.Cells {
			var runs []Run
			for column, cell := range cells {
				if column > 0 {
					runs = append(runs, Run{Text: " │ ", Muted: true, Bar: true})
				}
				for _, line := range inlineLines(cell, Run{Bold: row == 0}) {
					runs = append(runs, line...)
				}
			}
			add(runs)
		}
	}
	if len(lines) == start {
		add(nil)
	}
	return lines
}

// inlineLines lays inlines out in lines, a line break ending one; style
// is the runs' (its Text unused).
func inlineLines(root *markdown.Inline, style Run) [][]Run {
	lines := [][]Run{nil}
	emit := func(run Run) { lines[len(lines)-1] = append(lines[len(lines)-1], run) }
	var walk func(inline *markdown.Inline, style Run)
	walk = func(inline *markdown.Inline, style Run) {
		for ; inline != nil; inline = inline.Next() {
			run := style
			switch inline.Kind {
			case markdown.Text, markdown.RawHTML:
				run.Text = inline.Text
				emit(run)
			case markdown.SoftBreak, markdown.HardBreak:
				lines = append(lines, nil)
			case markdown.CodeSpan:
				run.Text, run.Code = inline.Text, true
				emit(run)
			case markdown.Emphasis:
				run.Italic = true
				walk(inline.FirstChild(), run)
			case markdown.Strong:
				run.Bold = true
				walk(inline.FirstChild(), run)
			case markdown.Strikethrough:
				run.Strike = true
				walk(inline.FirstChild(), run)
			case markdown.Link:
				run.Link = inline.Destination
				walk(inline.FirstChild(), run)
				if label := inline.PlainText(); inline.Destination != "" && label != inline.Destination && strings.TrimPrefix(inline.Destination, "mailto:") != label {
					emit(Run{Text: " (" + inline.Destination + ")", Muted: true, Link: inline.Destination})
				}
			case markdown.Image:
				label := inline.PlainText()
				if label == "" {
					label = inline.Destination
				}
				emit(Run{Text: "🖼 " + label, Muted: true, Link: inline.Destination})
			}
		}
	}
	if root != nil {
		walk(root.FirstChild(), style)
	}
	return lines
}

// Width measures a run's text as a UI draws it.
type Width func(run Run, text string) float32

// Wrap breaks runs into rows: the first first wide, the others rest wide,
// at spaces where it can, inside a word (between its graphemes) where it
// must. Each run keeps its style; the spaces ending a row are dropped.
func Wrap(runs []Run, width Width, first, rest float32) [][]Run {
	var rows [][]Run
	var current []Run
	used, room := float32(0), first
	push := func(run Run, text string) {
		if n := len(current); n > 0 && sameStyle(current[n-1], run) {
			current[n-1].Text += text
		} else {
			run.Text = text
			current = append(current, run)
		}
	}
	end := func() {
		for n := len(current); n > 0; n = len(current) {
			current[n-1].Text = strings.TrimRight(current[n-1].Text, " ")
			if current[n-1].Text != "" {
				break
			}
			current = current[:n-1]
		}
		rows = append(rows, current)
		current, used, room = nil, 0, rest
	}
	for _, run := range runs {
		for _, word := range strings.SplitAfter(run.Text, " ") {
			if word == "" {
				continue
			}
			if used > 0 && used+width(run, strings.TrimRight(word, " ")) > room {
				end()
				if word = strings.TrimLeft(word, " "); word == "" {
					continue
				}
			}
			for used == 0 && width(run, strings.TrimRight(word, " ")) > room {
				// A word longer than a row: cut it.
				cut := ""
				for cluster := range cells.Clusters(word) {
					if cut != "" && width(run, cut+cluster) > room {
						break
					}
					cut += cluster
				}
				if cut == word {
					break
				}
				push(run, cut)
				end()
				word = word[len(cut):]
			}
			push(run, word)
			used += width(run, word)
		}
	}
	if len(current) > 0 || len(rows) == 0 {
		end()
	}
	return rows
}

func sameStyle(a, b Run) bool {
	a.Text, b.Text = "", ""
	return a == b
}

// Measure is the width of runs.
func Measure(runs []Run, width Width) float32 {
	total := float32(0)
	for _, run := range runs {
		total += width(run, run.Text)
	}
	return total
}
