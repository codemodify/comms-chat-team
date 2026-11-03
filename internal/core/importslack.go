package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
	"goframework.io/vfs"
)

// Imported is what an import did.
type Imported struct {
	Users, Channels, Messages, Reactions int
	Skipped                              int // messages of kinds kept out: joins, leaves, renames
}

// slackUser, slackChannel and slackMessage are the parts of a Slack
// export (users.json, channels.json and groups.json, a channel's folder of
// a file a day) an import reads.
type slackUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"real_name"`
	Deleted  bool   `json:"deleted"`
	IsBot    bool   `json:"is_bot"`
	Profile  struct {
		RealName    string `json:"real_name"`
		DisplayName string `json:"display_name"`
	} `json:"profile"`
}

type slackChannel struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Members    []string `json:"members"`
	IsArchived bool     `json:"is_archived"`
	Purpose    struct {
		Value string `json:"value"`
	} `json:"purpose"`
	private bool
}

type slackMessage struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	User      string `json:"user"`
	BotID     string `json:"bot_id"`
	Username  string `json:"username"`
	Text      string `json:"text"`
	TS        string `json:"ts"`
	ThreadTS  string `json:"thread_ts"`
	Reactions []struct {
		Name  string   `json:"name"`
		Users []string `json:"users"`
	} `json:"reactions"`
}

// slackKept are the subtypes an import keeps: what people said.
var slackKept = map[string]bool{"": true, "bot_message": true, "thread_broadcast": true, "me_message": true}

// ImportSlack imports a Slack export (an unpacked folder, or a zip opened
// as a vfs FS) into the org; admins only. Users are matched by handle, or
// added (without devices: an admin gives them tokens); channels by name,
// or made. Messages keep their times and threads; reactions come too. It
// can be run again: what was imported is not imported twice.
func (thisRef *Core) ImportSlack(ctx context.Context, actor Actor, export vfs.FS) (Imported, error) {
	var report Imported
	if err := mustBeAdmin(ctx, thisRef.db, actor); err != nil {
		return report, err
	}
	var users []slackUser
	if err := readSlackJSON(ctx, export, "users.json", &users); err != nil {
		return report, err
	}
	var channels []slackChannel
	if err := readSlackJSON(ctx, export, "channels.json", &channels); err != nil {
		return report, err
	}
	var groups []slackChannel
	if err := readSlackJSON(ctx, export, "groups.json", &groups); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return report, err
	}
	for i := range groups {
		groups[i].private = true
	}
	channels = append(channels, groups...)

	// The people, one transaction.
	userIDs := map[string]string{} // Slack's ID → ours
	err := thisRef.update(ctx, func(t *tx) error {
		for _, u := range users {
			handle := handleOf(firstOf(u.Name, u.Profile.DisplayName, u.ID))
			if existing, err := userByHandle(ctx, t, handle); err == nil {
				userIDs[u.ID] = existing.ID
				continue
			}
			role := chatapi.RoleMember
			if u.IsBot {
				role = chatapi.RoleBot
			}
			added, err := t.addUser(ctx, NewUser{Handle: handle, Name: firstOf(u.Profile.RealName, u.RealName, u.Name), Role: role})
			if err != nil {
				return fmt.Errorf("the user %s (@%s): %w", u.ID, handle, err)
			}
			if u.Deleted {
				if _, err := t.ExecContext(ctx, `UPDATE users SET deactivated = 1 WHERE id = ?`, added.ID); err != nil {
					return err
				}
			}
			userIDs[u.ID] = added.ID
			report.Users++
		}
		return nil
	})
	if err != nil {
		return report, err
	}

	// Each channel in a transaction of its own: a big export is not one
	// lock held for minutes.
	for _, sc := range channels {
		imported, err := thisRef.importSlackChannel(ctx, actor, export, sc, userIDs)
		report.Channels += imported.Channels
		report.Messages += imported.Messages
		report.Reactions += imported.Reactions
		report.Skipped += imported.Skipped
		if err != nil {
			return report, fmt.Errorf("#%s: %w", sc.Name, err)
		}
	}
	return report, nil
}

func readSlackJSON(ctx context.Context, export vfs.FS, name string, value any) error {
	data, err := vfs.ReadFile(ctx, export, name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// slackTime reads a Slack timestamp, "1700000000.000100".
func slackTime(ts string) time.Time {
	seconds, fraction, _ := strings.Cut(ts, ".")
	s, _ := strconv.ParseInt(seconds, 10, 64)
	micros, _ := strconv.ParseInt((fraction + "000000")[:6], 10, 64)
	return time.Unix(s, micros*1000).UTC()
}

var (
	slackUserRef    = regexp.MustCompile(`<@([A-Z0-9]+)(\|[^>]*)?>`)
	slackChannelRef = regexp.MustCompile(`<#[A-Z0-9]+\|([^>]+)>`)
	slackLink       = regexp.MustCompile(`<(https?://[^|>]+)\|([^>]+)>`)
	slackBareLink   = regexp.MustCompile(`<(https?://[^>]+)>`)
	slackSpecial    = regexp.MustCompile(`<!(channel|here|everyone)>`)
)

// slackText turns Slack's markup into ours: <@U1> is @handle, <#C1|name>
// #name, <url|label> a markdown link, <!here> @here; &amp; and its kin
// unescaped.
func slackText(text string, handles map[string]string) string {
	text = slackUserRef.ReplaceAllStringFunc(text, func(m string) string {
		id := slackUserRef.FindStringSubmatch(m)[1]
		if handle, ok := handles[id]; ok {
			return "@" + handle
		}
		return "@" + strings.ToLower(id)
	})
	text = slackChannelRef.ReplaceAllString(text, "#$1")
	text = slackLink.ReplaceAllString(text, "[$2]($1)")
	text = slackBareLink.ReplaceAllString(text, "$1")
	text = slackSpecial.ReplaceAllString(text, "@$1")
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(text)
}

func (thisRef *Core) importSlackChannel(ctx context.Context, actor Actor, export vfs.FS, sc slackChannel, userIDs map[string]string) (Imported, error) {
	var report Imported
	// The channel's days, in order.
	entries, err := vfs.ReadDir(ctx, export, sc.Name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return report, err
	}
	var messages []slackMessage
	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name) != ".json" {
			continue
		}
		var day []slackMessage
		if err := readSlackJSON(ctx, export, sc.Name+"/"+entry.Name, &day); err != nil {
			return report, err
		}
		messages = append(messages, day...)
	}
	sort.SliceStable(messages, func(i, j int) bool { return slackTime(messages[i].TS).Before(slackTime(messages[j].TS)) })

	handles := map[string]string{}
	err = thisRef.view(ctx, func(t *datasql.Tx) error {
		for slackID, id := range userIDs {
			user, err := userByID(ctx, t, id)
			if err != nil {
				return err
			}
			handles[slackID] = user.Handle
		}
		return nil
	})
	if err != nil {
		return report, err
	}

	err = thisRef.update(ctx, func(t *tx) error {
		name := strings.TrimSpace(sc.Name)
		channel, err := scanChannel(t.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM channels WHERE name = ? AND direct = 0`, name))
		if err != nil {
			channel = chatapi.Channel{ID: newID(), Name: name, Purpose: sc.Purpose.Value, Private: sc.private, Topics: chatapi.TopicsOptional,
				CreatedBy: actor.UserID, Created: t.now}
			if _, err := t.ExecContext(ctx, `INSERT INTO channels (id, name, purpose, private, topics, created_by, created) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				channel.ID, channel.Name, channel.Purpose, channel.Private, string(channel.Topics), channel.CreatedBy, millis(t.now)); err != nil {
				return err
			}
			report.Channels++
		}
		for _, member := range append(slices.Clone(sc.Members), "") {
			id := userIDs[member]
			if member == "" {
				id = actor.UserID // the one importing, to see it
			}
			if id == "" {
				continue
			}
			if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, channel.ID, id, millis(t.now)); err != nil {
				return err
			}
		}
		if channel.Members, err = membersOf(ctx, t, channel.ID); err != nil {
			return err
		}
		if err := t.emit(ctx, channelAudience(channel), chatapi.Event{Kind: chatapi.ChannelCreated, Channel: &channel}); err != nil {
			return err
		}

		threads := map[string]chatapi.Topic{} // a thread's root's ts → its topic
		byTS := map[string]chatapi.Message{}
		for _, m := range messages {
			if m.Type != "message" || !slackKept[m.Subtype] || m.TS == "" {
				report.Skipped++
				continue
			}
			author := userIDs[m.User]
			if author == "" {
				author = actor.UserID // a bot or a user the export does not list
			}
			clientID := "slack:" + sc.ID + ":" + m.TS
			var done int
			if err := t.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE device_id = 'import:slack' AND client_msg_id = ?`, clientID).Scan(&done); err != nil {
				return err
			}
			if done > 0 {
				continue // imported before
			}
			if channel, err = channelByID(ctx, t, channel.ID); err != nil {
				return err
			}
			var topic chatapi.Topic
			if m.ThreadTS != "" && m.ThreadTS != m.TS {
				root, rootFound := byTS[m.ThreadTS]
				if !rootFound {
					root, _ = scanMessage(t.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE device_id = 'import:slack' AND client_msg_id = ?`, "slack:"+sc.ID+":"+m.ThreadTS))
				}
				if existing, ok := threads[m.ThreadTS]; ok {
					topic = existing
				} else if root.ID != "" {
					existing, err := scanTopic(t.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE root_id = ?`, root.ID))
					if err != nil {
						if existing, err = t.makeTopic(ctx, Actor{UserID: root.AuthorID}, channel, excerpt(root.Text, 60), root.ID); err != nil {
							return err
						}
					}
					topic = existing
					threads[m.ThreadTS] = topic
				}
			}
			text := slackText(m.Text, handles)
			if strings.TrimSpace(text) == "" {
				text = "(an attachment, not imported)"
			}
			message, err := t.postImported(ctx, channel, topic, author, "import:slack", clientID, text, slackTime(m.TS))
			if err != nil {
				return err
			}
			byTS[m.TS] = message
			report.Messages++
			for _, reaction := range m.Reactions {
				for _, u := range reaction.Users {
					if id := userIDs[u]; id != "" {
						if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO reactions (message_id, user_id, emoji, created) VALUES (?, ?, ?, ?)`,
							message.ID, id, ":"+reaction.Name+":", millis(message.Created)); err != nil {
							return err
						}
						report.Reactions++
					}
				}
			}
		}
		// An archive is not news: its members have read it all.
		if channel, err = channelByID(ctx, t, channel.ID); err != nil {
			return err
		}
		members, err := membersOf(ctx, t, channel.ID)
		if err != nil {
			return err
		}
		for _, member := range members {
			if err := t.moveRead(ctx, member, channel.ID, "", channel.LastSeq); err != nil {
				return err
			}
		}
		if sc.IsArchived {
			_, err := t.ExecContext(ctx, `UPDATE channels SET archived = 1 WHERE id = ?`, channel.ID)
			return err
		}
		return nil
	})
	return report, err
}

// postImported posts an imported message at its time, with the files kept
// for it. device names the import ("import:slack"): the same message is
// not imported twice.
func (thisRef *tx) postImported(ctx context.Context, channel chatapi.Channel, topic chatapi.Topic, authorID, device, clientID, text string, at time.Time,
	files ...importedFile) (chatapi.Message, error) {
	message := chatapi.Message{ID: newID(), ChannelID: channel.ID, TopicID: topic.ID, Seq: channel.LastSeq + 1, AuthorID: authorID,
		Text: text, Created: at, ClientMsgID: clientID}
	if _, err := thisRef.ExecContext(ctx, `UPDATE channels SET last_seq = ? WHERE id = ?`, message.Seq, channel.ID); err != nil {
		return message, err
	}
	if _, err := thisRef.ExecContext(ctx, `
INSERT INTO messages (id, channel_id, topic_id, seq, author_id, device_id, client_msg_id, text, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		message.ID, message.ChannelID, nullString(message.TopicID), message.Seq, authorID, device, clientID, text, millis(at)); err != nil {
		return message, err
	}
	if topic.ID != "" {
		if _, err := thisRef.ExecContext(ctx, `UPDATE topics SET last_seq = ?, replies = replies + 1, last_active = ? WHERE id = ?`, message.Seq, millis(at), topic.ID); err != nil {
			return message, err
		}
	}
	if err := thisRef.attachImported(ctx, &message, files); err != nil {
		return message, err
	}
	if err := thisRef.recordMentions(ctx, &message); err != nil {
		return message, err
	}
	return message, thisRef.emit(ctx, audience{channelID: channel.ID}, chatapi.Event{Kind: chatapi.MessagePosted, Message: &message})
}
