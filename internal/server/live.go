package server

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	"goframework.io/app-spec/kit/clienthost"
)

// Live is what the server tells its clients as it happens, keeping none of
// it: who is there (the presence state, goframework.io's protocol states:
// every client has the newest at its connection and each change after),
// and who is typing (an event to a channel's members connected). Give its
// Connected and Disconnected to clienthost's ClientsConfig, the clients,
// once made, to Follow, and run Run beside them.
type Live struct {
	core    *core.Core
	now     func() time.Time
	clients atomic.Pointer[clienthost.Clients]

	lock     sync.Mutex
	away     map[string]map[uint64]bool // user -> their clients connected -> away
	quiet    map[string]bool            // users whose do-not-disturb holds
	presence map[string]chatapi.Presence
}

func newLive(c *core.Core) *Live {
	return &Live{core: c, now: time.Now, away: map[string]map[uint64]bool{}, quiet: map[string]bool{}, presence: map[string]chatapi.Presence{}}
}

// Follow tells clients from now on.
func (thisRef *Live) Follow(clients *clienthost.Clients) {
	thisRef.clients.Store(clients)
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.publishLocked()
}

// userOf is the user a client's identity names: "" for one signing in.
func userOf(identity string) string {
	user, device, found := strings.Cut(identity, "/")
	if !found || device == "" {
		return ""
	}
	return user
}

// Connected is ClientsConfig's: a device of the user's is there.
func (thisRef *Live) Connected(client *clienthost.Client) {
	user := userOf(client.Identity())
	if user == "" {
		return
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.away[user] == nil {
		thisRef.away[user] = map[uint64]bool{}
	}
	thisRef.away[user][client.ID()] = false
	thisRef.changedLocked()
}

// Disconnected is ClientsConfig's: that device is gone.
func (thisRef *Live) Disconnected(client *clienthost.Client, _ error) {
	user := userOf(client.Identity())
	if user == "" {
		return
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	delete(thisRef.away[user], client.ID())
	if len(thisRef.away[user]) == 0 {
		delete(thisRef.away, user)
	}
	thisRef.changedLocked()
}

// setAway says whether a client of the user's is away.
func (thisRef *Live) setAway(user string, client uint64, away bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if devices := thisRef.away[user]; devices != nil {
		if _, connected := devices[client]; connected {
			devices[client] = away
			thisRef.changedLocked()
		}
	}
}

// RefreshQuiet reads again whose do-not-disturb holds now.
func (thisRef *Live) RefreshQuiet(ctx context.Context) error {
	quiet, err := thisRef.core.Quiet(ctx, thisRef.now())
	if err != nil {
		return err
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.quiet = quiet
	thisRef.changedLocked()
	return nil
}

// Run reads who is quiet every minute (a do-not-disturb ends at its time),
// until ctx ends.
func (thisRef *Live) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		thisRef.RefreshQuiet(ctx)
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// stateOf is the user's presence state now.
func (thisRef *Live) stateOfLocked(user string) chatapi.PresenceState {
	devices := thisRef.away[user]
	switch {
	case len(devices) == 0:
		return chatapi.PresenceOffline
	case thisRef.quiet[user]:
		return chatapi.PresenceBusy
	}
	for _, away := range devices {
		if !away {
			return chatapi.PresenceOnline
		}
	}
	return chatapi.PresenceAway
}

// changedLocked works the users' presence out again, and tells the
// clients when it changed.
func (thisRef *Live) changedLocked() {
	changed := false
	users := map[string]bool{}
	for user := range thisRef.away {
		users[user] = true
	}
	for user := range thisRef.presence {
		users[user] = true
	}
	for user := range users {
		state := thisRef.stateOfLocked(user)
		was, known := thisRef.presence[user]
		switch {
		case state == chatapi.PresenceOffline:
			if known {
				delete(thisRef.presence, user)
				changed = true
			}
		case !known || was.State != state:
			thisRef.presence[user] = chatapi.Presence{UserID: user, State: state, Since: thisRef.now().UTC()}
			changed = true
		}
	}
	if changed {
		thisRef.publishLocked()
	}
}

// publishLocked sets the presence state for every client: SetState never
// waits, and under the lock the revisions follow the changes.
func (thisRef *Live) publishLocked() {
	clients := thisRef.clients.Load()
	if clients == nil {
		return
	}
	list := make([]chatapi.Presence, 0, len(thisRef.presence))
	for _, presence := range thisRef.presence {
		list = append(list, presence)
	}
	slices.SortFunc(list, func(a, b chatapi.Presence) int { return strings.Compare(a.UserID, b.UserID) })
	clients.SetState(chatapi.PresenceStateName, list)
}

// typing tells the members connected that someone is typing (their own
// other devices too: each UI leaves its own user out).
func (thisRef *Live) typing(typing chatapi.Typing, members []string) {
	clients := thisRef.clients.Load()
	if clients == nil {
		return
	}
	for _, client := range clients.Clients() {
		if user := userOf(client.Identity()); user != "" && slices.Contains(members, user) {
			client.Publish(chatapi.TypingEvent, typing)
		}
	}
}

// revoked ends the connections of a device signed out, each once the
// calls it is being answered have their answers (clienthost's
// CloseAfterReply, R385): the call that revoked it, perhaps on one of
// them, is answered first. ctx is that call's.
func (thisRef *Live) revoked(ctx context.Context, actor core.Actor) {
	clients := thisRef.clients.Load()
	if clients == nil {
		return
	}
	identity := Identity(actor)
	for _, client := range clients.Clients() {
		if client.Identity() == identity {
			client.CloseAfterReply(ctx)
		}
	}
}

// revokedUser ends the connections of every device of a user (one
// deactivated), as revoked does one device's.
func (thisRef *Live) revokedUser(ctx context.Context, userID string) {
	clients := thisRef.clients.Load()
	if clients == nil {
		return
	}
	for _, client := range clients.Clients() {
		if strings.HasPrefix(client.Identity(), userID+"/") {
			client.CloseAfterReply(ctx)
		}
	}
}
