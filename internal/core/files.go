package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/vfs"
	randomx "goframework.io/xtend-random"
)

// DefaultMaxFile is the largest file Upload takes when the options set none.
const DefaultMaxFile = 50 << 20

// Upload keeps a file for a channel the actor is a member of: its bytes
// streamed into the blob store under their SHA-256 (the same bytes kept
// once), its name, type and size in the database.
func (thisRef *Core) Upload(ctx context.Context, actor Actor, file chatapi.NewFile, data io.Reader) (chatapi.File, error) {
	if thisRef.blobs == nil {
		return chatapi.File{}, fmt.Errorf("%w: this server keeps no files", chatapi.ErrForbidden)
	}
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(file.Name), "\\", "/"))
	if name == "" || name == "." || name == "/" || utf8.RuneCountInString(name) > 255 {
		return chatapi.File{}, invalid("a file needs a name of up to 255 characters")
	}
	if err := thisRef.view(ctx, func(t *sql.Tx) error {
		if member, err := isMember(ctx, t, file.ChannelID, actor.UserID); err != nil {
			return err
		} else if !member {
			return forbidden("only the channel's members may upload to it")
		}
		return nil
	}); err != nil {
		return chatapi.File{}, err
	}
	contentType := file.ContentType
	if contentType == "" {
		contentType = mime.TypeByExtension(path.Ext(name))
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Stream to a file of its own, hashing and counting, then move it to
	// its hash's place.
	if err := vfs.MkdirAll(ctx, thisRef.blobs, "uploading"); err != nil {
		return chatapi.File{}, err
	}
	temporary := "uploading/" + randomx.Token(96)
	writer, err := thisRef.blobs.Create(ctx, temporary)
	if err != nil {
		return chatapi.File{}, err
	}
	hash := sha256.New()
	limited := &io.LimitedReader{R: data, N: thisRef.maxFile + 1}
	size, err := io.Copy(io.MultiWriter(writer, hash), limited)
	if err == nil && size > thisRef.maxFile {
		err = fmt.Errorf("%w: %s is over %d MiB", chatapi.ErrTooLarge, name, thisRef.maxFile>>20)
	}
	if err != nil {
		writer.Abort()
		return chatapi.File{}, err
	}
	if err := writer.Close(); err != nil {
		return chatapi.File{}, err
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	blob := blobName(sum)
	if _, err := thisRef.blobs.Stat(ctx, blob); err == nil {
		thisRef.blobs.Remove(ctx, temporary) // kept already
	} else {
		if err := vfs.MkdirAll(ctx, thisRef.blobs, path.Dir(blob)); err != nil {
			return chatapi.File{}, err
		}
		if err := thisRef.blobs.Rename(ctx, temporary, blob); err != nil {
			return chatapi.File{}, err
		}
	}
	kept := chatapi.File{ID: newID(), Name: name, ContentType: contentType, Size: size, SHA256: sum, UploaderID: actor.UserID}
	err = thisRef.update(ctx, func(t *tx) error {
		kept.Created = t.now
		_, err := t.ExecContext(ctx, `INSERT INTO files (id, sha256, name, content_type, size, uploader_id, channel_id, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			kept.ID, kept.SHA256, kept.Name, kept.ContentType, kept.Size, kept.UploaderID, file.ChannelID, millis(t.now))
		return err
	})
	return kept, err
}

// blobName is where a blob is kept: blobs/ab/cd/abcd….
func blobName(sum string) string { return "blobs/" + sum[:2] + "/" + sum[2:4] + "/" + sum }

// Download opens a file the actor may see: attached to a message of a
// channel they see, or uploaded by them.
func (thisRef *Core) Download(ctx context.Context, actor Actor, fileID string) (chatapi.File, io.ReadCloser, error) {
	if thisRef.blobs == nil {
		return chatapi.File{}, nil, notFound(sql.ErrNoRows, "file")
	}
	var file chatapi.File
	err := thisRef.view(ctx, func(t *sql.Tx) error {
		var created int64
		if err := t.QueryRowContext(ctx, `SELECT id, name, content_type, size, sha256, uploader_id, created FROM files WHERE id = ?`, fileID).
			Scan(&file.ID, &file.Name, &file.ContentType, &file.Size, &file.SHA256, &file.UploaderID, &created); err != nil {
			return notFound(err, "file")
		}
		file.Created = fromMillis(created)
		if file.UploaderID == actor.UserID {
			return nil
		}
		rows, err := t.QueryContext(ctx, `SELECT DISTINCT m.channel_id FROM message_files f JOIN messages m ON m.id = f.message_id WHERE f.file_id = ? AND m.deleted = 0`, fileID)
		if err != nil {
			return err
		}
		var channels []string
		for rows.Next() {
			var id string
			rows.Scan(&id)
			channels = append(channels, id)
		}
		rows.Close()
		for _, id := range channels {
			if err := mustSee(ctx, t, actor, id); err == nil {
				return nil
			}
		}
		return notFound(sql.ErrNoRows, "file")
	})
	if err != nil {
		return file, nil, err
	}
	reader, err := thisRef.blobs.Open(ctx, blobName(file.SHA256))
	return file, reader, err
}

// attachFiles attaches files to a message being posted: each one the
// actor uploaded to its channel.
func (thisRef *tx) attachFiles(ctx context.Context, actor Actor, message *chatapi.Message, fileIDs []string) error {
	for position, id := range fileIDs {
		var file chatapi.File
		var channelID string
		var created int64
		err := thisRef.QueryRowContext(ctx, `SELECT id, name, content_type, size, sha256, uploader_id, channel_id, created FROM files WHERE id = ?`, id).
			Scan(&file.ID, &file.Name, &file.ContentType, &file.Size, &file.SHA256, &file.UploaderID, &channelID, &created)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (file.UploaderID != actor.UserID || channelID != message.ChannelID) {
			return notFound(sql.ErrNoRows, "file "+id+" uploaded to this channel")
		}
		if err != nil {
			return err
		}
		file.Created = fromMillis(created)
		if _, err := thisRef.ExecContext(ctx, `INSERT OR IGNORE INTO message_files (message_id, file_id, position) VALUES (?, ?, ?)`, message.ID, id, position); err != nil {
			return err
		}
		message.Files = append(message.Files, file)
	}
	return nil
}

// withFiles fills the messages' files.
func withFiles(ctx context.Context, q querier, messages []*chatapi.Message) error {
	if len(messages) == 0 {
		return nil
	}
	byID := map[string]*chatapi.Message{}
	args := make([]any, 0, len(messages))
	for _, m := range messages {
		byID[m.ID] = m
		m.Files = nil
		args = append(args, m.ID)
	}
	rows, err := q.QueryContext(ctx, `
SELECT mf.message_id, f.id, f.name, f.content_type, f.size, f.sha256, f.uploader_id, f.created
FROM message_files mf JOIN files f ON f.id = mf.file_id
WHERE mf.message_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`)
ORDER BY mf.message_id, mf.position`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var messageID string
		var file chatapi.File
		var created int64
		if err := rows.Scan(&messageID, &file.ID, &file.Name, &file.ContentType, &file.Size, &file.SHA256, &file.UploaderID, &created); err != nil {
			return err
		}
		file.Created = fromMillis(created)
		byID[messageID].Files = append(byID[messageID].Files, file)
	}
	return rows.Err()
}
