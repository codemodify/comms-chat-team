package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
	"goframework.io/vfs"
	vfstar "goframework.io/vfs-source-archive-tar"
	vfszip "goframework.io/vfs-source-archive-zip"
)

// Imports from a client (the owners only): the export is uploaded over
// the connection into the blob store's imports folder, never named by a
// path on the server's disk; a preview tells what importing it would
// bring; the import runs from the upload, which is then deleted. An upload
// not run is kept until it expires (and deleted at the server's next
// start, or the next import, after that).

// DefaultMaxImport is the largest export Import takes when the options set
// none.
const DefaultMaxImport = 4 << 30

// importFor is how long an upload waits to be run.
const importFor = time.Hour

// upload is an export uploaded: who for, of what chat, where in the blob
// store.
type upload struct {
	userID string
	kind   chatapi.ImportKind
	name   string // the export's file name
	place  string // its folder in the blob store
	size   int64
}

// Imported is what an import did.
type Imported = chatapi.Imported

// exportName is an export's file name, checked: a zip for Slack, a zip or
// a .jsonl for Mattermost, a .tar.gz (or .tgz) for Zulip.
func exportName(kind chatapi.ImportKind, name string) (string, error) {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if name == "" || name == "." || name == "/" || utf8.RuneCountInString(name) > 255 {
		return "", invalid("an export needs its file's name")
	}
	lower := strings.ToLower(name)
	ok := false
	switch kind {
	case chatapi.ImportSlack:
		ok = strings.HasSuffix(lower, ".zip")
	case chatapi.ImportMattermost:
		ok = strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".jsonl")
	case chatapi.ImportZulip:
		ok = strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar")
	default:
		return "", invalid("no import from %q (slack, mattermost or zulip)", kind)
	}
	if !ok {
		return "", invalid("a %s export is %s", kind, map[chatapi.ImportKind]string{chatapi.ImportSlack: "a .zip",
			chatapi.ImportMattermost: "a .zip or a .jsonl", chatapi.ImportZulip: "a .tar.gz"}[kind])
	}
	return name, nil
}

// Import keeps an export uploaded and returns a preview of it; the owners
// only, with start.Reauth.
func (thisRef *Core) Import(ctx context.Context, actor Actor, start chatapi.ImportStart, data io.Reader) (chatapi.ImportPreview, error) {
	if thisRef.blobs == nil {
		return chatapi.ImportPreview{}, fmt.Errorf("%w: this server keeps no files", chatapi.ErrForbidden)
	}
	if err := mustBeOwner(ctx, thisRef.db, actor); err != nil {
		return chatapi.ImportPreview{}, err
	}
	if err := thisRef.mustReauth(actor, start.Reauth); err != nil {
		return chatapi.ImportPreview{}, err
	}
	name, err := exportName(start.Kind, start.Name)
	if err != nil {
		return chatapi.ImportPreview{}, err
	}
	thisRef.dropExpiredImports(ctx)
	kept := upload{userID: actor.UserID, kind: start.Kind, name: name, place: "imports/" + newID()}
	if err := vfs.MkdirAll(ctx, thisRef.blobs, kept.place); err != nil {
		return chatapi.ImportPreview{}, err
	}
	writer, err := thisRef.blobs.Create(ctx, kept.place+"/"+name)
	if err != nil {
		return chatapi.ImportPreview{}, err
	}
	limited := &io.LimitedReader{R: data, N: thisRef.maxImport + 1}
	kept.size, err = io.Copy(writer, limited)
	if err == nil && kept.size > thisRef.maxImport {
		err = fmt.Errorf("%w: the export is over %d MiB", chatapi.ErrTooLarge, thisRef.maxImport>>20)
	}
	if err != nil {
		writer.Abort()
		vfs.RemoveAll(ctx, thisRef.blobs, kept.place)
		return chatapi.ImportPreview{}, err
	}
	if err := writer.Close(); err != nil {
		vfs.RemoveAll(ctx, thisRef.blobs, kept.place)
		return chatapi.ImportPreview{}, err
	}
	preview, err := thisRef.previewExport(ctx, kept)
	if err != nil {
		vfs.RemoveAll(ctx, thisRef.blobs, kept.place)
		return preview, err
	}
	preview.ID = strings.TrimPrefix(kept.place, "imports/")
	preview.Expires = time.Now().Add(importFor)
	if err := thisRef.imports.put(preview.ID, kept, preview.Expires); err != nil {
		vfs.RemoveAll(ctx, thisRef.blobs, kept.place)
		return preview, err
	}
	return preview, nil
}

// RunImport imports an upload, by its preview's ID, and deletes it; the
// owners only, with run.Reauth.
func (thisRef *Core) RunImport(ctx context.Context, actor Actor, run chatapi.ImportRun) (Imported, error) {
	if err := mustBeOwner(ctx, thisRef.db, actor); err != nil {
		return Imported{}, err
	}
	if err := thisRef.mustReauth(actor, run.Reauth); err != nil {
		return Imported{}, err
	}
	kept, ok := thisRef.imports.take(run.ID)
	if !ok || kept.userID != actor.UserID {
		return Imported{}, fmt.Errorf("%w: no export uploaded as %q, or it expired: upload it again", chatapi.ErrNotFound, run.ID)
	}
	defer vfs.RemoveAll(context.WithoutCancel(ctx), thisRef.blobs, kept.place)
	return thisRef.ImportFrom(ctx, actor, kept.kind, thisRef.blobs, kept.place+"/"+kept.name)
}

// dropExpiredImports deletes the uploads in the imports folder that no
// preview names any more (expired, or from before a restart).
func (thisRef *Core) dropExpiredImports(ctx context.Context) {
	entries, err := vfs.ReadDir(ctx, thisRef.blobs, "imports")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if _, ok := thisRef.imports.peek(entry.Name); !ok {
			vfs.RemoveAll(ctx, thisRef.blobs, "imports/"+entry.Name)
		}
	}
}

// ImportFrom imports the export at name in fsys (its zip, .tar.gz or
// .jsonl) as kind says; admins only (the server's command line, and
// RunImport's owners).
func (thisRef *Core) ImportFrom(ctx context.Context, actor Actor, kind chatapi.ImportKind, fsys vfs.FS, name string) (Imported, error) {
	switch kind {
	case chatapi.ImportSlack:
		archive, err := vfszip.Open(ctx, fsys, name)
		if err != nil {
			return Imported{}, invalid("the export: %v", err)
		}
		defer archive.Close()
		return thisRef.ImportSlack(ctx, actor, archive)
	case chatapi.ImportMattermost:
		export, files, done, err := openMattermost(ctx, fsys, name)
		if err != nil {
			return Imported{}, err
		}
		defer done()
		return thisRef.ImportMattermost(ctx, actor, export, files)
	case chatapi.ImportZulip:
		archive, err := vfstar.Open(ctx, fsys, name) // its compression told from its bytes
		if err != nil {
			return Imported{}, invalid("the export: %v", err)
		}
		defer archive.Close()
		return thisRef.ImportZulip(ctx, actor, archive)
	}
	return Imported{}, invalid("no import from %q", kind)
}

// openMattermost opens a Mattermost export: its .jsonl, and the files
// beside it (in mmctl's zip, or the folder of the .jsonl).
func openMattermost(ctx context.Context, fsys vfs.FS, name string) (io.Reader, vfs.FS, func(), error) {
	if !strings.EqualFold(path.Ext(name), ".zip") {
		export, err := fsys.Open(ctx, name)
		if err != nil {
			return nil, nil, nil, err
		}
		files, err := vfs.Sub(fsys, path.Dir(name))
		if err != nil {
			export.Close()
			return nil, nil, nil, err
		}
		return export, files, func() { export.Close() }, nil
	}
	archive, err := vfszip.Open(ctx, fsys, name)
	if err != nil {
		return nil, nil, nil, invalid("the export: %v", err)
	}
	entries, err := vfs.ReadDir(ctx, archive, ".")
	if err != nil {
		archive.Close()
		return nil, nil, nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name, ".jsonl") {
			export, err := archive.Open(ctx, entry.Name)
			if err != nil {
				archive.Close()
				return nil, nil, nil, err
			}
			return export, archive, func() { export.Close(); archive.Close() }, nil
		}
	}
	archive.Close()
	return nil, nil, nil, invalid("the zip holds no .jsonl: not a Mattermost export")
}

// previewExport reads an upload as its import would, counting, changing
// nothing.
func (thisRef *Core) previewExport(ctx context.Context, kept upload) (chatapi.ImportPreview, error) {
	preview := chatapi.ImportPreview{Kind: kept.kind, Name: kept.name, Size: kept.size}
	var handles, channels []string
	where := kept.place + "/" + kept.name
	switch kept.kind {
	case chatapi.ImportSlack:
		archive, err := vfszip.Open(ctx, thisRef.blobs, where)
		if err != nil {
			return preview, invalid("the export: %v", err)
		}
		defer archive.Close()
		if handles, channels, preview.Messages, err = previewSlack(ctx, archive); err != nil {
			return preview, err
		}
	case chatapi.ImportMattermost:
		export, _, done, err := openMattermost(ctx, thisRef.blobs, where)
		if err != nil {
			return preview, err
		}
		defer done()
		if handles, channels, preview.Messages, err = previewMattermost(export); err != nil {
			return preview, err
		}
	case chatapi.ImportZulip:
		archive, err := vfstar.Open(ctx, thisRef.blobs, where)
		if err != nil {
			return preview, invalid("the export: %v", err)
		}
		defer archive.Close()
		if handles, channels, preview.Messages, err = previewZulip(ctx, archive); err != nil {
			return preview, err
		}
	}
	preview.Users, preview.Channels = len(handles), len(channels)
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		for _, handle := range handles {
			if _, err := userByHandle(ctx, t, handle); errors.Is(err, chatapi.ErrNotFound) {
				preview.NewUsers++
			} else if err != nil {
				return err
			}
		}
		for _, name := range channels {
			var n int
			if err := t.QueryRowContext(ctx, `SELECT COUNT(*) FROM channels WHERE name = ?`, name).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				preview.NewChannels++
			}
		}
		return nil
	})
	return preview, err
}

// previewSlack counts a Slack export: its people's handles, its channels'
// names, its messages kept.
func previewSlack(ctx context.Context, export vfs.FS) ([]string, []string, int, error) {
	var users []slackUser
	if err := readSlackJSON(ctx, export, "users.json", &users); err != nil {
		return nil, nil, 0, invalid("not a Slack export: %v", err)
	}
	var channels, groups []slackChannel
	if err := readSlackJSON(ctx, export, "channels.json", &channels); err != nil {
		return nil, nil, 0, invalid("not a Slack export: %v", err)
	}
	if err := readSlackJSON(ctx, export, "groups.json", &groups); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, 0, invalid("the export: %v", err)
	}
	var handles, names []string
	for _, u := range users {
		handles = append(handles, handleOf(firstOf(u.Name, u.Profile.DisplayName, u.ID)))
	}
	messages := 0
	for _, sc := range append(channels, groups...) {
		names = append(names, sc.Name)
		entries, err := vfs.ReadDir(ctx, export, sc.Name)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || path.Ext(entry.Name) != ".json" {
				continue
			}
			var day []slackMessage
			if err := readSlackJSON(ctx, export, sc.Name+"/"+entry.Name, &day); err != nil {
				return nil, nil, 0, invalid("the export: %v", err)
			}
			for _, m := range day {
				if slackKept[m.Subtype] {
					messages++
				}
			}
		}
	}
	return handles, names, messages, nil
}

// previewMattermost counts a Mattermost export's .jsonl.
func previewMattermost(export io.Reader) ([]string, []string, int, error) {
	var handles, names []string
	teams := map[string]bool{}
	type channel struct{ team, name string }
	var found []channel
	messages := 0
	scanner := bufio.NewScanner(export)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for number := 1; scanner.Scan(); number++ {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var line mmLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return nil, nil, 0, fmt.Errorf("%w: line %d: %v", chatapi.ErrInvalid, number, err)
		}
		switch {
		case line.Team != nil:
			teams[line.Team.Name] = true
		case line.Channel != nil:
			found = append(found, channel{line.Channel.Team, line.Channel.Name})
		case line.User != nil:
			handles = append(handles, handleOf(line.User.Username))
		case line.Post != nil:
			messages += 1 + len(line.Post.Replies)
		case line.DirectPost != nil:
			messages += 1 + len(line.DirectPost.Replies)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, 0, err
	}
	for _, c := range found {
		if len(teams) > 1 {
			names = append(names, c.team+"-"+c.name)
		} else {
			names = append(names, c.name)
		}
	}
	return handles, names, messages, nil
}

// previewZulip counts a Zulip export.
func previewZulip(ctx context.Context, export vfs.FS) ([]string, []string, int, error) {
	root, err := zulipRoot(ctx, export)
	if err != nil {
		return nil, nil, 0, err
	}
	var realm zulipRealm
	if err := readJSON(ctx, export, path.Join(root, "realm.json"), &realm); err != nil {
		return nil, nil, 0, err
	}
	var handles, names []string
	for _, zu := range append(realm.Users, realm.MirrorDummy...) {
		local, _, _ := strings.Cut(firstOf(zu.DeliveryEmail, zu.Email), "@")
		handles = append(handles, handleOf(firstOf(local, zu.FullName)))
	}
	for _, s := range realm.Streams {
		names = append(names, s.Name)
	}
	entries, err := vfs.ReadDir(ctx, export, root)
	if err != nil {
		return nil, nil, 0, err
	}
	messages := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name, "messages-") && path.Ext(entry.Name) == ".json" {
			var page zulipMessages
			if err := readJSON(ctx, export, path.Join(root, entry.Name), &page); err != nil {
				return nil, nil, 0, err
			}
			messages += len(page.Messages)
		}
	}
	return handles, names, messages, nil
}
