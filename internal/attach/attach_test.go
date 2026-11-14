package attach

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
)

// downloads is a client whose every file holds its ID.
type downloads struct{ clientapi.Client }

func (downloads) Download(_ context.Context, fileID string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(fileID)), nil
}

// TestSaveNamesACopy: a file saved where its name is taken is given the
// suite's numbered name (goframework vfs.AutoName): report-01.txt, an
// archive's compound extension whole; nothing is written over.
func TestSaveNamesACopy(t *testing.T) {
	folder := t.TempDir()
	for _, each := range []struct{ id, name, want string }{
		{"one", "report.txt", "report.txt"},
		{"two", "report.txt", "report-01.txt"},
		{"three", "report.txt", "report-02.txt"},
		{"four", "site.tar.gz", "site.tar.gz"},
		{"five", "site.tar.gz", "site-01.tar.gz"},
	} {
		path, err := Save(context.Background(), downloads{}, chatapi.File{ID: each.id, Name: each.name}, folder)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(path) != each.want {
			t.Errorf("%s saved as %s, want %s", each.id, filepath.Base(path), each.want)
		}
		if got, _ := os.ReadFile(path); string(got) != each.id {
			t.Errorf("%s holds %q", path, got)
		}
	}
}
