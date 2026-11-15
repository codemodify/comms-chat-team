package gui

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui-widgets/owntheme"
	"goframework.io/desktop-ui/style"
	disk "goframework.io/vfs-source-disk"
)

// The look. Every desktop-ui program shares the person's look.json
// (style.AppearancePath); the window may have a theme of its own over it,
// picked in Account › Appearance (goframework R218's
// desktop-ui-widgets/owntheme: desktop-ui's application level of the theme
// cascade, kept in a file of the program's own). Until one is picked, or
// the shared one chosen there, the window is Breeze light: the owner's
// light default for every app (2026-11-15), whatever look.json says.

// themeFileName is the window's theme file, in the client side's settings
// folder.
const themeFileName = "comms-chat-team-gui-theme.json"

// ThemeFile is where the window keeps its own theme:
// ~/.config/comms-chat-team/comms-chat-team-gui-theme.json on Linux.
func ThemeFile() (string, error) {
	places, err := disk.UserPlaces(clientconf.Places)
	if err != nil {
		return "", err
	}
	return filepath.Join(places.Config, themeFileName), nil
}

// StartTheme is the theme the window starts with: the one its file keeps
// (a pack of its own, or none: the shared theme), else Breeze light.
func StartTheme(path string) style.ThemeOverride {
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			if kept, err := style.LoadThemeOverride(path); err == nil {
				return kept
			}
		}
	}
	return style.ThemeOverride{Pack: lightPack()}
}

// lightPack is the theme the window has by default: Breeze light
// ("breeze6") wherever the build links Breeze (every system, through
// desktop-ui-themes-all), else the light look of the system's own engine
// (Windows' Fluent, macOS' Tahoe), else any light pack of the build; ""
// when it has none.
func lightPack() string {
	candidates := []string{"breeze6"}
	switch runtime.GOOS {
	case "windows":
		candidates = append(candidates, "fluent", "win10")
	case "darwin":
		candidates = append(candidates, "tahoe", "bigsur")
	default:
		candidates = append(candidates, "adwaita", "breeze")
	}
	for _, name := range candidates {
		if pack, ok := style.LoadTheme(name); ok && pack.Palette == style.ThemeLight {
			return pack.Name
		}
	}
	for _, pack := range style.ListThemes() {
		if pack.Palette == style.ThemeLight {
			return pack.Name
		}
	}
	return ""
}

// SetAppearance gives the window the application it runs in and the file
// its own theme is kept in, for Account › Appearance; without them that
// item says it is not there.
func (thisRef *GUI) SetAppearance(app *ui.Application, path string) {
	thisRef.app, thisRef.themeFile = app, path
}

// appearance shows the window's own theme (owntheme's page): a pick
// applies at once and is kept in the window's file, never in look.json.
func (thisRef *GUI) appearance() {
	if thisRef.app == nil || thisRef.themeFile == "" {
		thisRef.toast("Appearance: not available in this window")
		return
	}
	thisRef.look = owntheme.New(thisRef.app, thisRef.themeFile, "comms-chat-team")
	note := widgets.NewLabel("A theme picked here is this window's alone and applies at once. Until one is picked, comms-chat-team is in Breeze light.")
	note.Wrap = true
	note.Tone = widgets.ToneMuted
	body := widgets.NewColumn(note).WithGap(8)
	body.AddFlex(thisRef.look.Component(), 1)
	done := widgets.NewButton("Close", thisRef.close)
	thisRef.dialog("Appearance", widgets.NewWidthBox(560, widgets.NewHeightBox(420, body)), done, done)
}
