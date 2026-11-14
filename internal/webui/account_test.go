package webui

import (
	"strings"
	"testing"
)

// The page has the sign-in screen (shown while the client daemon is signed
// out or has no server: the server, a handle and password, the code when
// asked, providers, a passkey, a token), the Account dialog, the channel's
// Settings, presence dots, the typing line, and it takes the daemon's
// presence and typing states. The page holds no secret: what is typed goes
// to the daemon, which keeps the device's token.
func TestThePageSignsInAndKeepsAnAccount(t *testing.T) {
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"signed-out"`, `"Sign in to comms-chat-team"`, `"signin-server"`, `"signin-handle"`, `"signin-password"`, `"signin-code"`,
		`"one-time-code"`, `"Use a token`, `"Sign in with a passkey"`, `"Sign in with "`, `"chat.code-needed"`,
		`.SignIn(`, `.SignInOptions(`, `.BeginPasskeySignIn(`, `.StartProvider(`, `.FinishProvider(`, `.SignOut(`,
		`"Account"`, `.UpdateProfile(`, `.Devices(`, `.RevokeDevice(`, `.SetDoNotDisturb(`, `.StartTwoStep(`, `.ConfirmTwoStep(`,
		`"Settings"`, `.SetNotify(`, `.UpdateChannel(`, `.AddMembers(`, `.LeaveChannel(`, `"Nothing (muted)"`,
		`presence:`, `typing:`, `.Typing(`, ` is typing`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js has no %s", want)
		}
	}
	for _, kept := range []string{"localStorage", "sessionStorage.setItem"} {
		if strings.Contains(script, kept) {
			t.Errorf("app.js keeps something in the browser (%s)", kept)
		}
	}
	index, err := fsReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`.presence.online`, `.typing {`, `form.signin`, `dialog.settings`} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html has no %s", want)
		}
	}
}
