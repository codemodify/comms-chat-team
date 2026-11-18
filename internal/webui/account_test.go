package webui

import (
	"strings"
	"testing"
)

// The page has the sign-in screen (shown while the client daemon is signed
// out or has no server: the server, a handle and password, the code when
// asked, providers, a passkey, a token), the account (the avatar's popover
// and Settings), the channel's About, presence dots, the typing line, and
// it takes the daemon's presence and typing states. The page holds no
// secret: what is typed goes to the daemon, which keeps the device's token;
// the browser keeps only the page's own place (the rail's pane, the panel's
// width, the recent searches, as the desktop UI's gui-state.json).
func TestThePageSignsInAndKeepsAnAccount(t *testing.T) {
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"signed-out"`, `"Sign in to comms-chat-team"`, `"signin-server"`, `"signin-handle"`, `"signin-password"`, `"signin-code"`,
		`"one-time-code"`, `"Use a token`, `"Sign in with a passkey"`, `"Sign in with "`, `"chat.code-needed"`,
		`.SignIn(`, `.SignInOptions(`, `.BeginPasskeySignIn(`, `.StartProvider(`, `.FinishProvider(`, `.SignOut(`,
		`"Account and security\u2026"`, `.UpdateProfile(`, `.Devices(`, `.RevokeDevice(`, `.SetDoNotDisturb(`, `.StartTwoStep(`, `.ConfirmTwoStep(`,
		`"Settings"`, `.SetNotify(`, `.UpdateChannel(`, `.AddMembers(`, `.LeaveChannel(`, `"Muted: nothing notifies, dimmed in the list."`,
		`presence:`, `typing:`, `.Typing(`, ` is typing`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js has no %s", want)
		}
	}
	if strings.Contains(script, "sessionStorage.setItem") {
		t.Error("app.js keeps something in the browser's session storage")
	}
	// localStorage only through the page's own helper: one read, one write,
	// under its own prefix
	if n := strings.Count(script, "localStorage."); n != 2 || !strings.Contains(script, `"comms-chat-team-wui."`) {
		t.Errorf("app.js uses localStorage %d times, or not under comms-chat-team-wui.: only the page's place may be kept", n)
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
