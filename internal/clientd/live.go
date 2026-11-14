package clientd

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"goframework.io/app-spec/kit/clienthost"
)

// live is what the daemon passes on to its UIs as it happens, keeping
// none of it: the server's presence state, who is typing (each for
// chatapi.TypingFor unless said again), and whether this device is away.
type live struct {
	lock     sync.Mutex
	presence []chatapi.Presence
	typing   map[chatapi.Typing]time.Time // until when each holds
	uis      int                          // the UIs connected
	away     bool                         // the user said so
	me       string                       // the user, whose own typing is left out
}

func (thisRef *live) init() { thisRef.typing = map[chatapi.Typing]time.Time{} }

func (thisRef *live) setPresence(list []chatapi.Presence) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.presence = list
}

func (thisRef *live) clearTyping() {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	clear(thisRef.typing)
}

// isAway reports whether this device is away: the user said so, or no UI
// is connected.
func (thisRef *live) isAway() bool {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.away || thisRef.uis <= 0
}

// states are the presence and the typing as the UIs are given them, the
// typing that ended by now dropped.
func (thisRef *live) states(now time.Time) ([]chatapi.Presence, []chatapi.Typing) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	presence := append([]chatapi.Presence{}, thisRef.presence...)
	typing := []chatapi.Typing{}
	for who, until := range thisRef.typing {
		if !now.Before(until) {
			delete(thisRef.typing, who)
			continue
		}
		typing = append(typing, who)
	}
	slices.SortFunc(typing, func(a, b chatapi.Typing) int {
		return strings.Compare(a.ChannelID+"\x00"+a.TopicID+"\x00"+a.UserID, b.ChannelID+"\x00"+b.TopicID+"\x00"+b.UserID)
	})
	return presence, typing
}

// publishLive gives every UI the presence and the typing now.
func (thisRef *Daemon) publishLive() {
	thisRef.lock.Lock()
	woken := append([]*clienthost.Clients{}, thisRef.woken...)
	thisRef.lock.Unlock()
	for _, clients := range woken {
		thisRef.publishLiveTo(clients)
	}
}

func (thisRef *Daemon) publishLiveTo(clients *clienthost.Clients) {
	presence, typing := thisRef.live.states(thisRef.options.Now())
	clients.SetState(chatapi.PresenceStateName, presence)
	clients.SetState(clientapi.TypingStateName, typing)
}

// takePresence takes the server's presence state.
func (thisRef *Daemon) takePresence(_ context.Context, list []chatapi.Presence) {
	thisRef.live.setPresence(list)
	thisRef.publishLive()
}

// takeTyping takes someone's typing, not the user's own, for TypingFor;
// the UIs are told again when it ends.
func (thisRef *Daemon) takeTyping(ctx context.Context, typing chatapi.Typing) {
	thisRef.live.lock.Lock()
	me := thisRef.live.me
	thisRef.live.lock.Unlock()
	if me == "" {
		if user, err := thisRef.cache.me(ctx); err == nil {
			me = user.ID
			thisRef.live.lock.Lock()
			thisRef.live.me = me
			thisRef.live.lock.Unlock()
		}
	}
	if typing.UserID == "" || typing.UserID == me || typing.ChannelID == "" {
		return
	}
	thisRef.live.lock.Lock()
	thisRef.live.typing[typing] = thisRef.options.Now().Add(chatapi.TypingFor)
	thisRef.live.lock.Unlock()
	thisRef.publishLive()
	time.AfterFunc(chatapi.TypingFor+50*time.Millisecond, func() {
		if !thisRef.closing.Load() {
			thisRef.publishLive()
		}
	})
}

// uiCame counts a UI connected (+1) or gone (-1), and tells the server
// when this device became away or came back.
func (thisRef *Daemon) uiCame(change int) {
	was := thisRef.live.isAway()
	thisRef.live.lock.Lock()
	thisRef.live.uis += change
	thisRef.live.lock.Unlock()
	thisRef.tellAway(was)
}

// tellAway tells the server whether this device is away, when that
// changed from was.
func (thisRef *Daemon) tellAway(was bool) {
	away := thisRef.live.isAway()
	if away == was {
		return
	}
	if server, ok := thisRef.online(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		server.SetAway(ctx, away)
	}
}

func (thisRef *Daemon) SetAway(_ context.Context, away bool) error {
	was := thisRef.live.isAway()
	thisRef.live.lock.Lock()
	thisRef.live.away = away
	thisRef.live.lock.Unlock()
	thisRef.tellAway(was)
	return nil
}

func (thisRef *Daemon) Typing(ctx context.Context, typing chatapi.Typing) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.Typing(ctx, typing) })
}
