package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	qrcode "goframework.io/codecs-image-qrcode"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// The settings dialog (the GUI's Ctrl+,): the user's account (profile, how they sign
// in: password, two-step, providers, passkeys; their devices,
// do-not-disturb, signing out) and, for admins and owners, Admin's pages
// (the owner, 2026-11-16: the TUI's admin lives in its Settings). Each change to how they sign in asks the password first
// (the server's re-authentication); a user with none proves it with a
// passkey, in the web UI.

// showAccount reads how the user signs in, and opens the dialog.
func (thisRef *TUI) showAccount() {
	if !thisRef.known {
		return
	}
	client := thisRef.client
	thisRef.app.Go(func(ctx context.Context) {
		methods, err := client.SignInMethods(ctx)
		thisRef.app.Do(func() {
			if err != nil {
				widgets.Notify(thisRef.app, "Account: "+message(err), widgets.Failure)
				return
			}
			thisRef.accountDialog(methods)
		})
	})
}

func (thisRef *TUI) accountDialog(methods chatapi.SignInMethods) {
	me := thisRef.state.Me
	var dialog *widgets.Dialog
	then := func(run func()) func() {
		return func() {
			dialog.Close()
			run()
		}
	}
	yes := map[bool]string{true: "on", false: "off"}
	password := "none"
	if methods.Password {
		password = "set"
	}
	linked := map[string]bool{}
	for _, account := range methods.Linked {
		linked[account.Provider] = true
	}
	var providers []string
	for _, name := range methods.Providers {
		if linked[name] {
			name += " (linked)"
		}
		providers = append(providers, name)
	}
	lines := []string{
		fmt.Sprintf("@%s, %s · %s %s", me.Handle, me.Name, thisRef.presenceMark(me.ID), live.Words(thisRef.presence[me.ID])),
		"Password: " + password + " · two-step sign-in: " + yes[methods.TwoStep],
	}
	if len(providers) > 0 {
		lines = append(lines, "Providers: "+strings.Join(providers, ", "))
	}
	if methods.PasskeysOn {
		lines = append(lines, fmt.Sprintf("Passkeys: %d (added in the web UI)", len(methods.Passkeys)))
	}
	if quiet := live.QuietWords(thisRef.state.Prefs, time.Now()); quiet != "" {
		lines = append(lines, "Notifications: "+quiet)
	}
	summary := widgets.NewLabel(strings.Join(lines, "\n"))
	summary.SetWrap(true)
	first := widgets.NewButton("Name…", then(thisRef.changeName))
	top := []ui.Widget{first, widgets.NewButton("Password…", then(func() { thisRef.changePassword(methods) })),
		widgets.NewButton("Two-step…", then(func() { thisRef.twoStep(methods) }))}
	account := widgets.NewLabel("Account")
	account.SetTone(widgets.ToneAccent)
	rows := []ui.Widget{account, summary, ui.Row(top...)}
	more := []ui.Widget{widgets.NewButton("Devices…", then(thisRef.showDevices))}
	if len(methods.Providers) > 0 {
		more = append(more, widgets.NewButton("Providers…", then(func() { thisRef.showProviders(methods) })))
	}
	if methods.PasskeysOn {
		more = append(more, widgets.NewButton("Passkeys…", then(func() { thisRef.showPasskeys(methods) })))
	}
	rows = append(rows, ui.Row(more...),
		ui.Row(widgets.NewButton("Do not disturb…", then(thisRef.showDoNotDisturb)), widgets.NewButton("Sign out…", then(thisRef.confirmSignOut))))
	if me.Role.Admin() {
		// Admin's pages, two rows of them, after the account's.
		admin := widgets.NewLabel("Admin")
		admin.SetTone(widgets.ToneAccent)
		var pages []ui.Widget
		for _, section := range adminSections {
			key := section.key
			pages = append(pages, widgets.NewButton(section.title+"…", then(func() { thisRef.adminSection(key) })))
		}
		rows = append(rows, admin, ui.Row(pages[:5]...), ui.Row(pages[5:]...))
	}
	// Privacy and About, as the GUI's Settings has them (after Admin, so
	// its pages keep their places in the Tab order).
	privacy := widgets.NewLabel("Privacy")
	privacy.SetTone(widgets.ToneAccent)
	receipts := "Read receipts: on"
	if me.NoReceipts {
		receipts = "Read receipts: off"
	}
	receiptsLine := widgets.NewLabel("Send and see read receipts: people see how far you read, you see how far they read. Off, you send none and see none.")
	receiptsLine.SetWrap(true)
	receiptsLine.SetTone(widgets.ToneMuted)
	rows = append(rows, privacy, receiptsLine, ui.Row(widgets.NewButton(receipts, then(thisRef.toggleReceipts))))
	// Appearance: Light (the default) or Dark (the owner, 2026-11-18: a
	// terminal UI offers those two), applied at once and kept.
	appearance := widgets.NewLabel("Appearance")
	appearance.SetTone(widgets.ToneAccent)
	// terminal-ui-widgets/owntheme's Light and Dark (goframework R301), the
	// pick kept with the rest in the state file, the words as before
	looks := owntheme.New(thisRef.app, "", "comms-chat-team-tui")
	looks.Note().SetHidden(true)
	looks.Use(thisRef.theme)
	looks.OnChange(thisRef.setTheme)
	// the heading beside the choice: the two rows Appearance and its two
	// buttons took, so the dialog fits as before
	rows = append(rows, ui.Row(appearance, looks))
	c := thisRef.state.Connection
	state := map[clientapi.ConnectionState]string{clientapi.Online: "online", clientapi.Syncing: "catching up", clientapi.Connecting: "connecting",
		clientapi.Offline: "no server set up", clientapi.SignedOut: "signed out"}[c.State]
	about := widgets.NewLabel("About")
	about.SetTone(widgets.ToneAccent)
	aboutText := widgets.NewLabel("comms-chat-team-tui " + Version + ": the terminal UI; it talks to comms-chat-teamd, the client daemon on this machine, which talks to the team server.\n" +
		"Server: " + c.Server + " · " + state + "\n" + thisRef.state.Org.Name + ": the org on this server.")
	aboutText.SetWrap(true)
	rows = append(rows, about, aboutText)
	for _, row := range rows {
		if flex, ok := row.(*ui.Flex); ok {
			flex.SetGap(1)
		}
	}
	content := ui.Column(rows...)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Settings", widgets.NewScrollView(content), widgets.NewButton("Close", func() { dialog.Close() }))
	first.Focus()
}

// done tells what a change did: a failure, or what went well.
func (thisRef *TUI) done(err error, failed, succeeded string) {
	if err != nil {
		widgets.Notify(thisRef.app, failed+": "+message(err), widgets.Failure)
		return
	}
	widgets.Notify(thisRef.app, succeeded, widgets.Success)
}

// background runs a change to the account, and tells how it went.
func (thisRef *TUI) background(change func(ctx context.Context) error, failed, succeeded string) {
	thisRef.app.Go(func(ctx context.Context) {
		err := change(ctx)
		thisRef.app.Do(func() { thisRef.done(err, failed, succeeded) })
	})
}

func (thisRef *TUI) changeName() {
	thisRef.askLine("Your name", "your name, as others see it", thisRef.state.Me.Name, func(name string) {
		thisRef.background(func(ctx context.Context) error {
			_, err := thisRef.client.UpdateProfile(ctx, chatapi.ProfileUpdate{Name: &name})
			return err
		}, "Name not changed", "Name changed.")
	})
}

// askSecrets asks for secrets in a dialog, one masked line each, and gives
// them to then (wiped after).
func (thisRef *TUI) askSecrets(title, action string, placeholders []string, then func(secrets []string)) {
	inputs := make([]*widgets.SecretInput, len(placeholders))
	rows := make([]ui.Widget, len(placeholders))
	var dialog *widgets.Dialog
	done := func() {
		secrets := make([]string, len(inputs))
		for i, input := range inputs {
			secret := input.Bytes()
			secrets[i] = string(secret)
			clear(secret)
			input.Wipe()
		}
		dialog.Close()
		then(secrets)
	}
	for i, placeholder := range placeholders {
		input := widgets.NewSecretInput(placeholder)
		input.SetWidth(ui.Cells(48))
		next := i + 1
		input.OnSubmit(func() {
			if next < len(inputs) {
				inputs[next].Focus()
			} else {
				done()
			}
		})
		inputs[i], rows[i] = input, input
	}
	ok := widgets.NewButton(action, done)
	ok.SetPrimary(true)
	content := ui.Column(rows...)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, title, content, widgets.NewButton("Cancel", func() {
		for _, input := range inputs {
			input.Wipe()
		}
		dialog.Close()
	}), ok)
	inputs[0].Focus()
}

func (thisRef *TUI) changePassword(methods chatapi.SignInMethods) {
	if !methods.Password && len(methods.Passkeys) > 0 {
		widgets.Notify(thisRef.app, "You have no password: set one in the web UI, which asks one of your passkeys first.", widgets.Info)
		return
	}
	placeholders := []string{"new password", "new password again"}
	if methods.Password {
		placeholders = append([]string{"current password"}, placeholders...)
	}
	thisRef.askSecrets("Password", "Set", placeholders, func(secrets []string) {
		change := chatapi.PasswordChange{New: secrets[len(secrets)-2]}
		if methods.Password {
			change.Current = secrets[0]
		}
		if change.New != secrets[len(secrets)-1] {
			widgets.Notify(thisRef.app, "Password not set: the two new ones differ.", widgets.Failure)
			return
		}
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SetPassword(ctx, change) }, "Password not set", "Password set.")
	})
	if methods.Password && len(methods.Passkeys) >= 2 {
		widgets.Notify(thisRef.app, "Holding two passkeys, you may remove your password instead: the account dialog's Passkeys… has it.", widgets.Info)
	}
}

func (thisRef *TUI) twoStep(methods chatapi.SignInMethods) {
	if methods.TwoStep {
		if !methods.Password {
			widgets.Notify(thisRef.app, "Turning two-step sign-in off needs a password: set one first.", widgets.Info)
			return
		}
		thisRef.askSecrets("Turn two-step sign-in off", "Turn off", []string{"your password"}, func(secrets []string) {
			thisRef.background(func(ctx context.Context) error { return thisRef.client.StopTwoStep(ctx, secrets[0]) },
				"Two-step sign-in stays on", "Two-step sign-in is off.")
		})
		return
	}
	client := thisRef.client
	thisRef.app.Go(func(ctx context.Context) {
		key, err := client.StartTwoStep(ctx)
		thisRef.app.Do(func() {
			if err != nil {
				widgets.Notify(thisRef.app, "Two-step sign-in: "+message(err), widgets.Failure)
				return
			}
			thisRef.confirmTwoStep(key)
		})
	})
}

// confirmTwoStep shows the authenticator app's key, as a QR code and as
// text, and takes a code of it.
func (thisRef *TUI) confirmTwoStep(key chatapi.TwoStepKey) {
	var rows []ui.Widget
	if code, err := qrcode.Encode(key.URI, qrcode.Medium); err == nil {
		rows = append(rows, widgets.NewLabel(strings.TrimRight(code.TextInverted(), "\n")))
	}
	secret := widgets.NewLabel("Scan it with an authenticator app, or type in the key: " + key.Secret)
	secret.SetWrap(true)
	code := widgets.NewInput("the code the app shows")
	code.SetWidth(ui.Cells(24))
	rows = append(rows, secret, code)
	var dialog *widgets.Dialog
	confirm := func() {
		typed := strings.TrimSpace(code.Text())
		if typed == "" {
			return
		}
		dialog.Close()
		client := thisRef.client
		thisRef.app.Go(func(ctx context.Context) {
			recovery, err := client.ConfirmTwoStep(ctx, typed)
			thisRef.app.Do(func() {
				if err != nil {
					widgets.Notify(thisRef.app, "Two-step sign-in stays off: "+message(err), widgets.Failure)
					return
				}
				thisRef.showRecovery(recovery)
			})
		})
	}
	code.OnSubmit(func(string) { confirm() })
	ok := widgets.NewButton("Turn on", confirm)
	ok.SetPrimary(true)
	content := ui.Column(rows...)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Turn two-step sign-in on", content, widgets.NewButton("Cancel", func() { dialog.Close() }), ok)
	code.Focus()
}

func (thisRef *TUI) showRecovery(codes []string) {
	text := widgets.NewLabel("Two-step sign-in is on. Recovery codes, each good once in place of a code. They are shown only now: keep them somewhere safe.\n\n  " + strings.Join(codes, "\n  "))
	text.SetWrap(true)
	var dialog *widgets.Dialog
	ok := widgets.NewButton("I kept them", func() { dialog.Close() })
	ok.SetPrimary(true)
	dialog = widgets.ShowDialog(thisRef.app, "Recovery codes", text, ok)
	ok.Focus()
}

// reauth asks what proves it is the user before a change to how they sign
// in: their password; with none and no passkeys, nothing (an account an
// admin made). A user with only passkeys does it in the web UI.
func (thisRef *TUI) reauth(methods chatapi.SignInMethods, then func(*chatapi.Reauth)) {
	switch {
	case methods.Password:
		thisRef.askSecrets("Your password", "Continue", []string{"your password"}, func(secrets []string) {
			then(&chatapi.Reauth{Password: secrets[0]})
		})
	case len(methods.Passkeys) > 0:
		widgets.Notify(thisRef.app, "You have no password: the server wants one of your passkeys first, which the web UI asks (it has a browser).", widgets.Info)
	default:
		then(&chatapi.Reauth{})
	}
}

func (thisRef *TUI) showProviders(methods chatapi.SignInMethods) {
	linked := map[string]bool{}
	for _, account := range methods.Linked {
		linked[account.Provider] = true
	}
	var dialog *widgets.Dialog
	var rows []ui.Widget
	var first *widgets.Button
	for _, name := range methods.Providers {
		provider := name
		label := widgets.NewLabel(provider)
		label.SetWidth(ui.Cells(28))
		var button *widgets.Button
		if linked[provider] {
			button = widgets.NewButton("Unlink", func() {
				dialog.Close()
				thisRef.background(func(ctx context.Context) error { return thisRef.client.UnlinkSignInWith(ctx, provider) },
					"Not unlinked", provider+" signs you in no more.")
			})
		} else {
			button = widgets.NewButton("Link…", func() {
				dialog.Close()
				thisRef.reauth(methods, func(reauth *chatapi.Reauth) { thisRef.linkProvider(provider, reauth) })
			})
		}
		if first == nil {
			first = button
		}
		rows = append(rows, ui.Row(label, button))
	}
	help := widgets.NewLabel("A linked account signs you in through its provider, in your browser.")
	help.SetWrap(true)
	help.SetTone(widgets.ToneMuted)
	content := ui.Column(append(rows, help)...)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Providers", content, widgets.NewButton("Close", func() { dialog.Close() }))
	if first != nil {
		first.Focus()
	}
}

// linkProvider links the user's account at a provider: its page opened in
// the browser by the daemon, the address said too.
func (thisRef *TUI) linkProvider(provider string, reauth *chatapi.Reauth) {
	client := thisRef.client
	thisRef.app.Go(func(ctx context.Context) {
		start, err := client.StartProvider(ctx, clientapi.ProviderStart{Provider: provider, Link: true, Reauth: reauth, Open: true})
		if err != nil {
			thisRef.app.Do(func() { thisRef.done(err, "Not linked", "") })
			return
		}
		thisRef.app.Do(func() {
			widgets.Notify(thisRef.app, "Sign in at "+provider+" in your browser. If none opened, open: "+start.URL, widgets.Info)
		})
		_, err = client.FinishProvider(ctx, "")
		thisRef.app.Do(func() { thisRef.done(err, "Not linked", "Linked: "+provider+" signs you in.") })
	})
}

func (thisRef *TUI) showPasskeys(methods chatapi.SignInMethods) {
	var dialog *widgets.Dialog
	var rows []ui.Widget
	now := time.Now()
	for _, passkey := range methods.Passkeys {
		id := passkey.ID
		label := widgets.NewLabel(fmt.Sprintf("%s · added %s · used %s", strings.TrimSpace(passkey.Name), passkey.Added.Local().Format("2006-01-02"), live.Ago(passkey.LastUsed, now)))
		label.SetWidth(ui.Cells(52))
		name := strings.TrimSpace(passkey.Name)
		remove := widgets.NewButton("Remove", func() {
			dialog.Close()
			// asked first (the owner, 2026-11-20)
			thisRef.confirmAction("Remove the passkey “"+name+"”?", "It signs you in no more.", "Remove", func() {
				thisRef.background(func(ctx context.Context) error { return thisRef.client.RemovePasskey(ctx, id) }, "Not removed", "Passkey removed.")
			})
		})
		rows = append(rows, ui.Row(label, remove))
	}
	if len(rows) == 0 {
		rows = append(rows, widgets.NewLabel("No passkeys yet."))
	}
	help := widgets.NewLabel("A passkey is added in the web UI (comms-chat-team-wui open), which has a browser. Holding two, you may remove your password.")
	help.SetWrap(true)
	help.SetTone(widgets.ToneMuted)
	rows = append(rows, help)
	closeButton := widgets.NewButton("Close", func() { dialog.Close() })
	buttons := []*widgets.Button{closeButton}
	if methods.Password && len(methods.Passkeys) >= 2 {
		buttons = append([]*widgets.Button{widgets.NewButton("Remove my password…", func() {
			dialog.Close()
			thisRef.askSecrets("Remove your password", "Remove", []string{"your password"}, func(secrets []string) {
				thisRef.background(func(ctx context.Context) error { return thisRef.client.RemovePassword(ctx, secrets[0]) },
					"Password kept", "Password removed: sign in with a passkey from now on.")
			})
		})}, buttons...)
	}
	content := ui.Column(rows...)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Passkeys", content, buttons...)
	closeButton.Focus() // not a passkey's Remove: an Enter as it opens removes nothing (R211)
}

// showDevices lists the user's devices, each with Sign out.
func (thisRef *TUI) showDevices() {
	client := thisRef.client
	thisRef.app.Go(func(ctx context.Context) {
		devices, err := client.Devices(ctx)
		thisRef.app.Do(func() {
			if err != nil {
				widgets.Notify(thisRef.app, "Devices: "+message(err), widgets.Failure)
				return
			}
			var dialog *widgets.Dialog
			var rows []ui.Widget
			var first *widgets.Button
			now := time.Now()
			for _, device := range devices {
				id, current := device.ID, device.Current
				name := device.Name
				if current {
					name += " (this device)"
				}
				label := widgets.NewLabel(fmt.Sprintf("%s · signed in %s · seen %s", name, device.Created.Local().Format("2006-01-02"), live.Ago(device.LastSeen, now)))
				label.SetWidth(ui.Cells(60))
				button := widgets.NewButton("Sign out", func() {
					dialog.Close()
					if current {
						thisRef.confirmSignOut()
						return
					}
					// asked first, as the GUI and the page ask (R211)
					thisRef.confirmAction("Sign "+device.Name+" out?", "It needs to sign in again.", "Sign out", func() {
						thisRef.background(func(ctx context.Context) error { return client.RevokeDevice(ctx, id) }, "Not signed out", "That device is signed out.")
					})
				})
				if first == nil {
					first = button
				}
				rows = append(rows, ui.Row(label, button))
			}
			content := ui.Column(rows...)
			content.SetGap(1)
			dialog = widgets.ShowDialog(thisRef.app, "Devices signed in", content, widgets.NewButton("Close", func() { dialog.Close() }))
			if first != nil {
				first.Focus()
			}
		})
	})
}

// showDoNotDisturb offers do-not-disturb's lengths, and off.
func (thisRef *TUI) showDoNotDisturb() {
	var dialog *widgets.Dialog
	set := func(dnd chatapi.DoNotDisturb, said string) func() {
		return func() {
			dialog.Close()
			thisRef.background(func(ctx context.Context) error { return thisRef.client.SetDoNotDisturb(ctx, dnd) }, "Not changed", said)
		}
	}
	var buttons []ui.Widget
	var first *widgets.Button
	for _, length := range live.QuietFor {
		button := widgets.NewButton(length.Words, set(live.Quiet(length.For, time.Now()), "Do not disturb: no notifications."))
		if first == nil {
			first = button
		}
		buttons = append(buttons, button)
	}
	off := widgets.NewButton("Off", set(chatapi.DoNotDisturb{}, "Notifications are back."))
	help := widgets.NewLabel("No notifications while it lasts, on every device of yours; others see you as busy.")
	help.SetWrap(true)
	help.SetTone(widgets.ToneMuted)
	row := ui.Row(append(buttons, off)...)
	row.SetGap(1)
	row.SetWrap(true)
	content := ui.Column(help, row)
	content.SetGap(1)
	dialog = widgets.ShowDialog(thisRef.app, "Do not disturb", content, widgets.NewButton("Cancel", func() { dialog.Close() }))
	first.Focus()
}

func (thisRef *TUI) confirmSignOut() {
	text := widgets.NewLabel("Sign this device out? Its token is revoked and what it keeps of the org is emptied; you sign in again here to come back.")
	text.SetWrap(true)
	var dialog *widgets.Dialog
	ok := widgets.NewButton("Sign out", func() {
		dialog.Close()
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SignOut(ctx) }, "Not signed out", "Signed out.")
	})
	ok.SetPrimary(true) // the action keeps its accent (the owner, 2026-11-20),
	ok.SetDefault(false)
	cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
	cancel.SetDefault(true) // Cancel the default, as every destructive question's (R211)
	dialog = widgets.ShowDialog(thisRef.app, "Sign out", text, cancel, ok)
	cancel.Focus()
}
