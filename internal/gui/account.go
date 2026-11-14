package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	qrcode "goframework.io/codecs-image-qrcode"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// The Account menu: the user's profile, how they sign in (password,
// two-step, providers, passkeys), their devices, do-not-disturb, signing
// out. Each change to how they sign in asks the password first (the
// server's re-authentication); a user with none proves it with a passkey,
// in the web UI.

// focus puts the keyboard focus on c.
func (thisRef *GUI) focus(c widget.Component) {
	if f, ok := c.(interface{ RequestFocus() }); ok {
		f.RequestFocus()
	}
}

// background runs a change in the background, and says how it went.
func (thisRef *GUI) background(change func(ctx context.Context) error, failed, succeeded string) {
	go func() {
		err := change(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast(failed + ": " + reason(err))
				return
			}
			if succeeded != "" {
				widgets.ShowToast(thisRef.root, succeeded, widgets.ToastSuccess, 4*time.Second)
			}
		})
	}()
}

// account reads how the user signs in, and opens the account dialog.
func (thisRef *GUI) account() {
	if !thisRef.state.Known {
		return
	}
	go func() {
		methods, err := thisRef.client.SignInMethods(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Account: " + reason(err))
				return
			}
			thisRef.accountDialog(methods)
		})
	}()
}

func (thisRef *GUI) accountDialog(methods chatapi.SignInMethods) {
	me := thisRef.state.Me
	then := func(run func()) func() {
		return func() {
			thisRef.close()
			run()
		}
	}
	name := widgets.NewTextField(me.Name, "your name", nil)
	name.SetAccessibleName("Your name")
	saveName := func() {
		typed := strings.TrimSpace(name.Text)
		thisRef.close()
		if typed == me.Name {
			return
		}
		thisRef.background(func(ctx context.Context) error {
			_, err := thisRef.client.UpdateProfile(ctx, chatapi.ProfileUpdate{Name: &typed})
			return err
		}, "Name not changed", "Name changed.")
	}
	name.OnSubmit = func(string) { saveName() }
	yes := map[bool]string{true: "on", false: "off"}
	password := "none"
	if methods.Password {
		password = "set"
	}
	lines := []string{fmt.Sprintf("@%s · %s %s", me.Handle, live.Mark(thisRef.presence[me.ID]), live.Words(thisRef.presence[me.ID])),
		"Password: " + password + " · two-step sign-in: " + yes[methods.TwoStep]}
	if methods.PasskeysOn {
		lines = append(lines, fmt.Sprintf("Passkeys: %d (added in the web UI)", len(methods.Passkeys)))
	}
	if quiet := live.QuietWords(thisRef.state.Prefs, time.Now()); quiet != "" {
		lines = append(lines, "Notifications: "+quiet)
	}
	summary := widgets.NewLabel(strings.Join(lines, "\n"))
	summary.Wrap = true
	signIn := widgets.NewRow(widgets.NewButton("Password…", then(func() { thisRef.changePassword(methods) })),
		widgets.NewButton("Two-step sign-in…", then(func() { thisRef.twoStep(methods) }))).WithGap(8)
	if len(methods.Providers) > 0 {
		signIn.Add(widgets.NewButton("Providers…", then(func() { thisRef.providers(methods) })))
	}
	if methods.PasskeysOn {
		signIn.Add(widgets.NewButton("Passkeys…", then(func() { thisRef.passkeys(methods) })))
	}
	more := widgets.NewRow(widgets.NewButton("Devices…", then(thisRef.devices)), widgets.NewButton("Do not disturb…", then(thisRef.doNotDisturb)),
		widgets.NewButton("Sign out…", then(thisRef.confirmSignOut))).WithGap(8)
	body := widgets.NewColumn(widgets.NewLabel("Your name, as others see it"), name, summary, signIn, more).WithGap(10)
	thisRef.dialog("Account", body, name, widgets.NewButton("Close", thisRef.close), widgets.NewButton("Save name", saveName))
}

// askSecrets asks for secrets in a dialog, one passphrase field each, and
// gives them to then (wiped after).
func (thisRef *GUI) askSecrets(title, question, action string, placeholders []string, then func(secrets []string)) {
	fields := make([]*widgets.SecretField, len(placeholders))
	body := widgets.NewColumn().WithGap(10)
	label := widgets.NewLabel(question)
	label.Wrap = true
	body.Add(label)
	done := func() {
		secrets := make([]string, len(fields))
		for i, field := range fields {
			secret := field.Bytes()
			secrets[i] = string(secret)
			clear(secret)
			field.Wipe()
		}
		thisRef.close()
		then(secrets)
	}
	for i, placeholder := range placeholders {
		field := widgets.NewSecretField(placeholder)
		field.SetAccessibleName(placeholder)
		next := i + 1
		field.OnSubmit = func(*widgets.SecretField) {
			if next < len(fields) {
				thisRef.focus(fields[next])
			} else {
				done()
			}
		}
		fields[i] = field
		body.Add(field)
	}
	thisRef.dialog(title, body, fields[0], widgets.NewButton("Cancel", func() {
		for _, field := range fields {
			field.Wipe()
		}
		thisRef.close()
	}), widgets.NewButton(action, done))
}

func (thisRef *GUI) changePassword(methods chatapi.SignInMethods) {
	if !methods.Password && len(methods.Passkeys) > 0 {
		thisRef.toast("You have no password: set one in the web UI, which asks one of your passkeys first.")
		return
	}
	placeholders := []string{"New password", "New password again"}
	if methods.Password {
		placeholders = append([]string{"Current password"}, placeholders...)
	}
	thisRef.askSecrets("Password", "Eight characters at least.", "Set", placeholders, func(secrets []string) {
		change := chatapi.PasswordChange{New: secrets[len(secrets)-2]}
		if methods.Password {
			change.Current = secrets[0]
		}
		if change.New != secrets[len(secrets)-1] {
			thisRef.toast("Password not set: the two new ones differ.")
			return
		}
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SetPassword(ctx, change) }, "Password not set", "Password set.")
	})
}

func (thisRef *GUI) twoStep(methods chatapi.SignInMethods) {
	if methods.TwoStep {
		if !methods.Password {
			thisRef.toast("Turning two-step sign-in off needs a password: set one first.")
			return
		}
		thisRef.askSecrets("Turn two-step sign-in off", "Your password, to turn it off.", "Turn off", []string{"Your password"}, func(secrets []string) {
			thisRef.background(func(ctx context.Context) error { return thisRef.client.StopTwoStep(ctx, secrets[0]) },
				"Two-step sign-in stays on", "Two-step sign-in is off.")
		})
		return
	}
	go func() {
		key, err := thisRef.client.StartTwoStep(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Two-step sign-in: " + reason(err))
				return
			}
			thisRef.confirmTwoStep(key)
		})
	}()
}

// confirmTwoStep shows the authenticator app's key as a QR code and as
// text, and takes a code of it.
func (thisRef *GUI) confirmTwoStep(key chatapi.TwoStepKey) {
	body := widgets.NewColumn().WithGap(10)
	if code, err := qrcode.Encode(key.URI, qrcode.Medium); err == nil {
		picture := widgets.NewPicture(paint2d.NewImageFromNRGBA(code.Image(4)))
		picture.SetAccessibleName("The key as a QR code")
		body.Add(picture)
	}
	secret := widgets.NewLabel("Scan it with an authenticator app, or type in the key: " + key.Secret)
	secret.Wrap = true
	code := widgets.NewTextField("", "the code the app shows", nil)
	code.SetAccessibleName("Code")
	body.Add(secret)
	body.Add(code)
	confirm := func() {
		typed := strings.TrimSpace(code.Text)
		if typed == "" {
			return
		}
		thisRef.close()
		go func() {
			recovery, err := thisRef.client.ConfirmTwoStep(thisRef.ctx, typed)
			thisRef.post(func() {
				if err != nil {
					thisRef.toast("Two-step sign-in stays off: " + reason(err))
					return
				}
				text := widgets.NewLabel("Two-step sign-in is on. Recovery codes, each good once in place of a code. They are shown only now: keep them somewhere safe.\n\n" + strings.Join(recovery, "\n"))
				text.Wrap = true
				ok := widgets.NewButton("I kept them", thisRef.close)
				thisRef.dialog("Recovery codes", text, ok, ok)
			})
		}()
	}
	code.OnSubmit = func(string) { confirm() }
	thisRef.dialog("Turn two-step sign-in on", body, code, widgets.NewButton("Cancel", thisRef.close), widgets.NewButton("Turn on", confirm))
}

// reauth asks what proves it is the user before a change to how they sign
// in: their password; with none and no passkeys, nothing. A user with only
// passkeys does it in the web UI.
func (thisRef *GUI) reauth(methods chatapi.SignInMethods, then func(*chatapi.Reauth)) {
	switch {
	case methods.Password:
		thisRef.askSecrets("Your password", "The server asks your password before a change to how you sign in.", "Continue", []string{"Your password"},
			func(secrets []string) { then(&chatapi.Reauth{Password: secrets[0]}) })
	case len(methods.Passkeys) > 0:
		thisRef.toast("You have no password: the server wants one of your passkeys first, which the web UI asks (it has a browser).")
	default:
		then(&chatapi.Reauth{})
	}
}

func (thisRef *GUI) providers(methods chatapi.SignInMethods) {
	linked := map[string]bool{}
	for _, account := range methods.Linked {
		linked[account.Provider] = true
	}
	body := widgets.NewColumn().WithGap(8)
	var first widget.Component
	for _, name := range methods.Providers {
		provider := name
		var button *widgets.Button
		if linked[provider] {
			button = widgets.NewButton("Unlink", func() {
				thisRef.close()
				thisRef.background(func(ctx context.Context) error { return thisRef.client.UnlinkSignInWith(ctx, provider) },
					"Not unlinked", provider+" signs you in no more.")
			})
		} else {
			button = widgets.NewButton("Link…", func() {
				thisRef.close()
				thisRef.reauth(methods, func(reauth *chatapi.Reauth) { thisRef.link(provider, reauth) })
			})
		}
		if first == nil {
			first = button
		}
		row := widgets.NewRow().WithGap(10)
		row.AddFlex(widgets.NewLabel(provider), 1)
		row.Add(button)
		body.Add(row)
	}
	close := widgets.NewButton("Close", thisRef.close)
	if first == nil {
		first = close
	}
	thisRef.dialog("Providers", body, first, close)
}

// link links the user's account at a provider: its page opened in the
// browser by the daemon, the address said too.
func (thisRef *GUI) link(provider string, reauth *chatapi.Reauth) {
	go func() {
		start, err := thisRef.client.StartProvider(thisRef.ctx, clientapi.ProviderStart{Provider: provider, Link: true, Reauth: reauth, Open: true})
		if err != nil {
			thisRef.post(func() { thisRef.toast("Not linked: " + reason(err)) })
			return
		}
		thisRef.post(func() {
			widgets.ShowToast(thisRef.root, "Sign in at "+provider+" in your browser. If none opened, open: "+start.URL, widgets.ToastInfo, 10*time.Second)
		})
		_, err = thisRef.client.FinishProvider(thisRef.ctx, "")
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Not linked: " + reason(err))
				return
			}
			widgets.ShowToast(thisRef.root, "Linked: "+provider+" signs you in.", widgets.ToastSuccess, 4*time.Second)
		})
	}()
}

func (thisRef *GUI) passkeys(methods chatapi.SignInMethods) {
	body := widgets.NewColumn().WithGap(8)
	now := time.Now()
	for _, passkey := range methods.Passkeys {
		id := passkey.ID
		row := widgets.NewRow().WithGap(10)
		row.AddFlex(widgets.NewLabel(fmt.Sprintf("%s · added %s · used %s", strings.TrimSpace(passkey.Name), passkey.Added.Local().Format("2006-01-02"), live.Ago(passkey.LastUsed, now))), 1)
		row.Add(widgets.NewButton("Remove", func() {
			thisRef.close()
			thisRef.background(func(ctx context.Context) error { return thisRef.client.RemovePasskey(ctx, id) }, "Not removed", "Passkey removed.")
		}))
		body.Add(row)
	}
	if len(methods.Passkeys) == 0 {
		body.Add(widgets.NewLabel("No passkeys yet."))
	}
	help := widgets.NewLabel("A passkey is added in the web UI (comms-chat-team-wui open), which has a browser. Holding two, you may remove your password.")
	help.Wrap = true
	body.Add(help)
	close := widgets.NewButton("Close", thisRef.close)
	actions := []widget.Component{close}
	if methods.Password && len(methods.Passkeys) >= 2 {
		actions = append([]widget.Component{widgets.NewButton("Remove my password…", func() {
			thisRef.close()
			thisRef.askSecrets("Remove your password", "You then sign in with your passkeys.", "Remove", []string{"Your password"}, func(secrets []string) {
				thisRef.background(func(ctx context.Context) error { return thisRef.client.RemovePassword(ctx, secrets[0]) },
					"Password kept", "Password removed: sign in with a passkey from now on.")
			})
		})}, actions...)
	}
	thisRef.dialog("Passkeys", body, close, actions...)
}

// devices lists the user's devices, each with Sign out.
func (thisRef *GUI) devices() {
	go func() {
		devices, err := thisRef.client.Devices(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				thisRef.toast("Devices: " + reason(err))
				return
			}
			body := widgets.NewColumn().WithGap(8)
			now := time.Now()
			for _, device := range devices {
				id, current := device.ID, device.Current
				name := device.Name
				if current {
					name += " (this device)"
				}
				row := widgets.NewRow().WithGap(10)
				row.AddFlex(widgets.NewLabel(fmt.Sprintf("%s · signed in %s · seen %s", name, device.Created.Local().Format("2006-01-02"), live.Ago(device.LastSeen, now))), 1)
				row.Add(widgets.NewButton("Sign out", func() {
					thisRef.close()
					if current {
						thisRef.confirmSignOut()
						return
					}
					thisRef.background(func(ctx context.Context) error { return thisRef.client.RevokeDevice(ctx, id) }, "Not signed out", "That device is signed out.")
				}))
				body.Add(row)
			}
			close := widgets.NewButton("Close", thisRef.close)
			thisRef.dialog("Devices signed in", body, close, close)
		})
	}()
}

func (thisRef *GUI) doNotDisturb() {
	body := widgets.NewColumn().WithGap(8)
	help := widgets.NewLabel("No notifications while it lasts, on every device of yours; others see you as busy.")
	help.Wrap = true
	body.Add(help)
	set := func(dnd chatapi.DoNotDisturb, said string) func() {
		return func() {
			thisRef.close()
			thisRef.background(func(ctx context.Context) error { return thisRef.client.SetDoNotDisturb(ctx, dnd) }, "Not changed", said)
		}
	}
	var first widget.Component
	for _, length := range live.QuietFor {
		button := widgets.NewButton(length.Words, set(live.Quiet(length.For, time.Now()), "Do not disturb: no notifications."))
		if first == nil {
			first = button
		}
		body.Add(button)
	}
	body.Add(widgets.NewButton("Off", set(chatapi.DoNotDisturb{}, "Notifications are back.")))
	thisRef.dialog("Do not disturb", body, first, widgets.NewButton("Cancel", thisRef.close))
}

func (thisRef *GUI) confirmSignOut() {
	text := widgets.NewLabel("Sign this device out? Its token is revoked and what it keeps of the org is emptied; you sign in again here to come back.")
	text.Wrap = true
	ok := widgets.NewButton("Sign out", func() {
		thisRef.close()
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SignOut(ctx) }, "Not signed out", "Signed out.")
	})
	thisRef.dialog("Sign out", text, ok, widgets.NewButton("Cancel", thisRef.close), ok)
}
