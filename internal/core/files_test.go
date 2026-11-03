package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	disk "goframework.io/vfs-source-disk"
)

func TestFiles(t *testing.T) {
	clock := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	blobs, err := disk.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	c, err := Open(":memory:", Options{Now: func() time.Time { return clock }, Blobs: blobs, MaxFile: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	_, ownerToken, _ := c.Init(ctx, "Acme", NewUser{Handle: "ana"}, "")
	_, memberToken, _ := c.AddUser(ctx, NewUser{Handle: "bob"}, "")
	_, guestToken, _ := c.AddUser(ctx, NewUser{Handle: "cy", Role: chatapi.RoleGuest}, "")
	ana, _ := c.Authenticate(ctx, ownerToken)
	bob, _ := c.Authenticate(ctx, memberToken)
	cy, _ := c.Authenticate(ctx, guestToken)
	general := must[chatapi.Channel](t)(c.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "general"}))
	must[struct{}](t)(struct{}{}, c.JoinChannel(ctx, bob, general.ID))

	plan := "Q4 plan: ship v2\n"
	file := must[chatapi.File](t)(c.Upload(ctx, ana, chatapi.NewFile{ChannelID: general.ID, Name: "../../etc/plan.txt"}, strings.NewReader(plan)))
	if file.Name != "plan.txt" || file.Size != int64(len(plan)) || file.ContentType != "text/plain; charset=utf-8" || len(file.SHA256) != 64 {
		t.Fatalf("the file: %+v", file)
	}
	// The same bytes again: one blob.
	again := must[chatapi.File](t)(c.Upload(ctx, ana, chatapi.NewFile{ChannelID: general.ID, Name: "copy.txt"}, strings.NewReader(plan)))
	if again.SHA256 != file.SHA256 || again.ID == file.ID {
		t.Fatalf("the copy: %+v", again)
	}
	// Too large.
	if _, err := c.Upload(ctx, ana, chatapi.NewFile{ChannelID: general.ID, Name: "big.bin"}, bytes.NewReader(make([]byte, 1<<20+1))); !errors.Is(err, chatapi.ErrTooLarge) {
		t.Fatalf("a file over the limit: %v", err)
	}
	// Not a member: no upload.
	if _, err := c.Upload(ctx, cy, chatapi.NewFile{ChannelID: general.ID, Name: "x.txt"}, strings.NewReader("x")); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a non-member uploading: %v", err)
	}
	// Before it is attached, only its uploader reads it.
	if _, _, err := c.Download(ctx, bob, file.ID); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("bob reading a file not attached: %v", err)
	}
	// Attached: in the message, in history, readable by the channel.
	message := must[chatapi.Message](t)(c.Send(ctx, ana, chatapi.Outgoing{ChannelID: general.ID, Files: []string{file.ID}, ClientMsgID: "f1"}))
	if len(message.Files) != 1 || message.Files[0].Name != "plan.txt" {
		t.Fatalf("the message's files: %+v", message.Files)
	}
	page := must[chatapi.HistoryPage](t)(c.History(ctx, bob, chatapi.HistoryQuery{ChannelID: general.ID}))
	if len(page.Messages[0].Files) != 1 {
		t.Fatalf("history's files: %+v", page.Messages[0])
	}
	_, reader, err := c.Download(ctx, bob, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(reader)
	reader.Close()
	if string(data) != plan {
		t.Fatalf("bob read %q", data)
	}
	if _, _, err := c.Download(ctx, cy, file.ID); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("a guest outside the channel reading: %v", err)
	}
	// Someone else's file cannot be attached.
	if _, err := c.Send(ctx, bob, chatapi.Outgoing{ChannelID: general.ID, Files: []string{again.ID}, ClientMsgID: "f2"}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("attaching ana's file as bob: %v", err)
	}
}
