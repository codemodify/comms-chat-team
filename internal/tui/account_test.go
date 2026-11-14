package tui

import (
	"context"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	client "goframework.io/app-plugin/client"
	"goframework.io/terminal-ui/uitest"
)

// TestSignInScreen: a daemon signed out shows the sign-in screen, the
// server's address filled in; a handle and password sign in, and the chat
// comes in its place.
func TestSignInScreen(t *testing.T) {
	s := newStackWith(t, true)
	driver := uitest.NewDriver(t, uitest.Size(120, 34))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", driver.Screen())
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "Sign in to comms-chat-team", "s.sock", "Handle", "Password", "Use a token…"))
	t.Logf("the sign-in screen:\n%s", driver.Screen())

	driver.Type("ana")
	driver.Press("enter")
	driver.Type("wrong horse")
	driver.Press("enter")
	driver.Wait(shows(driver, "Not signed in", "wrong handle, password or code"))
	view.signIn.secret.Wipe()
	view.signIn.secret.Focus()
	driver.Type("correct horse")
	driver.Press("enter")
	driver.Wait(shows(driver, "Acme", "#general", "hello from bob", "● online"))
	if view.signingIn {
		t.Fatal("the sign-in screen stays")
	}
}

// TestAccountAndChannel: the account dialog, presence and typing, the
// channel dialog's rename, a channel muted, do-not-disturb in the status
// bar.
func TestAccountAndChannel(t *testing.T) {
	s := newStack(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	driver := uitest.NewDriver(t, uitest.Size(120, 34))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the screen:\n%s", driver.Screen())
		}
	})
	c, following := s.connect(t)
	view := New(driver.App, c)
	following.Set(view)
	driver.Start(view.Root())
	view.Start()
	driver.Wait(shows(driver, "#general", "hello from bob"))

	// bob comes, opens a direct conversation with ana, and types in
	// #general.
	bob, err := client.Connect(ctx, client.Options{Address: s.address, Name: "bob", Version: "test", Token: s.bobToken})
	if err != nil {
		t.Fatal(err)
	}
	defer bob.Close()
	bobServer := chatapi.NewServer(bob)
	if _, err := bobServer.OpenDirect(ctx, []string{s.ana.UserID}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "● @bob"))
	if err := bobServer.Typing(ctx, chatapi.Typing{ChannelID: s.general.ID}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "@bob is typing…"))
	driver.Wait(func() bool { return !shows(driver, "is typing")() })

	driver.Press("alt+m")
	driver.Wait(shows(driver, "Account", "@ana", "Password: none", "two-step sign-in: off", "Devices…", "Sign out…"))
	t.Logf("the account dialog:\n%s", driver.Screen())
	driver.Press("escape")

	driver.Press("alt+c")
	driver.Wait(shows(driver, "Notifications", "Nothing (muted)", "Members (2)"))
	t.Logf("the channel dialog:\n%s", driver.Screen())
	driver.Press("ctrl+u")
	driver.Type("lobby")
	driver.Press("enter")
	driver.Wait(func() bool {
		channel, err := s.core.ChannelNamed(ctx, "lobby")
		return err == nil && channel.ID == s.general.ID
	})
	driver.Wait(shows(driver, "#lobby"))

	if err := c.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: s.general.ID, Level: chatapi.NotifyNone}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "#lobby (muted)"))
	if err := c.SetDoNotDisturb(ctx, chatapi.DoNotDisturb{On: true}); err != nil {
		t.Fatal(err)
	}
	driver.Wait(shows(driver, "do not disturb"))
}
