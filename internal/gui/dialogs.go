package gui

import (
	"strings"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
)

// dialog shows a modal card: its body (fields, a list) above its buttons,
// as desktop-ui lays a dialog out, as wide as the body, focus on first.
func (thisRef *GUI) dialog(title string, body widget.Component, first widget.Component, actions ...widget.Component) {
	content := widgets.DialogContent(body, actions...)
	if scroll := widgets.DialogScroll(content); scroll != nil {
		scroll.ShrinkWidth = true // as wide as the body asks (its WidthBox), not 0.8 of the window
	}
	card := widgets.NewPanel(title, content)
	card.Window, card.Raised = true, true
	card.OnClose = func() { widget.DismissOverlay(thisRef.root) }
	overlay := widgets.NewOverlay(card)
	overlay.Modal = true
	overlay.InitialFocus = first
	widget.ShowOverlay(thisRef.root, overlay)
}

// close takes the dialog on top down.
func (thisRef *GUI) close() { widget.DismissOverlay(thisRef.root) }

// ask asks for a line of text in a dialog, and gives it to then.
func (thisRef *GUI) ask(title, question, action string, then func(string)) {
	field := widgets.NewTextField("", "", nil)
	field.SetAccessibleName(title)
	done := func() {
		text := strings.TrimSpace(field.Text)
		thisRef.close()
		if text != "" {
			then(text)
		}
	}
	field.OnSubmit = func(string) { done() }
	label := widgets.NewLabel(question)
	label.Wrap = true
	ok := widgets.NewButton(action, done)
	ok.Primary = true
	thisRef.dialog(title, widgets.NewWidthBox(420, widgets.NewColumn(label, field).WithGap(10)), field, widgets.NewButton("Cancel", thisRef.close), ok)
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
	ok := widgets.NewButton(action, done)
	ok.Primary = true
	thisRef.dialog(title, widgets.NewWidthBox(400, body), fields[0], widgets.NewButton("Cancel", func() {
		for _, field := range fields {
			field.Wipe()
		}
		thisRef.close()
	}), ok)
}
