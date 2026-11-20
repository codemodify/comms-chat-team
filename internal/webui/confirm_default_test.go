package webui

import (
	"regexp"
	"strings"
	"testing"
)

// TestConfirmsDefaultToCancel (R211, the owner 2026-11-20): the page's
// questions before something is lost or can't be taken back draw Cancel as
// the default (its primary look, where the popover puts the focus as it
// opens) and the action beside it plain; none is the browser's own
// confirm(), whose OK has the focus (Deactivate, Delete a group, Remove the
// bridge ask beside their button as the rest do). Sign this device out's
// dialog focuses its Cancel. The page itself runs in the VM's browser
// (e2e/smoke/vm.py checks the focus on Cancel).
func TestConfirmsDefaultToCancel(t *testing.T) {
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`class:"action primary",onclick:\(\)=>\{\w+\(!1\),\w+\(\)\}\},"Cancel"\),\w+\("button",\{class:"action",onclick`).MatchString(script) {
		t.Error("the page's confirm does not draw Cancel as its default, the action plain")
	}
	for _, native := range []string{"confirm(`Deactivate", "confirm(\"Remove the bridge", "confirm(`Delete "} {
		if strings.Contains(script, native) {
			t.Errorf("the page asks with the browser's confirm(): %s…", native)
		}
	}
	for _, asked := range []string{"Deactivate @", "Remove the bridge?", "Its channels move to the top level; nothing else changes."} {
		if !strings.Contains(script, asked) {
			t.Errorf("the page does not ask %q", asked)
		}
	}
	if !regexp.MustCompile(`\{label:"Cancel",primary:!0,run:\(\)=>\w+\(!1\)\},\{label:"Sign out",run:`).MatchString(script) {
		t.Error("Sign this device out's Cancel is not the default")
	}
}
