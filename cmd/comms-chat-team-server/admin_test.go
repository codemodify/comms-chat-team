package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	for text, want := range map[string]time.Duration{"7d": 7 * 24 * time.Hour, "0": 0, "15m": 15 * time.Minute, "1d": 24 * time.Hour, " 12h ": 12 * time.Hour} {
		if got, err := parseDuration(text); err != nil || got != want {
			t.Errorf("%q: %v, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "d", "-1d", "xd", "soon"} {
		if _, err := parseDuration(text); err == nil {
			t.Errorf("%q taken", text)
		}
	}
}

// FuzzParseDuration: any text is a duration, never negative in days, or
// refused; never a panic.
func FuzzParseDuration(f *testing.F) {
	for _, seed := range []string{"7d", "0", "15m", "-1d", "99999999999999999999d", "1h30m", ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got, err := parseDuration(text)
		if err == nil && strings.HasSuffix(strings.TrimSpace(text), "d") && got < 0 {
			t.Fatalf("%q made %v", text, got)
		}
	})
}

// FuzzParseSettings: key=value,key=value read into keys without a comma
// or an equals sign, never a panic.
func FuzzParseSettings(f *testing.F) {
	for _, seed := range []string{"url=https://a/b,poll=1", "", ",,,", "a==b", " k = v ", "=v"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		for key, value := range parseSettings(text) {
			if strings.ContainsAny(key, ",=") || strings.Contains(value, ",") {
				t.Fatalf("%q made %q=%q", text, key, value)
			}
		}
	})
}
