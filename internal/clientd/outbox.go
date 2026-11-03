package clientd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"goframework.io/app-spec/protocol"
	randomx "goframework.io/xtend-random"
)

// queue puts a message in the outbox, pending, and returns it.
func (thisRef *cache) queue(parent context.Context, out clientapi.Outgoing) (clientapi.OutboxItem, error) {
	item := clientapi.OutboxItem{ClientMsgID: randomx.SortableID(), Message: out, State: clientapi.Pending}
	err := thisRef.update(parent, func(c *wtx) error {
		item.Queued = c.now
		if err := c.putOutbox(item, true); err != nil {
			return err
		}
		return c.tell(clientapi.Update{Kind: clientapi.OutboxChanged, Outbox: &item})
	})
	return item, err
}

func (thisRef *wtx) putOutbox(item clientapi.OutboxItem, insert bool) error {
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	if insert {
		_, err = thisRef.ExecContext(thisRef, `INSERT INTO outbox (client_msg_id, channel_id, state, data) VALUES (?, ?, ?, ?)`,
			item.ClientMsgID, item.Message.ChannelID, string(item.State), data)
	} else {
		_, err = thisRef.ExecContext(thisRef, `UPDATE outbox SET state = ?, data = ? WHERE client_msg_id = ?`, string(item.State), data, item.ClientMsgID)
	}
	return err
}

// nextToSend returns the oldest pending message whose channel has no
// earlier failed one: a failed message holds back its channel's later
// ones, which would otherwise arrive before it.
func (thisRef *cache) nextToSend(parent context.Context) (clientapi.OutboxItem, bool, error) {
	return one[clientapi.OutboxItem](parent, thisRef.db, `
SELECT o.data FROM outbox o
WHERE o.state = 'pending' AND NOT EXISTS (
	SELECT 1 FROM outbox f WHERE f.state = 'failed' AND f.channel_id = o.channel_id AND f.seq < o.seq)
ORDER BY o.seq LIMIT 1`)
}

// sent records that a message was posted: it leaves the outbox, and the
// message is kept (unless its event came first).
func (thisRef *cache) sent(parent context.Context, item clientapi.OutboxItem, message chatapi.Message) error {
	return thisRef.update(parent, func(c *wtx) error {
		if _, err := c.ExecContext(c, `DELETE FROM outbox WHERE client_msg_id = ?`, item.ClientMsgID); err != nil {
			return err
		}
		if err := c.addMessage(message, true); err != nil {
			return err
		}
		var me chatapi.User
		if _, err := getMeta(c, c, "me", &me); err != nil {
			return err
		}
		if err := c.readOwn(me, message); err != nil {
			return err
		}
		item.State, item.Sent, item.Error = clientapi.Sent, &message, ""
		item.Attempts++
		return c.tell(clientapi.Update{Kind: clientapi.OutboxChanged, Outbox: &item})
	})
}

// attempted records a try that did not reach the server: it stays
// pending. Not told to the UIs: nothing they show changed.
func (thisRef *cache) attempted(parent context.Context, item clientapi.OutboxItem) error {
	return thisRef.update(parent, func(c *wtx) error {
		item.Attempts++
		return c.putOutbox(item, false)
	})
}

// failed records that the server refused a message.
func (thisRef *cache) failed(parent context.Context, item clientapi.OutboxItem, reason error) error {
	return thisRef.update(parent, func(c *wtx) error {
		item.State, item.Error = clientapi.Failed, reasonOf(reason)
		item.Attempts++
		if err := c.putOutbox(item, false); err != nil {
			return err
		}
		return c.tell(clientapi.Update{Kind: clientapi.OutboxChanged, Outbox: &item})
	})
}

// retry makes a failed message pending again.
func (thisRef *cache) retry(parent context.Context, clientMsgID string) error {
	return thisRef.update(parent, func(c *wtx) error {
		item, found, err := one[clientapi.OutboxItem](c, c, `SELECT data FROM outbox WHERE client_msg_id = ?`, clientMsgID)
		if err != nil {
			return err
		}
		if !found {
			return chatapi.ErrNotFound
		}
		if item.State != clientapi.Failed {
			return nil
		}
		item.State, item.Error = clientapi.Pending, ""
		if err := c.putOutbox(item, false); err != nil {
			return err
		}
		return c.tell(clientapi.Update{Kind: clientapi.OutboxChanged, Outbox: &item})
	})
}

// discard drops a message from the outbox. A pending one may be on its
// way: the send that is running finds it gone and keeps what the server
// answers anyway, as any message the server tells.
func (thisRef *cache) discard(parent context.Context, clientMsgID string) error {
	return thisRef.update(parent, func(c *wtx) error {
		item, found, err := one[clientapi.OutboxItem](c, c, `SELECT data FROM outbox WHERE client_msg_id = ?`, clientMsgID)
		if err != nil {
			return err
		}
		if !found {
			return chatapi.ErrNotFound
		}
		if _, err := c.ExecContext(c, `DELETE FROM outbox WHERE client_msg_id = ?`, clientMsgID); err != nil {
			return err
		}
		item.State = clientapi.Discarded
		return c.tell(clientapi.Update{Kind: clientapi.OutboxChanged, Outbox: &item})
	})
}

// inOutbox reports whether a message is still in the outbox.
func (thisRef *cache) inOutbox(parent context.Context, clientMsgID string) (bool, error) {
	var found int
	err := thisRef.db.QueryRowContext(parent, `SELECT COUNT(*) FROM outbox WHERE client_msg_id = ?`, clientMsgID).Scan(&found)
	return found > 0, err
}

// setDraft keeps a draft, or drops it when its text is empty.
func (thisRef *cache) setDraft(parent context.Context, draft clientapi.Draft) error {
	return thisRef.update(parent, func(c *wtx) error {
		draft.Saved = c.now
		if strings.TrimSpace(draft.Text) == "" {
			result, err := c.ExecContext(c, `DELETE FROM drafts WHERE channel_id = ? AND topic_id = ?`, draft.ChannelID, draft.TopicID)
			if err != nil {
				return err
			}
			if dropped, _ := result.RowsAffected(); dropped == 0 {
				return nil
			}
			draft.Text = ""
		} else {
			data, err := json.Marshal(draft)
			if err != nil {
				return err
			}
			if _, err := c.ExecContext(c, `
INSERT INTO drafts (channel_id, topic_id, data) VALUES (?, ?, ?)
ON CONFLICT (channel_id, topic_id) DO UPDATE SET data = excluded.data`, draft.ChannelID, draft.TopicID, data); err != nil {
				return err
			}
		}
		return c.tell(clientapi.Update{Kind: clientapi.DraftChanged, Draft: &draft})
	})
}

// refused reports whether the server answered err about the request
// itself: sending it again would be refused again.
func refused(err error) bool {
	for _, answer := range []error{chatapi.ErrNotFound, chatapi.ErrForbidden, chatapi.ErrInvalid, chatapi.ErrTopicRequired,
		chatapi.ErrArchived, chatapi.ErrTooLate} {
		if errors.Is(err, answer) {
			return true
		}
	}
	return false
}

// reasonOf is what a UI shows of why the server refused: its message,
// without the function the protocol names.
func reasonOf(err error) string {
	var remote *protocol.RemoteError
	if errors.As(err, &remote) {
		return remote.Message
	}
	return err.Error()
}
