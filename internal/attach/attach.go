// Package attach is what the terminal and desktop UIs do with files:
// upload one from a path, save one into the downloads folder, name one.
package attach

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"goframework.io/vfs"
	fmtx "goframework.io/xtend-fmt"
	"goframework.io/xtend-user/userdirs"
)

// Upload uploads the file at a path (~ is the home folder) to a channel.
func Upload(ctx context.Context, client clientapi.Client, channelID, path string) (chatapi.File, error) {
	path = expand(strings.TrimSpace(path))
	file, err := os.Open(path)
	if err != nil {
		return chatapi.File{}, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return chatapi.File{}, err
	} else if info.IsDir() {
		return chatapi.File{}, fmt.Errorf("%s is a folder", path)
	}
	return client.Upload(ctx, chatapi.NewFile{ChannelID: channelID, Name: filepath.Base(path)}, file)
}

// Save downloads a file into a folder, under its name or, when that is
// taken, its name numbered (goframework vfs.AutoName, the suite's:
// report-01.txt); it returns the path written.
func Save(ctx context.Context, client clientapi.Client, file chatapi.File, folder string) (string, error) {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	reader, err := client.Download(ctx, file.ID)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	base := filepath.Base(file.Name)
	for n := 0; ; n++ {
		name := base
		if n > 0 {
			name = vfs.AutoName(base, false, n) // the suite's: report-01.txt
		}
		path := filepath.Join(folder, name)
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, reader); err != nil {
			out.Close()
			os.Remove(path)
			return "", err
		}
		return path, out.Close()
	}
}

// EnvDownloads moves the folder files are saved into (tests, a second
// installation), as comms-chat-lan's COMMS_CHAT_LAN_DOWNLOADS does.
const EnvDownloads = "COMMS_CHAT_TEAM_DOWNLOADS"

// Downloads is the folder files are saved into: $COMMS_CHAT_TEAM_DOWNLOADS,
// else the user's Downloads folder as the system names it (goframework's
// xtend-user/userdirs: xdg-user-dirs' in the user's language, Windows'
// Known Folder, macOS' ~/Downloads), as comms-chat-lan's; ~/Downloads
// where it names none.
func Downloads() string {
	if folder := os.Getenv(EnvDownloads); folder != "" {
		return folder
	}
	if folders, err := userdirs.Read(); err == nil && folders.Downloads != "" {
		return folders.Downloads
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

// Label is how a file is shown: "📎 plan.pdf (1.2 MB)".
func Label(file chatapi.File) string {
	return "📎 " + file.Name + " (" + fmtx.Size(file.Size, fmtx.SI) + ")"
}

func expand(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	return path
}
