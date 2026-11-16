package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	client "goframework.io/app-plugin/client"
	"goframework.io/desktop-ui/platform"
)

// TestSignInScreen: a daemon signed out fills the window with the sign-in
// screen, the server's address filled in; a handle and password sign in,
// and the chat comes in its place.
func TestSignInScreen(t *testing.T) {
	s := newStackWith(t, true)
	w := open(t, s)
	w.waitFor("the sign-in screen", func() bool { return w.gui.signingIn && w.gui.signIn.server.Text == s.address })
	w.shot("signin.png")
	screen := w.gui.signIn
	w.session.Focus(screen.handle)
	w.session.Type("ana")
	w.session.Focus(screen.secret)
	w.session.Type("wrong horse")
	w.session.Key(platform.KeyReturn)
	w.waitFor("refused", func() bool { return strings.Contains(screen.message.Text, "wrong handle, password or code") })
	screen.secret.Wipe()
	w.session.Focus(screen.secret)
	w.session.Type("correct horse")
	w.session.Key(platform.KeyReturn)
	w.waitFor("the chat", func() bool { return !w.gui.signingIn && w.gui.title.Text == "# general" })
}

// TestPresenceStatusAndSettings: presence and typing, the user's own card
// and its popover, do-not-disturb, muting, every section of Settings.
func TestPresenceStatusAndSettings(t *testing.T) {
	s := newStack(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	w := open(t, s)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })

	bob, err := client.Connect(ctx, client.Options{Address: s.address, Name: "bob", Version: "test", Token: s.bobToken})
	if err != nil {
		t.Fatal(err)
	}
	defer bob.Close()
	bobServer := chatapi.NewServer(bob)
	if _, err := bobServer.OpenDirect(ctx, []string{s.ana.UserID}); err != nil {
		t.Fatal(err)
	}
	w.waitFor("bob online in the direct conversations", func() bool {
		for i := range w.gui.rows {
			if strings.Contains(w.gui.rowText(i), "Bob Smith, online") {
				return true
			}
		}
		return false
	})
	if err := bobServer.Typing(ctx, chatapi.Typing{ChannelID: s.general.ID}); err != nil {
		t.Fatal(err)
	}
	w.waitFor("bob typing", func() bool { return w.gui.typingLine.Text == "Bob Smith is typing…" })
	w.shot("typing.png")

	w.gui.accountPopover()
	w.waitFor("the account popover", func() bool { return w.session.Host.Popup() != nil })
	w.shot("account.png")
	w.gui.pop.close()

	if err := w.gui.client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: s.general.ID, Level: chatapi.NotifyNone}); err != nil {
		t.Fatal(err)
	}
	w.waitFor("#general muted", func() bool {
		for i := range w.gui.rows {
			if strings.Contains(w.gui.rowText(i), "general, muted") {
				return true
			}
		}
		return false
	})
	if err := w.gui.client.SetDoNotDisturb(ctx, chatapi.DoNotDisturb{On: true}); err != nil {
		t.Fatal(err)
	}
	w.waitFor("do not disturb on the card", func() bool { return w.gui.me.status() == "Do not disturb" })

	for _, section := range settingsSections {
		if section.key == "appearance" {
			continue // TestAppearance, with an application
		}
		w.gui.openSettings(section.key)
		w.waitFor("Settings › "+section.title, func() bool { return w.session.Host.Overlay() != nil && w.gui.settingsList.Selected >= 0 })
		w.session.Run()
		time.Sleep(50 * time.Millisecond) // the section's reading
		w.session.Run()
		w.shot("settings-" + section.key + ".png")
		w.gui.close()
	}
}
