package gui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	client "goframework.io/app-plugin/client"
	ui "goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"

	// every engine, as the program links them (cmd/comms-chat-team-gui)
	_ "goframework.io/desktop-ui-themes-all"
	widgets "goframework.io/desktop-ui-widgets"
)

// lookIn moves look.json (and uitoolkit's, read where desktop-ui's is
// missing) into the test's own folders, and writes it naming shared; ""
// writes none.
func lookIn(t *testing.T, config, shared string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", filepath.Dir(config))
	if !strings.HasPrefix(style.AppearancePath(), config) || !strings.HasPrefix(style.UitoolkitAppearancePath(), config) {
		t.Fatalf("look.json is not in the test's folder: %s", style.AppearancePath())
	}
	os.Remove(style.AppearancePath())
	if shared == "" {
		return
	}
	if err := style.SaveAppearance(style.Appearance{Name: shared}); err != nil {
		t.Fatal(err)
	}
	if got := style.LoadAppearance().Name; got != shared {
		t.Fatalf("look.json says %q, written %q", got, shared)
	}
}

// The window's theme with no file of its own is Breeze light (the owner's
// light default for every app, 2026-11-15), whatever look.json says or
// with none; a pick of its own wins, the shared theme ("") included.
func TestTheDefaultThemeIsBreezeLight(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config")
	if len(style.ListThemes()) < 100 {
		t.Fatalf("%d packs linked: desktop-ui-themes-all is not", len(style.ListThemes()))
	}
	own := filepath.Join(t.TempDir(), themeFileName)
	for _, shared := range []string{"", "hangar", "adwaita", "breeze6-night"} {
		lookIn(t, config, shared)
		if got := StartTheme(own).Pack; got != "breeze6" {
			t.Errorf("look.json %q: %q, want breeze6", shared, got)
		}
		if got := StartTheme("").Pack; got != "breeze6" {
			t.Errorf("look.json %q, no file named: %q, want breeze6", shared, got)
		}
	}
	for _, kept := range []string{"win95", ""} {
		if err := style.SaveThemeOverride(own, style.ThemeOverride{Pack: kept}); err != nil {
			t.Fatal(err)
		}
		if got := StartTheme(own).Pack; got != kept {
			t.Errorf("kept %q, started in %q", kept, got)
		}
	}
}

// The window in Breeze light over look.json's hangar: the presence marks
// drawn (COMMS_CHAT_TEAM_SHOTS keeps the frame), then a pick in Account ›
// Appearance worn at once and kept in the window's file, look.json
// untouched, and the next start in it.
func TestAppearance(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config")
	lookIn(t, config, "hangar")
	path := filepath.Join(t.TempDir(), themeFileName)

	s := newStack(t)
	// as cmd/comms-chat-team-gui makes it: look.json's look, the window's own
	// theme written over it
	app := ui.New(ui.Options{Look: style.LoadAppearance().Look(), Theme: StartTheme(path), Headless: true, DisableLookWatch: true, AppID: "comms-chat-team-test"})
	if got := app.Appearance().Name; got != "breeze6" {
		t.Fatalf("started in %q over look.json's hangar, want breeze6", got)
	}
	win, err := app.NewWindow(platform.WindowOptions{Title: "comms-chat-team", Width: 1200, Height: 700})
	if err != nil {
		t.Fatal(err)
	}
	c, following := s.connect(t)
	g := New(c, app.Post)
	g.SetAppearance(app, path)
	g.SetWindow(win)
	following.Set(g)
	t.Cleanup(g.Close)
	win.SetContent(g.Root())
	g.Start()
	wait := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			app.DrainPosted()
			if done() {
				return
			}
		}
		t.Fatalf("waited too long for %s", what)
	}
	wait("the org", g.Ready)

	// bob online, in the direct conversations: the presence mark
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bob, err := client.Connect(ctx, client.Options{Address: s.address, Name: "bob", Version: "test", Token: s.bobToken})
	if err != nil {
		t.Fatal(err)
	}
	defer bob.Close()
	if _, err := chatapi.NewServer(bob).OpenDirect(ctx, []string{s.ana.UserID}); err != nil {
		t.Fatal(err)
	}
	wait("bob online", func() bool {
		for i := range g.rows {
			if strings.Contains(g.rowText(i), "Bob Smith, online") {
				return true
			}
		}
		return false
	})
	shot := func(name string) {
		if folder := os.Getenv("COMMS_CHAT_TEAM_SHOTS"); folder != "" {
			app.DrainPosted()
			if err := win.WritePNG(filepath.Join(folder, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	shot("breeze6.png")

	g.openSettings("appearance")
	if g.look == nil || len(g.look.Offered()) < 100 || g.look.Chosen() != "breeze6" || g.look.Own() != "breeze6" {
		t.Fatalf("the page: %v offered, chosen %q, own %q", g.look != nil && len(g.look.Offered()) >= 100, g.look.Chosen(), g.look.Own())
	}
	shot("appearance.png")
	// R253: the themes' table has the pane's room (no scroll view around
	// it), so the chosen theme's row is in its view and inside the window
	app.DrainPosted()
	win.Layout()
	app.PumpOnce()
	win.Layout()
	var themes *widgets.TableView
	widget.Walk(g.look.Component(), func(c widget.Component) {
		if table, ok := c.(*widgets.TableView); ok && themes == nil && table.RowCount >= 100 {
			themes = table
		}
	})
	if themes == nil {
		t.Fatal("no themes' table on the page")
	}
	// up to Settings' stack of pages (the dialog's own scroll view is past it)
	for c := widget.Component(themes).Parent(); c != nil; c = c.Parent() {
		if _, ok := c.(*widgets.Stack); ok {
			break
		}
		if _, ok := c.(*widgets.ScrollView); ok {
			t.Fatal("the themes' table sits in the page's scroll view: it can believe it shows more than the pane does")
		}
	}
	if lo, hi := themes.VisibleRange(); themes.Selected < lo || themes.Selected >= hi {
		t.Fatalf("the chosen row %d is out of the table's view %d..%d", themes.Selected, lo, hi)
	}
	row := themes.RowBounds(themes.Selected)
	if bottom := widget.DeviceOrigin(themes).Y + row.Max.Y; row.Max.Y > themes.LocalBounds().Max.Y || bottom > float32(win.Content().LocalBounds().Dy()) {
		t.Fatalf("the chosen row ends at %v (the table's %v, the window's %v)", row.Max.Y, themes.LocalBounds().Max.Y, win.Content().LocalBounds().Dy())
	}
	if err := g.look.Use("win95"); err != nil {
		t.Fatal(err)
	}
	app.DrainPosted()
	if got := app.Appearance().Name; got != "win95" {
		t.Fatalf("picked win95, the window is in %q", got)
	}
	shot("appearance-win95.png")
	if kept, err := style.LoadThemeOverride(path); err != nil || kept.Pack != "win95" {
		t.Fatalf("kept %+v, %v", kept, err)
	}
	if got := StartTheme(path).Pack; got != "win95" {
		t.Fatalf("the next start: %q, want the pick", got)
	}
	if got := style.LoadAppearance().Name; got != "hangar" {
		t.Fatalf("look.json was written: %q", got)
	}
	if err := g.look.Use(""); err != nil {
		t.Fatal(err)
	}
	app.DrainPosted()
	if got := app.Appearance().Name; got != "hangar" {
		t.Fatalf("the shared theme: %q, want look.json's hangar", got)
	}
	if got := StartTheme(path).Pack; got != "" {
		t.Fatalf("after the shared theme the next start: %q", got)
	}
}
