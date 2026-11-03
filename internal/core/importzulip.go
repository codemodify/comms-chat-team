package core

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
	"goframework.io/vfs"
)

// The parts of a Zulip export (manage.py export, or the organization's
// export in its settings: a .tar.gz of a folder) an import reads: realm.json
// with the org's people, streams and who is in them, and messages-*.json,
// the messages a few thousand a file.
type zulipRealm struct {
	Users        []zulipUser         `json:"zerver_userprofile"`
	MirrorDummy  []zulipUser         `json:"zerver_userprofile_mirrordummy"`
	Streams      []zulipStream       `json:"zerver_stream"`
	Recipients   []zulipRecipient    `json:"zerver_recipient"`
	Subscription []zulipSubscription `json:"zerver_subscription"`
	Reactions    []zulipReaction     `json:"zerver_reaction"`
}

type zulipUser struct {
	ID            int64  `json:"id"`
	Email         string `json:"email"`
	DeliveryEmail string `json:"delivery_email"`
	FullName      string `json:"full_name"`
	IsActive      *bool  `json:"is_active"`
	IsBot         bool   `json:"is_bot"`
	Role          int    `json:"role"` // 100 owner, 200 admin, 300 moderator, 400 member, 600 guest
}

type zulipStream struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	InviteOnly  bool   `json:"invite_only"`
	Deactivated bool   `json:"deactivated"`
}

// zulipRecipient is where a message goes: a stream (type 2, type_id the
// stream), a person (1, the user) or a group of people (3, the group).
type zulipRecipient struct {
	ID     int64 `json:"id"`
	Type   int   `json:"type"`
	TypeID int64 `json:"type_id"`
}

type zulipSubscription struct {
	User      int64 `json:"user_profile"`
	Recipient int64 `json:"recipient"`
	Active    *bool `json:"active"`
}

type zulipReaction struct {
	User      int64  `json:"user_profile"`
	Message   int64  `json:"message"`
	EmojiName string `json:"emoji_name"`
	EmojiCode string `json:"emoji_code"`
	Type      string `json:"reaction_type"` // unicode_emoji, realm_emoji, zulip_extra_emoji
}

type zulipMessages struct {
	Messages  []zulipMessage  `json:"zerver_message"`
	Reactions []zulipReaction `json:"zerver_reaction"`
}

type zulipMessage struct {
	ID        int64   `json:"id"`
	Sender    int64   `json:"sender"`
	Recipient int64   `json:"recipient"`
	Subject   string  `json:"subject"`
	Content   string  `json:"content"`
	DateSent  float64 `json:"date_sent"`
}

const (
	zulipToPerson = 1
	zulipToStream = 2
	zulipToGroup  = 3
)

// ImportZulip imports a Zulip export (its folder, unpacked or a .tar.gz
// opened as a vfs FS) into the org; admins only. Streams become channels
// whose messages are in topics, as Zulip's are, each topic by its name;
// users are matched by handle (their e-mail's name), or added; messages
// keep their times, reactions come too; direct and group messages become
// direct conversations; the files messages link to (in its uploads/)
// are attached to them. It can be run again: what was imported is not imported twice.
func (thisRef *Core) ImportZulip(ctx context.Context, actor Actor, export vfs.FS) (Imported, error) {
	var report Imported
	if err := mustBeAdmin(ctx, thisRef.db, actor); err != nil {
		return report, err
	}
	root, err := zulipRoot(ctx, export)
	if err != nil {
		return report, err
	}
	var realm zulipRealm
	if err := readJSON(ctx, export, path.Join(root, "realm.json"), &realm); err != nil {
		return report, err
	}
	entries, err := vfs.ReadDir(ctx, export, root)
	if err != nil {
		return report, err
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name, "messages-") && path.Ext(entry.Name) == ".json" {
			files = append(files, path.Join(root, entry.Name))
		}
	}
	slices.Sort(files) // messages-000001.json, …: in the order sent

	im := &zulipImport{core: thisRef, actor: actor, report: &report, users: map[int64]string{}, handles: map[int64]string{}, names: map[string]string{},
		channels: map[int64]string{}, recipients: map[int64]zulipRecipient{}, members: map[int64][]int64{},
		reactions: map[int64][]zulipReaction{}, topics: map[string]chatapi.Topic{}, touched: map[string]bool{}}
	for _, r := range realm.Recipients {
		im.recipients[r.ID] = r
	}
	for _, s := range realm.Subscription {
		if s.Active == nil || *s.Active || im.recipients[s.Recipient].Type != zulipToStream {
			im.members[s.Recipient] = append(im.members[s.Recipient], s.User)
		}
	}
	for _, r := range realm.Reactions {
		im.reactions[r.Message] = append(im.reactions[r.Message], r)
	}
	err = thisRef.update(ctx, func(t *tx) error {
		for _, u := range realm.Users {
			if err := im.user(ctx, t, u, false); err != nil {
				return err
			}
		}
		for _, u := range realm.MirrorDummy {
			if err := im.user(ctx, t, u, true); err != nil {
				return err
			}
		}
		for _, r := range realm.Recipients {
			if r.Type != zulipToStream {
				continue
			}
			for _, s := range realm.Streams {
				if s.ID == r.TypeID {
					if err := im.stream(ctx, t, s, r.ID); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}
	for _, file := range files {
		var page zulipMessages
		if err := readJSON(ctx, export, file, &page); err != nil {
			return report, err
		}
		for _, r := range page.Reactions {
			im.reactions[r.Message] = append(im.reactions[r.Message], r)
		}
		slices.SortFunc(page.Messages, func(a, b zulipMessage) int { return cmp.Compare(a.ID, b.ID) })
		for start := 0; start < len(page.Messages); start += 300 {
			batch := page.Messages[start:min(start+300, len(page.Messages))]
			// The files first, out of the transaction: their bytes are read
			// and hashed while no one waits on the database.
			files, err := im.files(ctx, export, root, batch)
			if err != nil {
				return report, err
			}
			err = thisRef.update(ctx, func(t *tx) error {
				for _, m := range batch {
					if err := im.message(ctx, t, m, files[m.ID]); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return report, err
			}
		}
	}
	return report, thisRef.readToTheEnd(ctx, im.touched)
}

// zulipRoot is the folder of the export's realm.json: the FS's own, or the
// one folder in it (a .tar.gz holds zulip-export-…/).
func zulipRoot(ctx context.Context, export vfs.FS) (string, error) {
	if _, err := export.Stat(ctx, "realm.json"); err == nil {
		return ".", nil
	}
	entries, err := vfs.ReadDir(ctx, export, ".")
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			if _, err := export.Stat(ctx, path.Join(entry.Name, "realm.json")); err == nil {
				return entry.Name, nil
			}
		}
	}
	return "", fmt.Errorf("%w: no realm.json: not a Zulip export", chatapi.ErrInvalid)
}

func readJSON(ctx context.Context, export vfs.FS, name string, v any) error {
	data, err := vfs.ReadFile(ctx, export, name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: no %s: not a Zulip export", chatapi.ErrInvalid, name)
		}
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%w: %s: %v", chatapi.ErrInvalid, name, err)
	}
	return nil
}

// zulipImport is an import of a Zulip export as it goes: its IDs mapped
// to ours.
type zulipImport struct {
	core       *Core
	actor      Actor
	report     *Imported
	users      map[int64]string // Zulip's user ID → ours
	handles    map[int64]string // → handle
	names      map[string]string
	channels   map[int64]string // a stream's recipient ID → channel ID
	recipients map[int64]zulipRecipient
	members    map[int64][]int64 // a recipient's people
	reactions  map[int64][]zulipReaction
	topics     map[string]chatapi.Topic // channel ID, NUL, title
	touched    map[string]bool
}

func (thisRef *zulipImport) user(ctx context.Context, t *tx, zu zulipUser, dummy bool) error {
	email := firstOf(zu.DeliveryEmail, zu.Email)
	local, _, _ := strings.Cut(email, "@")
	handle := handleOf(firstOf(local, zu.FullName))
	id := ""
	if existing, err := userByHandle(ctx, t, handle); err == nil {
		id = existing.ID
	} else {
		role := chatapi.RoleMember
		switch {
		case zu.IsBot:
			role = chatapi.RoleBot
		case zu.Role == 100 || zu.Role == 200:
			role = chatapi.RoleAdmin
		case zu.Role == 600:
			role = chatapi.RoleGuest
		}
		added, err := t.addUser(ctx, NewUser{Handle: handle, Name: firstOf(strings.TrimSpace(zu.FullName), handle), Role: role})
		if err != nil {
			return fmt.Errorf("the user @%s: %w", handle, err)
		}
		if dummy || (zu.IsActive != nil && !*zu.IsActive) {
			if _, err := t.ExecContext(ctx, `UPDATE users SET deactivated = 1 WHERE id = ?`, added.ID); err != nil {
				return err
			}
		}
		id = added.ID
		thisRef.report.Users++
	}
	thisRef.users[zu.ID] = id
	thisRef.handles[zu.ID] = handle
	if name := strings.ToLower(strings.TrimSpace(zu.FullName)); name != "" {
		if _, taken := thisRef.names[name]; !taken {
			thisRef.names[name] = handle
		}
	}
	return nil
}

func (thisRef *zulipImport) stream(ctx context.Context, t *tx, zs zulipStream, recipient int64) error {
	name := strings.TrimSpace(strings.TrimPrefix(zs.Name, "!DEACTIVATED:")) // how Zulip before 8 kept archived streams
	channel, err := scanChannel(t.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM channels WHERE name = ? AND direct = 0`, name))
	if errors.Is(err, sql.ErrNoRows) {
		if err := validName(name); err != nil {
			return fmt.Errorf("the stream %s: %w", name, err)
		}
		channel = chatapi.Channel{ID: newID(), Name: name, Purpose: strings.TrimSpace(zs.Description), Private: zs.InviteOnly,
			Topics: chatapi.TopicsRequired, CreatedBy: thisRef.actor.UserID, Created: t.now}
		if _, err := t.ExecContext(ctx, `INSERT INTO channels (id, name, purpose, private, topics, archived, created_by, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			channel.ID, channel.Name, channel.Purpose, channel.Private, string(channel.Topics), zs.Deactivated || zs.Name != name,
			channel.CreatedBy, millis(t.now)); err != nil {
			return err
		}
		channel.Members = []string{thisRef.actor.UserID}
		if err := t.emit(ctx, channelAudience(channel), chatapi.Event{Kind: chatapi.ChannelCreated, Channel: &channel}); err != nil {
			return err
		}
		thisRef.report.Channels++
	} else if err != nil {
		return err
	}
	people := append([]string{thisRef.actor.UserID}, thisRef.people(recipient)...)
	for _, id := range people {
		if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, channel.ID, id, millis(t.now)); err != nil {
			return err
		}
	}
	thisRef.channels[recipient] = channel.ID
	return nil
}

// people are our IDs of a recipient's people, each once.
func (thisRef *zulipImport) people(recipient int64) []string {
	var people []string
	for _, user := range thisRef.members[recipient] {
		if id := thisRef.users[user]; id != "" && !slices.Contains(people, id) {
			people = append(people, id)
		}
	}
	return people
}

// channelOf is the channel a message goes to, made for direct ones; ""
// when it is not imported.
func (thisRef *zulipImport) channelOf(ctx context.Context, t *tx, m zulipMessage) (string, error) {
	r := thisRef.recipients[m.Recipient]
	var people []string
	switch r.Type {
	case zulipToStream:
		return thisRef.channels[m.Recipient], nil
	case zulipToPerson:
		people = []string{thisRef.users[m.Sender], thisRef.users[r.TypeID]}
		if people[0] == "" || people[1] == "" || people[0] == people[1] {
			return "", nil // a note to self, or with someone the export does not list
		}
	case zulipToGroup:
		people = thisRef.people(m.Recipient)
	}
	if len(people) < 2 || len(people) > maxDirect {
		return "", nil
	}
	slices.Sort(people)
	channel, err := t.directChannel(ctx, people[0], people)
	return channel.ID, err
}

// zulipFiles are a message's files kept, and the paths (/user_uploads/…)
// they were at.
type zulipFiles struct {
	files []importedFile
	paths map[string]bool
}

var zulipUpload = regexp.MustCompile(`\[([^\]]*)\]\(/user_uploads/([^)\s]+)\)`)

// files keeps the files the messages link to (in the export's uploads/,
// by their path), of the messages not imported before.
func (thisRef *zulipImport) files(ctx context.Context, export vfs.FS, root string, batch []zulipMessage) (map[int64]zulipFiles, error) {
	kept := map[int64]zulipFiles{}
	for _, m := range batch {
		links := zulipUpload.FindAllStringSubmatch(m.Content, -1)
		if len(links) == 0 {
			continue
		}
		imported := false
		if err := thisRef.core.view(ctx, func(t *datasql.Tx) error {
			err := t.QueryRowContext(ctx, `SELECT 1 FROM messages WHERE device_id = 'import:zulip' AND client_msg_id = ?`, "zulip:"+strconv.FormatInt(m.ID, 10)).Scan(new(int))
			imported = err == nil
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}); err != nil {
			return nil, err
		}
		if imported {
			continue
		}
		these := zulipFiles{paths: map[string]bool{}}
		for _, link := range links {
			where, err := url.PathUnescape(link[2])
			if err != nil || these.paths[link[2]] || strings.Contains(where, "..") {
				continue
			}
			file, found, err := thisRef.core.keepImported(ctx, export, path.Join(root, "uploads", where), path.Base(where))
			if err != nil {
				return nil, err
			}
			if found {
				these.files = append(these.files, file)
				these.paths[link[2]] = true
			}
		}
		kept[m.ID] = these
	}
	return kept, nil
}

func (thisRef *zulipImport) message(ctx context.Context, t *tx, m zulipMessage, files zulipFiles) error {
	clientID := "zulip:" + strconv.FormatInt(m.ID, 10)
	var known string
	err := t.QueryRowContext(ctx, `SELECT id FROM messages WHERE device_id = 'import:zulip' AND client_msg_id = ?`, clientID).Scan(&known)
	if err == nil {
		return nil // imported before
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	author := thisRef.users[m.Sender]
	channelID, err := thisRef.channelOf(ctx, t, m)
	if err != nil {
		return err
	}
	if author == "" || channelID == "" {
		thisRef.report.Skipped++ // Zulip's own bots' (welcome-bot's), notes to self, where the export does not list
		return nil
	}
	channel, err := channelByID(ctx, t, channelID)
	if err != nil {
		return err
	}
	var topic chatapi.Topic
	if !channel.Direct {
		if topic, err = thisRef.topic(ctx, t, channel, m); err != nil {
			return err
		}
		if channel, err = channelByID(ctx, t, channelID); err != nil {
			return err
		}
	}
	// A link to a file attached is its name: the file is the message's.
	content := zulipUpload.ReplaceAllStringFunc(m.Content, func(link string) string {
		parts := zulipUpload.FindStringSubmatch(link)
		if files.paths[parts[2]] {
			return firstOf(strings.TrimSpace(parts[1]), path.Base(parts[2]))
		}
		return link
	})
	text := zulipText(content, thisRef.handles, thisRef.names)
	if strings.TrimSpace(text) == "" && len(files.files) == 0 {
		text = "(empty)"
	}
	seconds, fraction := math.Modf(m.DateSent)
	posted, err := t.postImported(ctx, channel, topic, author, "import:zulip", clientID, text, time.Unix(int64(seconds), int64(fraction*1e9)).UTC(),
		files.files...)
	if err != nil {
		return err
	}
	thisRef.report.Messages++
	thisRef.touched[channelID] = true
	for _, r := range thisRef.reactions[m.ID] {
		user, emoji := thisRef.users[r.User], zulipEmoji(r)
		if user == "" || emoji == "" {
			continue
		}
		if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO reactions (message_id, user_id, emoji, created) VALUES (?, ?, ?, ?)`,
			posted.ID, user, emoji, millis(posted.Created)); err != nil {
			return err
		}
		thisRef.report.Reactions++
	}
	return nil
}

// topic is a stream message's topic, by its name, made the first time.
func (thisRef *zulipImport) topic(ctx context.Context, t *tx, channel chatapi.Channel, m zulipMessage) (chatapi.Topic, error) {
	title := strings.TrimSpace(strings.ReplaceAll(m.Subject, "\n", " "))
	if title == "" {
		title = "general chat" // Zulip's name for the topic without one
	}
	if runes := []rune(title); len(runes) > 120 {
		title = string(runes[:119]) + "…"
	}
	key := channel.ID + "\x00" + strings.ToLower(title)
	if topic, ok := thisRef.topics[key]; ok {
		return topic, nil
	}
	topic, err := scanTopic(t.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE channel_id = ? AND title = ? COLLATE NOCASE AND root_id IS NULL`,
		channel.ID, title))
	if errors.Is(err, sql.ErrNoRows) {
		topic, err = t.makeTopic(ctx, Actor{UserID: thisRef.users[m.Sender]}, channel, title, "")
	}
	if err != nil {
		return topic, err
	}
	thisRef.topics[key] = topic
	return topic, nil
}

var (
	zulipMention     = regexp.MustCompile(`@(_?)\*\*([^*|]+)(?:\|(\d+))?\*\*`)
	zulipStreamLink  = regexp.MustCompile(`#\*\*([^*>]+)>([^*]+)\*\*`)
	zulipStreamOnly  = regexp.MustCompile(`#\*\*([^*]+)\*\*`)
	zulipGroupMarkup = regexp.MustCompile(`@_?\*([^*]+)\*`)
	zulipEveryone    = map[string]string{"all": "all", "everyone": "everyone", "stream": "channel", "channel": "channel", "topic": "here"}
)

// zulipText turns Zulip's markup into ours: @**Name** and @**Name|12**
// are @handle (a silent @_**Name** the name alone), @**all** @all,
// #**stream>topic** "#stream > topic", @*group* @group; a ```quote block
// is a > quote. The rest is Markdown, as ours.
func zulipText(text string, handles map[int64]string, names map[string]string) string {
	text = zulipMention.ReplaceAllStringFunc(text, func(m string) string {
		parts := zulipMention.FindStringSubmatch(m)
		silent, name := parts[1] != "", strings.TrimSpace(parts[2])
		if word, ok := zulipEveryone[strings.ToLower(name)]; ok && parts[3] == "" {
			return "@" + word
		}
		if silent {
			return name
		}
		if id, err := strconv.ParseInt(parts[3], 10, 64); err == nil && handles[id] != "" {
			return "@" + handles[id]
		}
		if handle := names[strings.ToLower(name)]; handle != "" {
			return "@" + handle
		}
		return "@" + handleOf(name)
	})
	text = zulipStreamLink.ReplaceAllString(text, "#$1 > $2")
	text = zulipStreamOnly.ReplaceAllString(text, "#$1")
	text = zulipGroupMarkup.ReplaceAllStringFunc(text, func(m string) string {
		return "@" + handleOf(zulipGroupMarkup.FindStringSubmatch(m)[1])
	})
	return zulipQuotes(text)
}

// zulipQuotes turns ```quote (or ~~~quote) blocks into > lines.
func zulipQuotes(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	fence := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case fence == "" && (trimmed == "```quote" || trimmed == "~~~quote"):
			fence = trimmed[:3]
		case fence != "" && trimmed == fence:
			fence = ""
		case fence != "":
			out = append(out, strings.TrimRight("> "+line, " "))
		default:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// zulipEmoji is a reaction as ours: a Unicode emoji itself (its code the
// code points, 1f44d or 1f468-200d-1f4bb), else :name:.
func zulipEmoji(r zulipReaction) string {
	if r.Type == "" || r.Type == "unicode_emoji" {
		var emoji []rune
		for _, code := range strings.Split(r.EmojiCode, "-") {
			point, err := strconv.ParseUint(code, 16, 32)
			if err != nil {
				emoji = nil
				break
			}
			emoji = append(emoji, rune(point))
		}
		if len(emoji) > 0 {
			return string(emoji)
		}
	}
	if r.EmojiName == "" {
		return ""
	}
	return ":" + r.EmojiName + ":"
}
