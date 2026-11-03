package core

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// Marks around the words found in a snippet.
const (
	MarkStart = "\x02"
	MarkEnd   = "\x03"
)

// search is a query read: its words and its operators.
type search struct {
	words   []string
	from    []string // handles
	in      []string // channel names
	topic   []string // topic titles
	before  time.Time
	after   time.Time
	invalid string
}

// parseSearch reads a query: words, and operators written name:value,
// a value in quotes when it has spaces.
func parseSearch(query string) search {
	var s search
	for _, token := range tokens(query) {
		name, value, found := strings.Cut(token, ":")
		if !found || value == "" {
			s.words = append(s.words, token)
			continue
		}
		value = strings.Trim(value, `"`)
		switch strings.ToLower(name) {
		case "from":
			s.from = append(s.from, strings.TrimPrefix(value, "@"))
		case "in":
			s.in = append(s.in, strings.TrimPrefix(value, "#"))
		case "topic":
			s.topic = append(s.topic, value)
		case "before", "after":
			day, err := time.ParseInLocation(time.DateOnly, value, time.UTC)
			if err != nil {
				s.invalid = name + ": takes a date, 2026-11-03"
				continue
			}
			if strings.EqualFold(name, "before") {
				s.before = day
			} else {
				s.after = day.Add(24 * time.Hour)
			}
		default:
			s.words = append(s.words, token)
		}
	}
	return s
}

// tokens splits a query at spaces, keeping quoted runs ("two words",
// topic:"Login fails") whole.
func tokens(query string) []string {
	var out []string
	var current strings.Builder
	quoted := false
	for _, r := range query {
		switch {
		case r == '"':
			quoted = !quoted
			current.WriteRune(r)
		case unicode.IsSpace(r) && !quoted:
			if current.Len() > 0 {
				out = append(out, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		out = append(out, current.String())
	}
	return out
}

// match is the FTS5 expression for the words: each quoted, so nothing
// typed is taken for FTS5's syntax, and matched as a word's start.
func (thisRef search) match() string {
	var terms []string
	for _, word := range thisRef.words {
		word = strings.Trim(word, `"`)
		if strings.TrimSpace(word) == "" {
			continue
		}
		terms = append(terms, `"`+strings.ReplaceAll(word, `"`, `""`)+`"*`)
	}
	return strings.Join(terms, " ")
}

// Search finds the messages the actor may read that the query matches,
// the newest first.
func (thisRef *Core) Search(ctx context.Context, actor Actor, query chatapi.SearchQuery) (chatapi.SearchResults, error) {
	s := parseSearch(query.Query)
	if s.invalid != "" {
		return chatapi.SearchResults{}, invalid("%s", s.invalid)
	}
	match := s.match()
	if match == "" && len(s.from) == 0 && len(s.in) == 0 && len(s.topic) == 0 {
		return chatapi.SearchResults{}, invalid("search for words, or with from:, in: or topic:")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	var results chatapi.SearchResults
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		// What the actor may read: the channels they are in, and the
		// public ones unless a guest.
		where := []string{`m.deleted = 0`, `(m.channel_id IN (SELECT channel_id FROM members WHERE user_id = ?) OR (c.private = 0 AND ?))`}
		args := []any{user.ID, user.Role != chatapi.RoleGuest}
		from := `messages m JOIN channels c ON c.id = m.channel_id`
		snippet := `substr(m.text, 1, 200)`
		if match != "" {
			from = `messages_fts f JOIN messages m ON m.rowid = f.rowid JOIN channels c ON c.id = m.channel_id`
			where = append([]string{`messages_fts MATCH ?`}, where...)
			args = append([]any{match}, args...)
			snippet = `snippet(messages_fts, 0, '` + MarkStart + `', '` + MarkEnd + `', '…', 16)`
		}
		addIn := func(column string, values []string) {
			if len(values) == 0 {
				return
			}
			marks := strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", ")
			where = append(where, column+` COLLATE NOCASE IN (`+marks+`)`)
			for _, v := range values {
				args = append(args, v)
			}
		}
		addIn(`(SELECT handle FROM users WHERE id = m.author_id)`, s.from)
		addIn(`c.name`, s.in)
		addIn(`(SELECT title FROM topics WHERE id = m.topic_id)`, s.topic)
		if !s.before.IsZero() {
			where, args = append(where, `m.created < ?`), append(args, millis(s.before))
		}
		if !s.after.IsZero() {
			where, args = append(where, `m.created >= ?`), append(args, millis(s.after))
		}
		rows, err := t.QueryContext(ctx, `SELECT `+searchColumns+`, `+snippet+` FROM `+from+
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
