package core

import (
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// maxPending bounds the sign-ins begun and not finished that are kept at
// once (a provider's flows, passkeys' ceremonies): a client without a
// token may begin them, so they cost memory nobody vouched for.
const maxPending = 1024

// pending holds what a sign-in's first half leaves for its second, by a
// key the client is given, each taken once, until it expires.
type pending[T any] struct {
	lock  sync.Mutex
	items map[string]pendingItem[T]
}

type pendingItem[T any] struct {
	value   T
	expires time.Time
}

// put keeps value under key until expires; ErrTooManyTries while
// maxPending are kept that have not expired.
func (thisRef *pending[T]) put(key string, value T, expires time.Time) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.items == nil {
		thisRef.items = map[string]pendingItem[T]{}
	}
	if len(thisRef.items) >= maxPending {
		now := time.Now()
		for k, item := range thisRef.items {
			if now.After(item.expires) {
				delete(thisRef.items, k)
			}
		}
		if len(thisRef.items) >= maxPending {
			return chatapi.ErrTooManyTries
		}
	}
	thisRef.items[key] = pendingItem[T]{value: value, expires: expires}
	return nil
}

// take returns what key holds and forgets it: false when there is none,
// or it expired.
func (thisRef *pending[T]) take(key string) (T, bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	item, ok := thisRef.items[key]
	delete(thisRef.items, key)
	if !ok || time.Now().After(item.expires) {
		var zero T
		return zero, false
	}
	return item.value, true
}

// peek returns what key holds, keeping it: false when there is none, or it
// expired.
func (thisRef *pending[T]) peek(key string) (T, bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	item, ok := thisRef.items[key]
	if !ok || time.Now().After(item.expires) {
		var zero T
		return zero, false
	}
	return item.value, true
}
