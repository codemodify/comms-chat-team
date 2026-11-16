package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
)

// TestAdmin: the Admin page over the daemon's admin calls: every section
// drawn, an invite made (its code shown once), an agent made after the
// password is asked again (its token shown once), a bridge's card, Back to
// chat with Escape.
func TestAdmin(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	social, _ := s.core.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "social"})
	if _, err := s.core.AddBridge(ctx, s.ana, core.NewBridge{ChannelID: social.ID, Connector: "bridge-fake"}); err != nil {
		t.Fatal(err)
	}
	w := open(t, s)
	w.waitFor("#general", func() bool { return w.gui.title.Text == "# general" })
	w.gui.openAdmin()
	if !w.gui.adminOpen {
		t.Fatal("Admin did not open")
	}
	settle := func() {
		for range 20 {
			w.session.Run()
			time.Sleep(10 * time.Millisecond)
		}
	}
	for i, section := range adminSections {
		w.gui.adminList.Selected = i
		w.gui.drawAdmin()
		settle()
		w.shot("admin-" + section.key + ".png")
	}
	w.gui.openAdminOn("people")
	w.waitFor("the people", func() bool { return len(w.gui.adminRows) == 2 })

	// an invite: no confirmation for a member's; its code once
	w.gui.openAdminOn("invites")
	w.gui.sensitiveOr(false, func(ctx context.Context, reauth string) error {
		made, err := w.gui.client.CreateInvite(ctx, chatapi.NewInvite{Role: chatapi.RoleMember, Uses: 1})
		if err == nil && strings.HasPrefix(made.Code, "cct-inv-") {
			w.gui.post(func() { w.gui.shownOnce("Invite code", "once", made.Code, "") })
		}
		return err
	}, "No invite", "")
	w.waitFor("the code shown", func() bool { return w.session.Host.Overlay() != nil })
	w.shot("admin-invite-code.png")
	w.gui.close()
	w.waitFor("the invite listed", func() bool {
		invites, _ := s.core.Invites(ctx, s.ana)
		return len(invites) == 1
	})

	// an agent: the password asked again, the token shown once
	w.gui.openAdminOn("agents")
	w.gui.sensitive(func(ctx context.Context, reauth string) error {
		_, err := w.gui.client.AddBot(ctx, chatapi.NewBot{Handle: "releasebot", Name: "Release bot", Device: "agent", Reauth: reauth})
		return err
	}, "No agent", "Made.")
	w.waitFor("the password asked", func() bool { return w.session.Host.Overlay() != nil })
	w.session.Type("correct horse")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("the bot made", func() bool {
		for _, u := range w.gui.state.Users {
			if u.Handle == "releasebot" && u.Role == chatapi.RoleBot {
				return true
			}
		}
		return false
	})
	if w.gui.grant.Token == "" {
		t.Fatal("the grant was not kept")
	}

	// Delete a channel: its name typed back, the grant kept from above.
	w.gui.closeAdmin()
	scratch, _ := s.core.CreateChannel(ctx, s.ana, chatapi.NewChannel{Name: "scratch"})
	w.waitFor("#scratch known", func() bool { return channelIn(w.gui.state, scratch.ID) != nil })
	w.gui.openChannel(scratch.ID)
	w.gui.deleteChannel(w.gui.current())
	w.waitFor("the delete dialog", func() bool { return w.session.Host.Overlay() != nil })
	w.session.Type("scratch")
	w.shot("delete-channel.png")
	w.key(widget.KeyEvent{Key: platform.KeyReturn})
	w.waitFor("#scratch deleted, #general open", func() bool { return channelIn(w.gui.state, scratch.ID) == nil && w.gui.channel == s.general.ID })
	w.gui.showPanel(panelAbout)
	offered := false
	widget.Walk(w.gui.aboutPage, func(c widget.Component) {
		if b, ok := c.(*widgets.Button); ok && strings.HasPrefix(b.Text, "Delete channel") {
			offered = true
		}
	})
	if offered {
		t.Fatal("#general offers Delete channel")
	}
	w.gui.showPanel(panelNone)
	w.gui.openAdmin()
	w.gui.openAdminOn("bridges")
	settle()
	w.shot("admin-bridges.png")
	w.key(widget.KeyEvent{Key: platform.KeyEscape})
	if w.gui.adminOpen {
		t.Fatal("Escape did not go back to chat")
	}
}
