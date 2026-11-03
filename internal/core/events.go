package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/app-spec/protocol"
	datasql "goframework.io/data-sql"
)

// audience is who is told an event.
type audience struct {
	channelID string // the channel's members
	userID    string // and this user
	guests    bool   // for an event to everyone: guests too
}

var everyone = audience{}

// emit appends an event in the transaction, told to who.
func (thisRef *tx) emit(ctx context.Context, who audience, event chatapi.Event) error {
	event.ID = 0
	event.At = thisRef.now
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	result, err := thisRef.ExecContext(ctx,
		`INSERT INTO events (kind, channel_id, user_id, guests, at, payload) VALUES (?, ?, ?, ?, ?, ?)`,
		string(event.Kind), nullString(who.channelID), nullString(who.userID), who.guests, millis(thisRef.now), payload)
	if err != nil {
		return err
	}
	thisRef.appended, err = result.LastInsertId()
	return err
}

// LastEventID returns the newest event's ID; 0 with none.
func (thisRef *Core) LastEventID(ctx context.Context) (int64, error) {
	return lastEventID(ctx, thisRef.db)
}

// lastEventID is the newest event's ID: the newest kept, or, when every
// event is pruned, the last pruned.
func lastEventID(ctx context.Context, q querier) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT MAX(COALESCE((SELECT MAX(id) FROM events), 0), pruned_through) FROM event_log WHERE id = 1`).Scan(&id)
	return id, err
}

// Events returns up to limit of the events the actor is told, after the
// event given, the oldest first. protocol.ErrNotKept when after is older
// than the events kept, or past the newest.
func (thisRef *Core) Events(ctx context.Context, actor Actor, after int64, limit int) ([]chatapi.Event, error) {
	var events []chatapi.Event
	err := thisRef.view(ctx, func(t *datasql.Tx) (err error) {
		events, _, err = eventsIn(ctx, t, actor, after, limit)
		return err
	})
	return events, err
}

// eventsIn returns up to limit of the events the actor is told after the
// one given, and the newest event's ID.
func eventsIn(ctx context.Context, t *datasql.Tx, actor Actor, after int64, limit int) ([]chatapi.Event, int64, error) {
	var prunedThrough int64
	if err := t.QueryRowContext(ctx, `SELECT pruned_through FROM event_log WHERE id = 1`).Scan(&prunedThrough); err != nil {
		return nil, 0, err
	}
	if after < prunedThrough {
		return nil, 0, fmt.Errorf("%w: they are kept from %d on", protocol.ErrNotKept, prunedThrough+1)
	}
	// An event newer than any: the client knew another database (one
	// restored from a backup, or made again). It must start over.
	last, err := lastEventID(ctx, t)
	if err != nil {
		return nil, 0, err
	}
	if after > last {
		return nil, 0, fmt.Errorf("%w: %d is past the newest event, %d", protocol.ErrNotKept, after, last)
	}
	user, err := userByID(ctx, t, actor.UserID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := t.QueryContext(ctx, `
SELECT id, payload FROM events
WHERE id > ? AND (
	(channel_id IS NULL AND user_id IS NULL AND (guests = 1 OR ?))
	OR user_id = ?
	OR channel_id IN (SELECT channel_id FROM members WHERE user_id = ?))
ORDER BY id LIMIT ?`, after, user.Role != chatapi.RoleGuest, actor.UserID, actor.UserID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var events []chatapi.Event
	for rows.Next() {
		var id int64
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			return nil, 0, err
		}
		var event chatapi.Event
		if err := json.Unmarshal(payload, &event); err != nil {
			return nil, 0, fmt.Errorf("core: event %d: %w", id, err)
		}
		event.ID = id
		events = append(events, event)
	}
	return events, last, rows.Err()
}

// PruneEvents deletes the events older than the time given, and records
// how far, so that a client asking for them takes a new snapshot instead.
// It returns how many were deleted.
func (thisRef *Core) PruneEvents(ctx context.Context, before time.Time) (int64, error) {
	var deleted int64
	err := thisRef.update(ctx, func(t *tx) error {
		var through sql.NullInt64
		if err := t.QueryRowContext(ctx, `SELECT MAX(id) FROM events WHERE at < ?`, millis(before)).Scan(&through); err != nil {
			return err
		}
		if !through.Valid {
			return nil
		}
		result, err := t.ExecContext(ctx, `DELETE FROM events WHERE id <= ?`, through.Int64)
		if err != nil {
			return err
		}
		deleted, _ = result.RowsAffected()
		_, err = t.ExecContext(ctx, `UPDATE event_log SET pruned_through = MAX(pruned_through, ?) WHERE id = 1`, through.Int64)
		return err
	})
	return deleted, err
}
