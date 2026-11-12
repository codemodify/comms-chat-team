package gui

import (
	"testing"

	"goframework.io/desktop-ui-widgets/uitest"
	"goframework.io/desktop-ui/platform"
	paint2d "goframework.io/graphics-paint2d"
)

// The window before the org: a step painted; a failure painted, its Retry
// reached by Tab and pressed by Return (goframework R114).
func TestStartup(t *testing.T) {
	uitest.Mount(Startup("Starting comms-chat-teamd…"), paint2d.XYWH(0, 0, 900, 520)).Paint()
	retried := 0
	session := uitest.Mount(StartupFailed("comms-chat-teamd not found next to this program or on PATH", func() { retried++ }), paint2d.XYWH(0, 0, 900, 520))
	session.Paint()
	session.Tab(true)
	session.Key(platform.KeyReturn)
	if retried != 1 {
		t.Fatalf("retried %d times", retried)
	}
}
