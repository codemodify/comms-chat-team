package startd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"goframework.io/app-plugin/client/ensure"
)

// The user's folders in the test's own, PATH empty and a settings file
// given (so no user service is asked): nothing to start, and the sentence
// a UI shows; an address the settings do not listen at is not started
// (goframework R114). No daemon is started here, nor the user's service
// manager asked.
func TestEnsure(t *testing.T) {
	root := t.TempDir()
	short, err := os.MkdirTemp("", "cct")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(short)
	for variable, folder := range map[string]string{"HOME": root, "XDG_CONFIG_HOME": filepath.Join(root, "c"),
		"XDG_DATA_HOME": filepath.Join(root, "d"), "XDG_STATE_HOME": filepath.Join(root, "s"),
		"XDG_CACHE_HOME": filepath.Join(root, "k"), "XDG_RUNTIME_DIR": short, "PATH": filepath.Join(root, "bin")} {
		t.Setenv(variable, folder)
	}
	settings := filepath.Join(root, "settings.json")
	if err := os.WriteFile(settings, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := clientconf.Load(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := Ensure(context.Background(), loaded, settings, "unix:///elsewhere.sock", nil); err != nil {
		t.Fatalf("an address of someone else's: %v", err)
	}
	told := false
	err = Ensure(context.Background(), loaded, settings, loaded.DaemonAddress(), func() { told = true })
	if !errors.Is(err, ensure.ErrNotFound) || err.Error() != "comms-chat-teamd not found next to this program or on PATH" || told {
		t.Fatalf("%v (told %v)", err, told)
	}
}
