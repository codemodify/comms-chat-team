package core

import (
	"fmt"

	"context"
	"encoding/json"
	"errors"
	"github.com/codemodify/comms-chat-team/chatapi"
	"strings"

	"goframework.io/app-spec/protocol"
	datasql "goframework.io/data-sql"
)

// KeptLog returns the org's events as goframework.io's log of kept events,
// for clienthost's ClientsConfig.Kept.Log: each event is read by those it
// is told to (a reader is a client's identity, "user/device"), and the
// events pruned are kept no longer. The core appends them in its own
// transactions (Append refuses), telling Options.Appended after each
// commit: give it the clients' Appended.
func (thisRef *Core) KeptLog() protocol.KeptLog { return keptLog{thisRef} }

type keptLog struct{ core *Core }

var errAppendedByCore = errors.New("core: the org's events are appended by its own changes")

func (keptLog) Append(context.Context, string, json.RawMessage) (uint64, error) {
	return 0, errAppendedByCore
}

func (thisRef keptLog) Newest(ctx context.Context) (protocol.Cursor, error) {
	var newest protocol.Cursor
	err := thisRef.core.view(ctx, func(t *datasql.Tx) error {
		id, err := lastEventID(ctx, t)
		if err != nil {
			return err
		}
		newest.ID = uint64(id)
		return t.QueryRowContext(ctx, `SELECT identity FROM event_log WHERE id = 1`).Scan(&newest.Log)
	})
	return newest, err
}

func (thisRef keptLog) Read(ctx context.Context, after uint64, limit int, reader string) ([]protocol.KeptEvent, uint64, error) {
	user, device, _ := strings.Cut(reader, "/")
	if user == "" || device == "" {
		// A client signing in reads no events.
		return nil, 0, fmt.Errorf("%w: %q reads no events", chatapi.ErrForbidden, reader)
	}
	var kept []protocol.KeptEvent
	var through uint64
	err := thisRef.core.view(ctx, func(t *datasql.Tx) error {
		events, newest, err := eventsIn(ctx, t, Actor{UserID: user, DeviceID: device}, int64(after), limit)
		if err != nil {
			return err
		}
		kept = make([]protocol.KeptEvent, 0, len(events))
		for _, event := range events {
			id := event.ID
			event.ID = 0
			params, err := json.Marshal(event)
			if err != nil {
				return err
			}
			kept = append(kept, protocol.KeptEvent{ID: uint64(id), Event: string(event.Kind), Params: params})
		}
		through = uint64(newest)
		if len(events) == limit && limit > 0 {
			through = uint64(events[len(events)-1].ID)
		}
		return nil
	})
	return kept, through, err
}
