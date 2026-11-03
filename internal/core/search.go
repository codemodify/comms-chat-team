package core

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	search "goframework.io/data-search"
	datasql "goframework.io/data-sql"
)

// Marks around the words found in a snippet: data-search's.
const (
	MarkStart = search.Start
	MarkEnd   = search.End
)

// messagesIndex is the messages' full-text index: schema migration 2's
// FTS5 table, made by hand before data-search, kept by its triggers.
var messagesIndex = search.Index{Table: "messages", Columns: []string{"text"}, Name: "messages_fts"}

// searchFields are the operators a query takes: from:@handle,
// in:#channel, topic:"a title", before: and after: a day.
var searchFields = search.Fields{"from": search.Text, "in": search.Text, "topic": search.Text, "before": search.Date, "after": search.Date}

// Search finds the messages the actor may read that the query matches,
// the newest first.
func (thisRef *Core) Search(ctx context.Context, actor Actor, query chatapi.SearchQuery) (chatapi.SearchResults, error) {
	parsed, err := search.Parse(query.Query, searchFields)
	if err != nil {
		return chatapi.SearchResults{}, invalid("%v", err)
	}
	if parsed.Empty() {
		return chatapi.SearchResults{}, invalid("search for words, or with from:, in: or topic:")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	var results chatapi.SearchResults
	err = thisRef.view(ctx, func(t *datasql.Tx) error {
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		// What the actor may read: the channels they are in, and the
		// public ones unless a guest.
		match := messagesIndex.Match(thisRef.db.Dialect(), "m", parsed)
		where := []string{match.Where(), `m.deleted = 0`, `(m.channel_id IN (SELECT channel_id FROM members WHERE user_id = ?) OR (c.private = 0 AND ?))`}
		args := []any{user.ID, user.Role != chatapi.RoleGuest}
		from := `messages m JOIN channels c ON c.id = m.channel_id` + match.Join()
		addIn := func(column string, values []string, trim string) {
			if len(values) == 0 {
				return
			}
			marks := strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", ")
			where = append(where, column+` COLLATE NOCASE IN (`+marks+`)`)
			for _, v := range values {
				args = append(args, strings.TrimPrefix(v, trim))
			}
		}
		addIn(`(SELECT handle FROM users WHERE id = m.author_id)`, parsed.Values("from"), "@")
		addIn(`c.name`, parsed.Values("in"), "#")
		addIn(`(SELECT title FROM topics WHERE id = m.topic_id)`, parsed.Values("topic"), "")
		for _, operator := range parsed.Operators {
			switch operator.Name {
			case "before":
				where, args = append(where, `m.created < ?`), append(args, millis(operator.Day))
			case "after":
				where, args = append(where, `m.created >= ?`), append(args, millis(operator.Day.Add(24*time.Hour)))
			}
		}
		rows, err := t.QueryContext(ctx, `SELECT `+searchColumns+`, `+match.Snippet(16)+` FROM `+from+
			` WHERE `+strings.Join(where, ` AND `)+` ORDER BY m.created DESC, m.seq DESC LIMIT ?`, append(args, limit+1)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var hit chatapi.SearchHit
			var created int64
			var edited sql.NullInt64
			m := &hit.Message
			var mentions string
			if err := rows.Scan(&m.ID, &m.ChannelID, &m.TopicID, &m.Seq, &m.AuthorID, &m.ClientMsgID, &m.Text, &created, &edited, &m.Deleted, &mentions, &m.Public, &m.ExternalURL, &hit.Snippet); err != nil {
				return err
			}
			if mentions != "" {
				m.Mentions = strings.Split(mentions, ",")
			}
			m.Created, m.Edited = fromMillis(created), fromNullMillis(edited)
			results.Hits = append(results.Hits, hit)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(results.Hits) > limit {
			results.Hits, results.More = results.Hits[:limit], true
		}
		return nil
	})
	return results, err
}

// searchColumns are messageColumns of the table m.
const searchColumns = `m.id, m.channel_id, COALESCE(m.topic_id, ''), m.seq, m.author_id, m.client_msg_id, m.text, m.created, m.edited, m.deleted, m.mentions, m.public, m.external_url`
