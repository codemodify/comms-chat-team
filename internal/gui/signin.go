package gui

import (
	"context"
	"errors"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
)

// signInScreen fills the window while the client daemon is signed out
// (or has no server set up): the server's address, a handle and password,
// the authenticator app's code when the server asks for it, the providers
// the server offers (their page opened in the browser by the daemon), and
// an admin's token. A passkey signs in from the web UI, which has a
// browser.
type signInScreen struct {
	gui       *GUI
	root      *widgets.FlexBox
	server    *widgets.TextField
	handle    *widgets.TextField
	secret    *widgets.SecretField
	code      *widgets.TextField
	codeRow   *widgets.FlexBox
	providers *widgets.FlexBox
	passkeys  *widgets.Label
	message   *widgets.Label
	// viaProvider: the code finishes a provider's sign-in, not the
	// password's.
	viaProvider bool
	asked       string
	busy        bool
}

func newSignInScreen(gui *GUI) *signInScreen {
	thisRef := &signInScreen{gui: gui}
	thisRef.server = widgets.NewTextField("", "wss://chat.example.com/clients", nil)
	thisRef.server.SetAccessibleName("Server")
	thisRef.server.OnSubmit = func(string) { thisRef.askOptions(); gui.focus(thisRef.handle) }
	thisRef.handle = widgets.NewTextField("", "your handle", nil)
	thisRef.handle.SetAccessibleName("Handle")
	thisRef.handle.OnSubmit = func(string) { thisRef.askOptions(); gui.focus(thisRef.secret) }
	thisRef.secret = widgets.NewSecretField("password")
	thisRef.secret.SetAccessibleName("Password")
	thisRef.secret.OnSubmit = func(*widgets.SecretField) { thisRef.submit() }
	thisRef.code = widgets.NewTextField("", "123456, or a recovery code", nil)
	thisRef.code.SetAccessibleName("Code")
	thisRef.code.OnSubmit = func(string) { thisRef.submit() }
	thisRef.message = widgets.NewLabel("")
	thisRef.message.Wrap = true
	thisRef.passkeys = widgets.NewLabel("")
	thisRef.passkeys.Wrap = true
	thisRef.providers = widgets.NewRow().WithGap(8)
	field := func(title string, input widget.Component) *widgets.FlexBox {
		return widgets.NewColumn(widgets.NewLabel(title), input).WithGap(4)
	}
	thisRef.codeRow = field("Code", thisRef.code)
	thisRef.codeRow.SetVisible(false)
	help := widgets.NewLabel("The client daemon is not signed in to a team server. Sign in with your handle and password, through a provider your server offers, with an invite your server's admin gave you, or with a bot's token.")
	help.Wrap = true
	signIn := widgets.NewButton("Sign in", thisRef.submit)
	signIn.Primary = true
	buttons := widgets.NewRow(signIn, widgets.NewButton("I have an invite…", thisRef.askInvite), widgets.NewButton("Use a token…", thisRef.askToken)).WithGap(8)
	card := widgets.NewColumn(widgets.NewTitle("Sign in to comms-chat-team"), help, field("Server", thisRef.server), field("Handle", thisRef.handle),
		field("Password", thisRef.secret), thisRef.codeRow, buttons, thisRef.providers, thisRef.passkeys, thisRef.message).WithGap(12).WithPadding(40, 40, 40, 40)
	thisRef.root = widgets.NewColumn().WithGap(0)
	thisRef.root.AddFlex(card, 1)
	return thisRef
}

// show fills the screen for the daemon's state.
func (thisRef *signInScreen) show(connection clientapi.Connection) {
	if thisRef.server.Text == "" && connection.Server != "" {
		thisRef.server.SetText(connection.Server)
	}
	if connection.State == clientapi.SignedOut && connection.Error != "" && thisRef.message.Text == "" {
		thisRef.say(connection.Error)
	}
	thisRef.askOptions()
}

// first is the field to focus: the first one to fill.
func (thisRef *signInScreen) first() widget.Component {
	switch {
	case strings.TrimSpace(thisRef.server.Text) == "":
		return thisRef.server
	case thisRef.codeRow.Visible():
		return thisRef.code
	}
	return thisRef.handle
}

func (thisRef *signInScreen) say(text string) {
	thisRef.message.SetText(text)
}

// askOptions asks the server typed how it lets people sign in, once for
// each address.
func (thisRef *signInScreen) askOptions() {
	server := strings.TrimSpace(thisRef.server.Text)
	if server == "" || server == thisRef.asked {
		return
	}
	thisRef.asked = server
	g := thisRef.gui
	go func() {
		options, err := g.client.SignInOptions(g.ctx, server)
		g.post(func() {
			if server != strings.TrimSpace(thisRef.server.Text) {
				return
			}
			thisRef.providers.ClearChildren()
			thisRef.passkeys.SetText("")
			if err != nil {
				thisRef.asked = ""
				thisRef.say("The server does not answer: " + reason(err))
				return
			}
			for _, name := range options.Providers {
				provider := name
				thisRef.providers.Add(widgets.NewButton("Sign in with "+provider, func() { thisRef.startProvider(provider) }))
			}
			if options.Passkeys {
				thisRef.passkeys.SetText("Passkeys: sign in with one in the web UI (comms-chat-team-wui open), which has a browser.")
			}
			thisRef.root.RequestLayout()
		})
	}()
}

func (thisRef *signInScreen) submit() {
	if thisRef.busy {
		return
	}
	server, code := strings.TrimSpace(thisRef.server.Text), strings.TrimSpace(thisRef.code.Text)
	if thisRef.viaProvider {
		thisRef.finishProvider(code)
		return
	}
	handle := strings.TrimSpace(thisRef.handle.Text)
	if server == "" || handle == "" || thisRef.secret.Empty() {
		thisRef.say("Give the server, your handle and your password.")
		thisRef.gui.focus(thisRef.first())
		return
	}
	secret := thisRef.secret.Bytes()
	in := clientapi.SignIn{Server: server, Handle: handle, Password: string(secret), Code: code}
	clear(secret)
	thisRef.run("Signing in…", func(ctx context.Context) error {
		_, err := thisRef.gui.client.SignIn(ctx, in)
		return err
	})
}

// run runs a sign-in in the background, saying what happens.
func (thisRef *signInScreen) run(doing string, signIn func(ctx context.Context) error) {
	thisRef.busy = true
	thisRef.say(doing)
	g := thisRef.gui
	go func() {
		err := signIn(g.ctx)
		g.post(func() { thisRef.answered(err) })
	}()
}

// answered says how a sign-in went: in, a code wanted, or refused.
func (thisRef *signInScreen) answered(err error) {
	thisRef.busy = false
	switch {
	case err == nil:
		thisRef.secret.Wipe()
		thisRef.code.SetText("")
		thisRef.codeRow.SetVisible(false)
		thisRef.viaProvider = false
		thisRef.say("Signed in.")
		thisRef.gui.requestReload()
	case errors.Is(err, chatapi.ErrCodeNeeded):
		thisRef.codeRow.SetVisible(true)
		thisRef.code.SetText("")
		thisRef.root.RequestLayout()
		thisRef.gui.focus(thisRef.code)
		thisRef.say("Two-step sign-in is on: type the code your authenticator app shows (or a recovery code), then Return.")
	default:
		if thisRef.viaProvider {
			thisRef.viaProvider = false
			thisRef.codeRow.SetVisible(false)
		}
		thisRef.say("Not signed in: " + reason(err))
	}
}

func (thisRef *signInScreen) startProvider(provider string) {
	server := strings.TrimSpace(thisRef.server.Text)
	thisRef.viaProvider = false
	thisRef.codeRow.SetVisible(false)
	thisRef.busy = true
	thisRef.say("Opening " + provider + "…")
	g := thisRef.gui
	go func() {
		start, err := g.client.StartProvider(g.ctx, clientapi.ProviderStart{Server: server, Provider: provider, Open: true})
		g.post(func() {
			thisRef.busy = false
			if err != nil {
				thisRef.say("Not begun: " + reason(err))
				return
			}
			thisRef.viaProvider = true
			thisRef.say("Sign in at " + provider + " in your browser. If none opened, open this address in a browser on this machine: " + start.URL)
			thisRef.finishProvider("")
		})
	}()
}

func (thisRef *signInScreen) finishProvider(code string) {
	thisRef.busy = true
	g := thisRef.gui
	go func() {
		_, err := g.client.FinishProvider(g.ctx, code)
		g.post(func() { thisRef.answered(err) })
	}()
}

func (thisRef *signInScreen) askToken() {
	server := strings.TrimSpace(thisRef.server.Text)
	if server == "" {
		thisRef.say("Give the server first.")
		thisRef.gui.focus(thisRef.server)
		return
	}
	thisRef.gui.ask("Sign in with a token", "The token your server's admin gave you for this device (cct_…).", "Sign in", func(token string) {
		thisRef.run("Signing in…", func(ctx context.Context) error {
			_, err := thisRef.gui.client.SignIn(ctx, clientapi.SignIn{Server: server, Token: token})
			return err
		})
	})
}

// askInvite redeems an invite's code: the account is made with the handle,
// name and password asked, and signed in.
func (thisRef *signInScreen) askInvite() {
	server := strings.TrimSpace(thisRef.server.Text)
	if server == "" {
		thisRef.say("Give the server first.")
		thisRef.gui.focus(thisRef.server)
		return
	}
	g := thisRef.gui
	code := widgets.NewTextField("", "cct-inv-…", nil)
	code.SetAccessibleName("Invite code")
	handle := widgets.NewTextField("", "the handle you want (unless the invite names one)", nil)
	handle.SetAccessibleName("Handle")
	name := widgets.NewTextField("", "your name, as others see it", nil)
	name.SetAccessibleName("Name")
	password := widgets.NewSecretField("a new password, eight characters at least")
	password.SetAccessibleName("New password")
	again := widgets.NewSecretField("the password again")
	again.SetAccessibleName("New password again")
	join := func() {
		a, b := password.Bytes(), again.Bytes()
		same := string(a) == string(b)
		in := clientapi.SignIn{Server: server, Invite: strings.TrimSpace(code.Text), Handle: strings.TrimPrefix(strings.TrimSpace(handle.Text), "@"),
			Name: strings.TrimSpace(name.Text), Password: string(a)}
		clear(a)
		clear(b)
		password.Wipe()
		again.Wipe()
		if in.Invite == "" || !same {
			g.toast("Give the invite's code, and the same password twice.")
			return
		}
		g.close()
		thisRef.run("Making your account…", func(ctx context.Context) error {
			_, err := g.client.SignIn(ctx, in)
			return err
		})
	}
	again.OnSubmit = func(*widgets.SecretField) { join() }
	ok := widgets.NewButton("Join", join)
	ok.Primary = true
	body := widgets.NewColumn(labelled("Invite code", code), labelled("Handle", handle), labelled("Name", name), labelled("Password", password), again).WithGap(10)
	g.dialog("Join with an invite", widgets.NewWidthBox(420, body), code, widgets.NewButton("Cancel", g.close), ok)
}
