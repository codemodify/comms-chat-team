package core

import (
	"context"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// Read receipts are the read pointers the server keeps anyway, shown to
// the channel's other members (design D10): no write per message. They are
// on unless the org, the channel or the reader switches them off; a reader
// who sends none is shown none.

// Receipts returns how far the channel's other members read it, and its
// topics.
func (thisRef *Core) Receipts(ctx context.Context, actor Actor, channelID string) ([]chatapi.Receipt, error) {
	var receipts []chatapi.Receipt
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustSee(ctx, t, actor, channelID); err != nil {
			return err
		}
		if on, err := receiptsOn(ctx, t, channelID, actor.UserID); err != nil || !on {
			return err
		}
		if member, err := isMember(ctx, t, channelID, actor.UserID); err != nil || !member {
			return err
		}
		rows, err := t.QueryContext(ctx, `
SELECT r.user_id, r.topic_id, r.last_read_seq FROM reads r
JOIN members m ON m.channel_id = r.channel_id AND m.user_id = r.user_id
JOIN users u ON u.id = r.user_id
WHERE r.channel_id = ? AND r.user_id != ? AND u.no_receipts = 0 AND u.deactivated = 0
ORDER BY r.user_id, r.topic_id`, channelID, actor.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			receipt := chatapi.Receipt{ChannelID: channelID}
			if err := rows.Scan(&receipt.UserID, &receipt.TopicID, &receipt.Seq); err != nil {
				return err
			}
			receipts = append(receipts, receipt)
		}
		return rows.Err()
	})
	return receipts, err
}

// SendReceipts switches the actor's read receipts on or off; everyone is
// told, as the user changed.
func (thisRef *Core) SendReceipts(ctx context.Context, actor Actor, send bool) error {
	return thisRef.update(ctx, func(t *tx) error {
		if _, err := t.ExecContext(ctx, `UPDATE users SET no_receipts = ? WHERE id = ?`, !send, actor.UserID); err != nil {
			return err
		}
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		return t.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.UserUpdated, User: &user})
	})
}

// SetOrgReceipts switches read receipts on or off for the whole org.
func (thisRef *Core) SetOrgReceipts(ctx context.Context, on bool) error {
	return thisRef.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `UPDATE org SET no_receipts = ? WHERE id = 1`, !on)
		return err
	})
}

// receiptsOn reports whether a user's receipts in a channel are shown:
// the org's, the channel's and the user's switches all on.
func receiptsOn(ctx context.Context, q querier, channelID, userID string) (bool, error) {
	var off bool
	err := q.QueryRowContext(ctx, `
SELECT (SELECT no_receipts FROM org WHERE id = 1) OR (SELECT no_receipts FROM channels WHERE id = ?) OR (SELECT no_receipts FROM users WHERE id = ?)`,
		channelID, userID).Scan(&off)
	return !off, err
}

// tellReceipt tells the channel's members that one of them read further.
func (thisRef *tx) tellReceipt(ctx context.Context, receipt chatapi.Receipt) error {
	if on, err := receiptsOn(ctx, thisRef, receipt.ChannelID, receipt.UserID); err != nil || !on {
		return err
	}
	if member, err := isMember(ctx, thisRef, receipt.ChannelID, receipt.UserID); err != nil || !member {
		return err
	}
	return thisRef.emit(ctx, audience{channelID: receipt.ChannelID}, chatapi.Event{Kind: chatapi.ReceiptMoved, Receipt: &receipt})
}
