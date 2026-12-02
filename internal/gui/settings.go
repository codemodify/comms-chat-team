package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/live"
	qrcode "goframework.io/codecs-image-qrcode"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui-widgets/owntheme"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// Settings (the title bar's gear, Ctrl+,): the user's own account and
// preferences in a sheet, its sections listed on its left: Profile,
// Sign-in and security, Devices, Notifications, Privacy, Appearance, About;
// Sign out of this device at its foot. Each change to how they sign in asks
// the password first (the server's re-authentication); a user with none
// proves it with a passkey, in the web UI.

// Version is the desktop UI's version, for Settings › About; main sets it.
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

type settingsState struct {
	settingsList  *widgets.ListView
	settingsPages []*widgets.FlexBox
	settingsOpen  bool
}

var settingsSections = []struct{ key, title string }{
	{"profile", "Profile"},
	{"security", "Sign-in and security"},
	{"devices", "Devices"},
	{"notifications", "Notifications"},
	{"privacy", "Privacy"},
	{"appearance", "Appearance"},
	{"about", "About"},
}

// settingsChrome is what Settings' dialog takes around its body: its
// title, its button row, its margins and the window's border.
const settingsChrome = 200

// openSettings opens Settings on a section ("" the first).
func (thisRef *GUI) openSettings(section string) {
	if !thisRef.state.Known {
		return
	}
	widget.DismissPopup(thisRef.root)
	at := max(0, slices.IndexFunc(settingsSections, func(s struct{ key, title string }) bool { return s.key == section }))
	thisRef.settingsPages = make([]*widgets.FlexBox, len(settingsSections))
	stack := widgets.NewStack()
	for i := range settingsSections {
		page := widgets.NewColumn().WithGap(16).WithPadding(24, 18, 24, 18)
		thisRef.settingsPages[i] = page
		if settingsSections[i].key == "appearance" {
			// the themes' table scrolls itself and takes the pane's room
			// (AddFlex): in a scroll view it believed it had more height than
			// the pane showed, and the chosen theme's row could sit below
			// the view (R253)
			stack.Add(page)
			continue
		}
		stack.Add(widgets.NewScrollView(page))
	}
	show := func(i int) {
		if i < 0 || i >= len(settingsSections) {
			return
		}
		for j, page := range stack.Children() {
			page.SetVisible(j == i)
		}
		thisRef.fillSettings(i)
		stack.RequestLayout()
	}
	list := widgets.NewListView(len(settingsSections), func(i int) string { return settingsSections[i].title }, nil)
	list.Sidebar, list.DisableTypeAhead = true, true
	list.Selected = at
	list.OnSelect = show
	list.SetAccessibleName("Settings")
	thisRef.settingsList = list
	signOut := widgets.NewButton("Sign out…", thisRef.confirmSignOut)
	signOut.Icon, signOut.Tip = style.IconQuit, "Sign out of this device"
	side := widgets.NewColumn().WithGap(0)
	side.AddFlex(list, 1)
	side.Add(widgets.NewColumn(signOut).WithPadding(10, 8, 10, 10))
	body := widgets.NewRow().WithGap(0)
	body.Add(widgets.NewWidthBox(220, widgets.NewBox(widgets.BackgroundSurface, side).WithRules(style.EdgeRight)))
	body.AddFlex(stack, 1)
	show(at)
	done := widgets.NewButton("Close", func() { thisRef.settingsOpen = false; thisRef.close() })
	thisRef.settingsOpen = true
	// 520 pixels high where the window has the room; less in a shorter
	// one, so the dialog never scrolls its foot (and the themes' last
	// rows) out of sight (R253: desk's window settles at 1198x664 inside)
	height := float32(520)
	if room := thisRef.root.LocalBounds().Dy() - settingsChrome; room > 0 && room < height {
		height = max(room, 320)
	}
	thisRef.dialog("Settings", widgets.NewWidthBox(860, widgets.NewHeightBox(height, body)), list, done)
}

// refreshSettings fills the section shown again, after a change.
func (thisRef *GUI) refreshSettings() {
	if thisRef.settingsOpen && thisRef.settingsList != nil {
		thisRef.fillSettings(thisRef.settingsList.Selected)
	}
}

// fillSettings fills section i.
func (thisRef *GUI) fillSettings(i int) {
	if i < 0 || i >= len(thisRef.settingsPages) {
		return
	}
	page := thisRef.settingsPages[i]
	page.ClearChildren()
	page.Add(heading(settingsSections[i].title))
	switch settingsSections[i].key {
	case "profile":
		thisRef.profilePage(page)
	case "security":
		thisRef.securityPage(page)
	case "devices":
		thisRef.devicesPage(page)
	case "notifications":
		thisRef.notificationsPage(page)
	case "privacy":
		thisRef.privacyPage(page)
	case "appearance":
		thisRef.appearancePage(page)
	case "about":
		thisRef.aboutAppPage(page)
	}
	page.RequestLayout()
}

func heading(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Bold, l.Scale = true, 1.25
	return l
}

func muted(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Tone, l.Wrap = widgets.ToneMuted, true
	return l
}

// settingRow is a setting: its name and a line under it, its control at the
// end.
func settingRow(name, line string, controls ...widget.Component) widget.Component {
	title := widgets.NewLabel(name)
	title.Bold = true
	words := widgets.NewColumn(title).WithGap(2)
	if line != "" {
		words.Add(muted(line))
	}
	row := widgets.NewRow().WithGap(12).WithAlign(layout.AlignCenter)
	row.AddFlex(words, 1)
	for _, c := range controls {
		row.Add(c)
	}
	return widgets.NewColumn(row, widgets.NewSeparator()).WithGap(12)
}

func (thisRef *GUI) profilePage(page *widgets.FlexBox) {
	me := thisRef.state.Me
	name := widgets.NewTextField(me.Name, "your name", nil)
	name.SetAccessibleName("Your name")
	save := func() {
		typed := strings.TrimSpace(name.Text)
		if typed == me.Name || typed == "" {
			return
		}
		thisRef.background(func(ctx context.Context) error {
			_, err := thisRef.client.UpdateProfile(ctx, chatapi.ProfileUpdate{Name: &typed})
			return err
		}, "Name not changed", "Name changed.")
	}
	name.OnSubmit = func(string) { save() }
	saveButton := widgets.NewButton("Save", save)
	nameRow := widgets.NewRow().WithGap(8)
	nameRow.AddFlex(name, 1)
	nameRow.Add(saveButton)
	avatar := widgets.NewAvatar(nameOf(me), me.ID)
	avatar.Size = 64
	page.Add(widgets.NewRow(avatar))
	page.Add(labelled("Name, as others see it", nameRow))
	role := string(me.Role)
	if role != "" {
		role = strings.ToUpper(role[:1]) + role[1:]
	}
	page.Add(settingRow("@"+me.Handle, "Your handle: people mention you with it. Set when you were added."))
	page.Add(settingRow(role, "Your role in "+thisRef.state.Org.Name+"."))
}

func (thisRef *GUI) securityPage(page *widgets.FlexBox) {
	loading := muted("Reading how you sign in…")
	page.Add(loading)
	go func() {
		methods, err := thisRef.client.SignInMethods(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				loading.SetText("Not read: " + reason(err))
				return
			}
			page.Remove(loading)
			thisRef.securityRows(page, methods)
			page.RequestLayout()
		})
	}()
}

func (thisRef *GUI) securityRows(page *widgets.FlexBox, methods chatapi.SignInMethods) {
	password := "No password: you sign in another way."
	action := "Set…"
	if methods.Password {
		password, action = "Set. Eight characters at least.", "Change…"
	}
	controls := []widget.Component{widgets.NewButton(action, func() { thisRef.changePassword(methods) })}
	if methods.Password && len(methods.Passkeys) >= 2 {
		controls = append(controls, widgets.NewButton("Remove…", func() {
			thisRef.askSecrets("Remove your password", "You then sign in with your passkeys.", "Remove", []string{"Your password"}, func(secrets []string) {
				thisRef.background(func(ctx context.Context) error { return thisRef.client.RemovePassword(ctx, secrets[0]) },
					"Password kept", "Password removed: sign in with a passkey from now on.")
				thisRef.refreshSettings()
			})
		}))
	}
	page.Add(settingRow("Password", password, controls...))
	twoStep := widgets.NewSwitch("", methods.TwoStep, nil)
	twoStep.SetAccessibleName("Two-step sign-in")
	twoStep.OnChange = func(bool) { twoStep.On = methods.TwoStep; twoStep.Invalidate(); thisRef.twoStep(methods) }
	line := "Off: a code from an authenticator app makes a stolen password useless."
	if methods.TwoStep {
		line = "On: signing in asks a code from your authenticator app, or a recovery code."
	}
	page.Add(settingRow("Two-step sign-in", line, twoStep))
	if len(methods.Providers) > 0 {
		linked := map[string]bool{}
		for _, account := range methods.Linked {
			linked[account.Provider] = true
		}
		for _, name := range methods.Providers {
			provider := name
			if linked[provider] {
				page.Add(settingRow(provider, "Linked: it signs you in.", widgets.NewButton("Unlink", func() {
					thisRef.background(func(ctx context.Context) error { return thisRef.client.UnlinkSignInWith(ctx, provider) },
						"Not unlinked", provider+" signs you in no more.")
					thisRef.refreshSettings()
				})))
				continue
			}
			page.Add(settingRow(provider, "Not linked.", widgets.NewButton("Link…", func() {
				thisRef.reauth(methods, func(reauth *chatapi.Reauth) { thisRef.link(provider, reauth) })
			})))
		}
	}
	if methods.PasskeysOn {
		now := time.Now()
		for _, passkey := range methods.Passkeys {
			id, name := passkey.ID, strings.TrimSpace(passkey.Name)
			var remove *widgets.Button
			remove = widgets.NewButton("Remove", func() {
				// asked first (the owner, 2026-11-20)
				thisRef.confirm(anchorOf(remove), "Remove the passkey “"+name+"”?", "It signs you in no more.", "Remove", func() {
					thisRef.background(func(ctx context.Context) error { return thisRef.client.RemovePasskey(ctx, id) }, "Not removed", "Passkey removed.")
					thisRef.refreshSettings()
				})
			})
			page.Add(settingRow("Passkey: "+name, fmt.Sprintf("Added %s · used %s", passkey.Added.Local().Format("2006-01-02"), live.Ago(passkey.LastUsed, now)), remove))
		}
		page.Add(muted("A passkey is added in the web UI (comms-chat-team-wui open), which has a browser. Holding two, you may remove your password."))
	}
}

func (thisRef *GUI) devicesPage(page *widgets.FlexBox) {
	loading := muted("Reading your devices…")
	page.Add(loading)
	go func() {
		devices, err := thisRef.client.Devices(thisRef.ctx)
		thisRef.post(func() {
			if err != nil {
				loading.SetText("Not read: " + reason(err))
				return
			}
			page.Remove(loading)
			now := time.Now()
			for _, device := range devices {
				id, current := device.ID, device.Current
				name := device.Name
				if current {
					name += " · this device"
				}
				var out *widgets.Button
				out = widgets.NewButton("Sign out", func() {
					if current {
						thisRef.confirmSignOut()
						return
					}
					thisRef.confirm(anchorOf(out), "Sign "+device.Name+" out?", "It needs to sign in again.", "Sign out", func() {
						thisRef.background(func(ctx context.Context) error { return thisRef.client.RevokeDevice(ctx, id) }, "Not signed out", "That device is signed out.")
						thisRef.refreshSettings()
					})
				})
				page.Add(settingRow(name, fmt.Sprintf("Signed in %s · seen %s", device.Created.Local().Format("2006-01-02"), live.Ago(device.LastSeen, now)), out))
			}
			page.RequestLayout()
		})
	}()
}

func (thisRef *GUI) notificationsPage(page *widgets.FlexBox) {
	quiet := live.QuietWords(thisRef.state.Prefs, time.Now())
	line := "Off: you hear of mentions and direct messages, and every channel set to."
	if quiet != "" {
		line = strings.ToUpper(quiet[:1]) + quiet[1:] + ": no notifications on any device of yours; others see you busy."
	}
	set := func(dnd chatapi.DoNotDisturb, said string) {
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SetDoNotDisturb(ctx, dnd) }, "Not changed", said)
	}
	lengths := widgets.NewRow().WithGap(6)
	for _, length := range live.QuietFor {
		words := map[time.Duration]string{30 * time.Minute: "30 min", time.Hour: "1 hour", 8 * time.Hour: "8 hours", 0: "Until I turn it off"}[length.For]
		lengths.Add(widgets.NewButton(words, func() { set(live.Quiet(length.For, time.Now()), "Do not disturb: no notifications.") }))
	}
	if quiet != "" {
		lengths.Add(widgets.NewButton("Turn it off", func() { set(chatapi.DoNotDisturb{}, "Notifications are back.") }))
	}
	page.Add(widgets.NewColumn(settingRow("Do not disturb", line), lengths).WithGap(8))
	var levels []string
	for id, level := range thisRef.state.Prefs.Notify {
		if level != chatapi.NotifyDefault && channelIn(thisRef.state, id) != nil {
			levels = append(levels, id)
		}
	}
	slices.SortFunc(levels, func(a, b string) int {
		return strings.Compare(channelName(thisRef.state, a), channelName(thisRef.state, b))
	})
	if len(levels) == 0 {
		page.Add(muted("Every channel notifies as by default: direct messages and mentions. A channel's own level is set in its About (ⓘ)."))
	}
	for _, id := range levels {
		c := channelIn(thisRef.state, id)
		name := "# " + c.Name
		if c.Direct {
			name = thisRef.directName(c)
		}
		channel := id
		control := widgets.NewSegmented([]string{"Default", "All", "Mentions", "Mute"}, live.LevelIndex(thisRef.state.Prefs.Level(id)), func(i int) {
			level := live.Levels[i].Level
			thisRef.background(func(ctx context.Context) error {
				return thisRef.client.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: channel, Level: level})
			}, "Not changed", "")
		})
		control.SetAccessibleName("Notifications of " + name)
		page.Add(settingRow(name, "", control))
	}
}

func (thisRef *GUI) privacyPage(page *widgets.FlexBox) {
	receipts := widgets.NewSwitch("", !thisRef.state.Me.NoReceipts, func(on bool) {
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SendReceipts(ctx, on) }, "Not switched", "")
	})
	receipts.SetAccessibleName("Read receipts")
	page.Add(settingRow("Read receipts", "Send and see read receipts: people see how far you read, you see how far they read. Off, you send none and see none.", receipts))
}

func (thisRef *GUI) appearancePage(page *widgets.FlexBox) {
	if thisRef.app == nil || thisRef.themeFile == "" {
		page.Add(muted("Not available in this window."))
		return
	}
	thisRef.look = owntheme.New(thisRef.app, thisRef.themeFile, "comms-chat-team")
	page.Add(muted("A theme picked here is this window's alone and applies at once. Until one is picked, comms-chat-team is in Breeze light."))
	page.AddFlex(thisRef.look.Component(), 1)
}

func (thisRef *GUI) aboutAppPage(page *widgets.FlexBox) {
	c := thisRef.state.Connection
	state := map[clientapi.ConnectionState]string{clientapi.Online: "online", clientapi.Syncing: "catching up", clientapi.Connecting: "connecting",
		clientapi.Offline: "no server set up", clientapi.SignedOut: "signed out"}[c.State]
	page.Add(settingRow("comms-chat-team "+Version, "The desktop UI: it talks to comms-chat-teamd, the client daemon on this machine, which talks to the team server."))
	page.Add(settingRow("Server", c.Server+" · "+state))
	page.Add(settingRow(thisRef.state.Org.Name, "The org on this server."))
}

// --- how the user signs in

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
		thisRef.background(func(ctx context.Context) error {
			err := thisRef.client.SetPassword(ctx, change)
			thisRef.post(thisRef.refreshSettings)
			return err
		}, "Password not set", "Password set.")
	})
}

func (thisRef *GUI) twoStep(methods chatapi.SignInMethods) {
	if methods.TwoStep {
		if !methods.Password {
			thisRef.toast("Turning two-step sign-in off needs a password: set one first.")
			return
		}
		thisRef.askSecrets("Turn two-step sign-in off", "Your password, to turn it off.", "Turn off", []string{"Your password"}, func(secrets []string) {
			thisRef.background(func(ctx context.Context) error {
				err := thisRef.client.StopTwoStep(ctx, secrets[0])
				thisRef.post(thisRef.refreshSettings)
				return err
			}, "Two-step sign-in stays on", "Two-step sign-in is off.")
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
// text, and takes a code of it; then the recovery codes, once.
func (thisRef *GUI) confirmTwoStep(key chatapi.TwoStepKey) {
	body := widgets.NewColumn().WithGap(10)
	body.Add(muted("1. Scan the code with an authenticator app, or type in the key."))
	if code, err := qrcode.Encode(key.URI, qrcode.Medium); err == nil {
		picture := widgets.NewPicture(paint2d.NewImageFromNRGBA(code.Image(4)))
		picture.SetAccessibleName("The key as a QR code")
		body.Add(picture)
	}
	secret := widgets.NewLabel(key.Secret)
	secret.Mono = true
	body.Add(secret)
	body.Add(muted("2. Type the code the app shows."))
	code := widgets.NewTextField("", "123456", nil)
	code.SetAccessibleName("Code")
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
				thisRef.refreshSettings()
				text := widgets.NewLabel(strings.Join(recovery, "\n"))
				text.Mono = true
				ok := widgets.NewButton("I saved them", thisRef.close)
				ok.Primary = true
				thisRef.dialog("3. Your recovery codes", widgets.NewWidthBox(380, widgets.NewColumn(
					muted("Two-step sign-in is on. Each code is good once, in place of a code from the app. They are shown only now: keep them somewhere safe."),
					text).WithGap(10)), ok, ok)
			})
		}()
	}
	code.OnSubmit = func(string) { confirm() }
	on := widgets.NewButton("Turn on", confirm)
	on.Primary = true
	thisRef.dialog("Turn two-step sign-in on", widgets.NewWidthBox(380, body), code, widgets.NewButton("Cancel", thisRef.close), on)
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
			thisRef.told("Linked: " + provider + " signs you in.")
			thisRef.refreshSettings()
		})
	}()
}

func (thisRef *GUI) confirmSignOut() {
	text := muted("Its token is revoked and what it keeps of the org is emptied; you sign in again here to come back.")
	ok := widgets.NewButton("Sign out", func() {
		thisRef.settingsOpen = false
		thisRef.close()
		thisRef.close()
		thisRef.background(func(ctx context.Context) error { return thisRef.client.SignOut(ctx) }, "Not signed out", "Signed out.")
	})
	ok.Primary = true    // the action keeps its accent (the owner, 2026-11-20)
	ok.SetDefault(false) // not the default:
	cancel := widgets.NewButton("Cancel", thisRef.close)
	cancel.SetDefault(true) // Cancel is, as every confirm's (R211)
	thisRef.dialog("Sign this device out?", widgets.NewWidthBox(380, text), cancel, cancel, ok)
}
