package tui

import (
	"strings"

	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// TerminalKeys takes terminal-ui's own keys away (the owner, 2026-11-18:
// a TUI has the GUI's keys only): Ctrl+C quit, Ctrl+L redraw and Ctrl+Z
// suspend have no meaning in the GUI. The suite's Alt+X quit is not bound
// here: the GUI's Alt+X discards a message that was not sent (Discard on
// the outbox line), and the GUI's meaning wins until the owner settles
// the clash. The program calls it at once, so the starting screens have
// it too; Start calls it again.
func TerminalKeys(app *ui.App) {
	app.Bind("app.quit")
	app.Bind("app.redraw")
	app.Bind("app.suspend")
}

// keyMap is the GUI's keys as the terminal can send them (the owner,
// 2026-11-18): exactly the GUI's where the terminal speaks the kitty
// keyboard protocol (terminal-ui pushes it where the terminal has it); in
// an older one, which cannot send Shift+Enter, Ctrl+Shift+letter,
// Ctrl+punctuation or Ctrl+I, the same action on Alt+ that key as well,
// and the key hints line, which shows only there, says so.
type keyMap struct {
	kitty bool
}

// fallback is the key an older terminal sends for gui's action: Alt+ that
// key, or "" where the terminal sends gui itself.
func fallback(gui string) string {
	switch {
	case gui == "shift+enter":
		return "alt+enter"
	case gui == "ctrl+i", gui == "ctrl+,":
		return "alt+" + strings.TrimPrefix(gui, "ctrl+")
	case strings.HasPrefix(gui, "ctrl+shift+"):
		return "alt+shift+" + strings.TrimPrefix(gui, "ctrl+shift+")
	}
	return ""
}

// of is the keys bound for gui's action: gui alone under the kitty
// protocol; the Alt+ key first, then gui (which some terminals still send),
// in an older terminal.
func (thisRef keyMap) of(gui string) []string {
	if alt := fallback(gui); alt != "" && !thisRef.kitty {
		return []string{alt, gui}
	}
	return []string{gui}
}

// label is the key the person presses for gui's action here, as the key
// hints write it: "Ctrl+Shift+A", or "Alt+Shift+A" in an older terminal.
func (thisRef keyMap) label(gui string) string {
	return widgets.KeyLabel(thisRef.of(gui)[0])
}
