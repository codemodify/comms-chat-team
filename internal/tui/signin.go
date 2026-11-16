package tui

import (
	"context"
	"errors"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// signInScreen is shown in place of the conversation while the client
// daemon is signed out (or has no server set up): a server's address, a
// handle and password, the authenticator app's code when the server asks
// for it, the providers the server offers (their page opened in the
// browser), and an admin's token. A passkey signs in from the web UI,
// which has a browser.
type signInScreen struct {
	tui    *TUI
	root   *ui.Flex
	server *widgets.Input
	handle *widgets.Input
	secret *widgets.SecretInput
	code   *widgets.Input
	// codeRow shows once the server asks for a code; providers holds a
	// button per provider the server offers.
	codeRow   *ui.Flex
	providers *ui.Flex
	passkeys  *widgets.Label
	message   *widgets.Label
	signIn    *widgets.Button
	// viaProvider: the code finishes a provider's sign-in, not the
	// password's.
	viaProvider bool
	asked       string // the server whose options were asked
	busy        bool
}

func newSignInScreen(tui *TUI) *signInScreen {
	thisRef := &signInScreen{tui: tui}
	thisRef.server = widgets.NewInput("wss://chat.example.com/clients")
	thisRef.server.OnSubmit(func(string) { thisRef.askOptions(); thisRef.handle.Focus() })
	thisRef.server.OnFocusLost(func(string) { thisRef.askOptions() })
	thisRef.handle = widgets.NewInput("your handle")
	thisRef.handle.OnSubmit(func(string) { thisRef.secret.Focus() })
	thisRef.secret = widgets.NewSecretInput("password")
	thisRef.secret.OnSubmit(func() { thisRef.submit() })
	thisRef.code = widgets.NewInput("123456, or a recovery code")
	thisRef.code.OnSubmit(func(string) { thisRef.submit() })
	thisRef.signIn = widgets.NewButton("Sign in", thisRef.submit)
	thisRef.signIn.SetPrimary(true)
	thisRef.message = widgets.NewLabel("")
	thisRef.message.SetWrap(true)
	thisRef.passkeys = widgets.NewLabel("")
	thisRef.passkeys.SetWrap(true)
	thisRef.passkeys.SetTone(widgets.ToneMuted)
	thisRef.providers = ui.Row()
	thisRef.providers.SetGap(1)
	field := func(title string, input ui.Widget) *ui.Flex {
		label := widgets.NewLabel(title)
		label.SetWidth(ui.Cells(10))
		input.(interface{ SetWidth(ui.Dimension) }).SetWidth(ui.Cells(64))
		return ui.Row(label, input)
	}
	thisRef.codeRow = field("Code", thisRef.code)
	thisRef.codeRow.SetHidden(true)
	heading := widgets.NewLabel("Sign in to comms-chat-team")
	heading.SetTone(widgets.ToneAccent)
	help := widgets.NewLabel("The client daemon is not signed in to a team server. Sign in with your handle and password, through a provider your server offers, with an invite's code (your account made), or with a token your server's admin gave you.")
	help.SetWrap(true)
	token := widgets.NewButton("Use a token…", thisRef.askToken)
	invite := widgets.NewButton("I have an invite…", thisRef.askInvite)
	buttons := ui.Row(thisRef.signIn, token, invite)
	buttons.SetGap(1)
	thisRef.root = ui.Column(heading, help, field("Server", thisRef.server), field("Handle", thisRef.handle), field("Password", thisRef.secret),
		thisRef.codeRow, buttons, thisRef.providers, thisRef.passkeys, thisRef.message)
	thisRef.root.SetGap(1)
	return thisRef
}

// show fills the screen for the daemon's state, as it is shown.
func (thisRef *signInScreen) show(connection clientapi.Connection) {
	if thisRef.server.Text() == "" && connection.Server != "" {
		thisRef.server.SetText(connection.Server)
	}
	if connection.State == clientapi.SignedOut && connection.Error != "" && thisRef.message.Text() == "" {
		thisRef.say(connection.Error, widgets.ToneDanger)
	}
	thisRef.askOptions()
}

// focus puts the focus on the first field to fill.
func (thisRef *signInScreen) focus() {
	switch {
	case strings.TrimSpace(thisRef.server.Text()) == "":
		thisRef.server.Focus()
	case !thisRef.codeRow.Hidden():
		thisRef.code.Focus()
	default:
		thisRef.handle.Focus()
	}
}

func (thisRef *signInScreen) say(text string, tone widgets.LabelTone) {
	thisRef.message.SetText(text)
	thisRef.message.SetTone(tone)
}

// askOptions asks the server typed how it lets people sign in, once for
// each address: a button per provider, and whether passkeys are on.
func (thisRef *signInScreen) askOptions() {
	server := strings.TrimSpace(thisRef.server.Text())
	if server == "" || server == thisRef.asked {
		return
	}
	thisRef.asked = server
	client := thisRef.tui.client
	thisRef.tui.app.Go(func(ctx context.Context) {
		options, err := client.SignInOptions(ctx, server)
		thisRef.tui.app.Do(func() {
			if server != strings.TrimSpace(thisRef.server.Text()) {
				return
			}
			for _, child := range thisRef.providers.Children() {
				thisRef.providers.Remove(child)
			}
			if err != nil {
				thisRef.asked = "" // asked again at the next try
				thisRef.passkeys.SetText("")
				thisRef.say("The server does not answer: "+message(err), widgets.ToneDanger)
				return
			}
			for _, name := range options.Providers {
				provider := name
				thisRef.providers.Add(widgets.NewButton("Sign in with "+provider, func() { thisRef.startProvider(provider) }))
			}
			thisRef.passkeys.SetText("")
			if options.Passkeys {
				thisRef.passkeys.SetText("Passkeys: sign in with one in the web UI (comms-chat-team-wui open), which has a browser.")
			}
		})
	})
}

// submit signs in: with the handle and password (and the code), or, after
// a provider asked for the code, finishes the provider's sign-in.
func (thisRef *signInScreen) submit() {
	if thisRef.busy {
		return
	}
	server, code := strings.TrimSpace(thisRef.server.Text()), strings.TrimSpace(thisRef.code.Text())
	if thisRef.viaProvider {
		thisRef.finishProvider(code)
		return
	}
	handle := strings.TrimSpace(thisRef.handle.Text())
	if server == "" || handle == "" || thisRef.secret.Len() == 0 {
		thisRef.say("Give the server, your handle and your password.", widgets.ToneWarning)
		thisRef.focus()
		return
	}
	secret := thisRef.secret.Bytes()
	in := clientapi.SignIn{Server: server, Handle: handle, Password: string(secret), Code: code}
	clear(secret)
	thisRef.run("Signing in…", func(ctx context.Context) error {
		_, err := thisRef.tui.client.SignIn(ctx, in)
		return err
	})
}

// run runs a sign-in in the background, saying what happens.
func (thisRef *signInScreen) run(doing string, signIn func(ctx context.Context) error) {
	thisRef.busy = true
	thisRef.say(doing, widgets.ToneMuted)
	thisRef.tui.app.Go(func(ctx context.Context) {
		err := signIn(ctx)
		thisRef.tui.app.Do(func() {
			thisRef.busy = false
			switch {
			case err == nil:
				thisRef.secret.Wipe()
				thisRef.code.SetText("")
				thisRef.codeRow.SetHidden(true)
				thisRef.viaProvider = false
				thisRef.say("Signed in.", widgets.ToneSuccess)
				thisRef.tui.Refresh()
			case errors.Is(err, chatapi.ErrCodeNeeded):
				thisRef.codeRow.SetHidden(false)
				thisRef.code.SetText("")
				thisRef.code.Focus()
				thisRef.say("Two-step sign-in is on: type the code your authenticator app shows (or a recovery code), then Enter.", widgets.ToneNormal)
			default:
				if !thisRef.codeRow.Hidden() && errors.Is(err, chatapi.ErrSignIn) {
					thisRef.code.SetText("")
				}
				thisRef.say("Not signed in: "+message(err), widgets.ToneDanger)
			}
		})
	})
}

// startProvider begins a provider's sign-in: the daemon opens its page in
// the browser (when one can show it here), the address said either way;
// then waits for the browser to come back.
func (thisRef *signInScreen) startProvider(provider string) {
	server := strings.TrimSpace(thisRef.server.Text())
	thisRef.viaProvider = false
	thisRef.codeRow.SetHidden(true)
	thisRef.busy = true
	thisRef.say("Opening "+provider+"…", widgets.ToneMuted)
	client := thisRef.tui.client
	thisRef.tui.app.Go(func(ctx context.Context) {
		start, err := client.StartProvider(ctx, clientapi.ProviderStart{Server: server, Provider: provider, Open: true})
		thisRef.tui.app.Do(func() {
			thisRef.busy = false
			if err != nil {
				thisRef.say("Not begun: "+message(err), widgets.ToneDanger)
				return
			}
			thisRef.viaProvider = true
			thisRef.say("Sign in at "+provider+" in your browser. If none opened, open this address in a browser on this machine:\n"+start.URL, widgets.ToneNormal)
			thisRef.finishProvider("")
		})
	})
}

func (thisRef *signInScreen) finishProvider(code string) {
	thisRef.busy = true
	client := thisRef.tui.client
	thisRef.tui.app.Go(func(ctx context.Context) {
		_, err := client.FinishProvider(ctx, code)
		thisRef.tui.app.Do(func() {
			thisRef.busy = false
			switch {
			case err == nil:
				thisRef.viaProvider = false
				thisRef.codeRow.SetHidden(true)
				thisRef.say("Signed in.", widgets.ToneSuccess)
				thisRef.tui.Refresh()
			case errors.Is(err, chatapi.ErrCodeNeeded):
				thisRef.codeRow.SetHidden(false)
				thisRef.code.SetText("")
				thisRef.code.Focus()
				thisRef.say("Two-step sign-in is on: type the code your authenticator app shows (or a recovery code), then Enter.", widgets.ToneNormal)
			default:
				thisRef.viaProvider = false
				thisRef.codeRow.SetHidden(true)
				thisRef.say("Not signed in: "+message(err), widgets.ToneDanger)
			}
		})
	})
}

// askToken signs in with a token the server's admin printed.
func (thisRef *signInScreen) askToken() {
	server := strings.TrimSpace(thisRef.server.Text())
	if server == "" {
		thisRef.say("Give the server first.", widgets.ToneWarning)
		thisRef.server.Focus()
		return
	}
	thisRef.tui.askLine("Sign in with a token", "cct_… (from the server's admin)", "", func(token string) {
		thisRef.run("Signing in…", func(ctx context.Context) error {
			_, err := thisRef.tui.client.SignIn(ctx, clientapi.SignIn{Server: server, Token: token})
			return err
		})
	})
}

// askInvite makes the person's account from an invite's code: the code, the
// handle and name they pick (the invite may give the handle), a password
// twice; then signs it in.
func (thisRef *signInScreen) askInvite() {
	server := strings.TrimSpace(thisRef.server.Text())
	if server == "" {
		thisRef.say("Give the server first.", widgets.ToneWarning)
		thisRef.server.Focus()
		return
	}
	code := widgets.NewInput("cct-inv-… (from an admin)")
	handle := widgets.NewInput("your handle (unless the invite gives one)")
	name := widgets.NewInput("your name")
	password := widgets.NewSecretInput("a password, 8 characters at least")
	again := widgets.NewSecretInput("the password again")
	inputs := []ui.Widget{code, handle, name, password, again}
	for _, input := range inputs {
		input.(interface{ SetWidth(ui.Dimension) }).SetWidth(ui.Cells(52))
	}
	var dialog *widgets.Dialog
	submit := func() {
		first, second := password.Bytes(), again.Bytes()
		same := string(first) == string(second)
		secret := string(first)
		clear(first)
		clear(second)
		password.Wipe()
		again.Wipe()
		if !same {
			widgets.Notify(thisRef.tui.app, "The two passwords were not the same.", widgets.Failure)
			return
		}
		in := clientapi.SignIn{Server: server, Invite: strings.TrimSpace(code.Text()), Handle: strings.TrimPrefix(strings.TrimSpace(handle.Text()), "@"),
			Name: strings.TrimSpace(name.Text()), Password: secret}
		dialog.Close()
		thisRef.run("Making your account…", func(ctx context.Context) error {
			_, err := thisRef.tui.client.SignIn(ctx, in)
			return err
		})
	}
	code.OnSubmit(func(string) { handle.Focus() })
	handle.OnSubmit(func(string) { name.Focus() })
	name.OnSubmit(func(string) { password.Focus() })
	password.OnSubmit(func() { again.Focus() })
	again.OnSubmit(submit)
	ok := widgets.NewButton("Make my account", submit)
	ok.SetPrimary(true)
	content := ui.Column(inputs...)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.tui.app, "I have an invite", content, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	code.Focus()
}
