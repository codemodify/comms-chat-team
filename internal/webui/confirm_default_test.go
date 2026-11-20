package webui

import (
	"regexp"
	"strings"
	"testing"
)

// TestConfirmsDefaultToCancel (R211, the owner 2026-11-20): the page's
// questions before something is lost or can't be taken back put the focus
// on Cancel as they open (Enter there does nothing) while the action keeps
// its accent (the owner's answer, 2026-11-20); none is the browser's own
// confirm(), whose OK has the focus. Removing a passkey and an admin's Sign
// out of someone's device ask too. Sign this device out's dialog focuses
// its Cancel, Sign out accented. The page itself runs in the VM's browser
// (e2e/smoke/vm.py checks the focus on Cancel).
func TestConfirmsDefaultToCancel(t *testing.T) {
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`\("button",\{class:"action","data-default":"",onclick:\(\)=>\{\w+\(!1\),\w+\(\)\}\},"Cancel"\),\w+\("button",\{class:"action primary",onclick`).MatchString(script) ||
		!strings.Contains(script, `querySelector("button[data-default]")?.focus()`) {
		t.Error("the page's confirm does not focus Cancel with the action accented")
	}
	for _, native := range []string{"confirm(`Deactivate", "confirm(\"Remove the bridge", "confirm(`Delete "} {
		if strings.Contains(script, native) {
			t.Errorf("the page asks with the browser's confirm(): %s…", native)
		}
	}
	for _, asked := range []string{"Deactivate @", "Remove the bridge?", "Its channels move to the top level; nothing else changes.", "Remove the passkey ", "It signs you in no more."} {
		if !strings.Contains(script, asked) {
			t.Errorf("the page does not ask %q", asked)
		}
	}
	if !regexp.MustCompile(`\{label:"Cancel",run:\(\)=>\w+\(!1\)\},\{label:"Sign out",primary:!0,run:`).MatchString(script) ||
		!strings.Contains(script, `.buttons button:first-child")?.focus()`) {
		t.Error("Sign this device out: Cancel not focused, or Sign out not accented")
	}
}
