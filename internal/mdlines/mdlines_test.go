package mdlines

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func textOf(runs []Run) string {
	var b strings.Builder
	for _, run := range runs {
		b.WriteString(run.Text)
	}
	return b.String()
}

// rows lays text out width characters wide, each row with its prefix.
func rows(text string, width float32) []string {
	measure := func(_ Run, text string) float32 { return float32(utf8.RuneCountInString(text)) }
	var out []string
	for _, line := range Lines(text) {
		for i, row := range Wrap(line.Runs, measure, width-Measure(line.First, measure), width-Measure(line.Rest, measure)) {
			prefix := line.Rest
			if i == 0 {
				prefix = line.First
			}
			out = append(out, textOf(prefix)+textOf(row))
		}
	}
	return out
}

func TestLines(t *testing.T) {
	got := rows("> a quote\n> - in a list that wraps here\n\n1. first\n2. second\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\naveryveryverylongword", 16)
	want := []string{
		"│ a quote",
		"│ • in a list",
		"│   that wraps",
		"│   here",
		"",
		"1. first",
		"2. second",
		"",
		"a │ b",
		"1 │ 2",
		"",
		"averyveryverylon",
		"gword",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	lines := Lines("**bold _both_** `code` ~~gone~~ [x](https://x.example)")
	runs := lines[0].Runs
	if !runs[0].Bold || !runs[1].Bold || !runs[1].Italic || !runs[3].Code || !runs[5].Strike || runs[7].Link != "https://x.example" ||
		textOf(runs[8:]) != " (https://x.example)" || !runs[8].Muted {
		t.Fatalf("the runs: %+v", runs)
	}
	if plain := Plain("**as is**\nsecond"); len(plain) != 2 || textOf(plain[0].Runs) != "**as is**" {
		t.Fatalf("plain: %+v", plain)
	}
}
