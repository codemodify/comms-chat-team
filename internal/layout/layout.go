// Package layout moves what an earlier version kept elsewhere to where
// comms-chat-team keeps it now (the suite's one layout, the owner's,
// 2026-11-26), once each.
package layout

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// MoveOnce moves the file at old to new, once (the suite's one layout,
// the owner's, 2026-11-26): only when old is there and new is not. It
// never writes over a file (vfs.Exclusive), and the file keeps its mode
// (renamed, or across file systems copied with it, then removed). It
// returns the line to log, "" when nothing moved.
func MoveOnce(old, new string) (string, error) {
	if _, err := os.Lstat(new); err == nil {
		return "", nil
	}
	if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	from, err := disk.Open(filepath.Dir(old))
	if err != nil {
		return "", err
	}
	defer from.Close()
	to, err := disk.Create(filepath.Dir(new), 0o700)
	if err != nil {
		return "", err
	}
	defer to.Close()
	err = vfs.MoveFile(context.Background(), from, filepath.Base(old), to, filepath.Base(new), vfs.Exclusive())
	if errors.Is(err, vfs.ErrExist) {
		return "", nil // one appeared meanwhile: it stays, and the old one too
	}
	if err != nil {
		return "", err
	}
	return "moved " + old + " to " + new, nil
}

// Move is MoveOnce for a program that has no log of its own (a UI before
// its screen is up): the move, or why it failed, a line on the standard
// error.
func Move(old, new string) {
	line, err := MoveOnce(old, new)
	if err != nil {
		line = "not moved " + old + ": " + err.Error()
	}
	if line != "" {
		fmt.Fprintln(os.Stderr, "comms-chat-team:", line)
	}
}
