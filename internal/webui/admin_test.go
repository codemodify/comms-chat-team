package webui

import (
	"strings"
	"testing"
)

// TestThePageHasAdmin: the embedded page has Admin (its sections, the
// grant's question, the code shown once, the channel's name typed back, the
// bridge editor, the agent's claude line) and the sign-in's I have an
// invite; its styles are in index.html. The page itself runs in the VM's
// browser (e2e/smoke/vm.py).
func TestThePageHasAdmin(t *testing.T) {
	index, err := fsReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".admin-nav", ".bridge-card", ".admin-row"} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html has no %s", want)
		}
	}
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Back to chat", "Confirm it's you", "Invite code", "Type the channel's name to confirm", "New bridge", "Authorize in the browser",
		"claude mcp add --transport http chat", "I have an invite", "Make my account", "Reauthenticate", "CreateInvite", "AddBridge", "DeleteChannel", "RunImport"} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js has no %q", want)
		}
	}
}
