package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// TestDoNotDisturb: on until a time, quiet until then; a past end refused;
// off again with the default levels kept apart.
func TestDoNotDisturb(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if err := o.core.SetDoNotDisturb(ctx, o.owner, chatapi.DoNotDisturb{On: true, Until: o.clock.Add(-time.Minute)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("an end past: %v", err)
	}
	until := o.clock.Add(time.Hour)
	if err := o.core.SetDoNotDisturb(ctx, o.owner, chatapi.DoNotDisturb{On: true, Until: until}); err != nil {
		t.Fatal(err)
	}
	prefs, err := o.core.Prefs(ctx, o.owner.UserID)
	if err != nil || !prefs.DoNotDisturb.On || !prefs.DoNotDisturb.Until.Equal(until) || !prefs.Quiet(*o.clock) || prefs.Quiet(until) {
		t.Fatalf("the preferences: %+v, %v", prefs, err)
	}
	if quiet, err := o.core.Quiet(ctx, *o.clock); err != nil || !quiet[o.owner.UserID] || len(quiet) != 1 {
		t.Fatalf("quiet now: %v, %v", quiet, err)
	}
	if quiet, err := o.core.Quiet(ctx, until.Add(time.Second)); err != nil || len(quiet) != 0 {
		t.Fatalf("quiet after its end: %v, %v", quiet, err)
	}
	if err := o.core.SetDoNotDisturb(ctx, o.owner, chatapi.DoNotDisturb{}); err != nil {
		t.Fatal(err)
	}
	if prefs, _ := o.core.Prefs(ctx, o.owner.UserID); prefs.DoNotDisturb.On {
		t.Fatalf("still on: %+v", prefs)
	}
}

// TestNotifyLevels: a level is the user's own, for a channel they see;
// the default clears it.
func TestNotifyLevels(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	private, err := o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "secret", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.core.SetNotify(ctx, o.member, chatapi.ChannelNotify{ChannelID: private.ID, Level: chatapi.NotifyAll}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("a channel not seen: %v", err)
	}
	if err := o.core.SetNotify(ctx, o.owner, chatapi.ChannelNotify{ChannelID: private.ID, Level: chatapi.NotifyAll}); err != nil {
		t.Fatal(err)
	}
	if prefs, _ := o.core.Prefs(ctx, o.owner.UserID); prefs.Level(private.ID) != chatapi.NotifyAll {
		t.Fatalf("the owner's: %+v", prefs)
	}
	if prefs, _ := o.core.Prefs(ctx, o.member.UserID); len(prefs.Notify) != 0 {
		t.Fatalf("the member's: %+v", prefs)
	}
	if err := o.core.SetNotify(ctx, o.owner, chatapi.ChannelNotify{ChannelID: private.ID}); err != nil {
		t.Fatal(err)
	}
	if prefs, _ := o.core.Prefs(ctx, o.owner.UserID); len(prefs.Notify) != 0 {
		t.Fatalf("the default kept a row: %+v", prefs)
	}
}
