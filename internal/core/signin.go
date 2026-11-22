package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	password "goframework.io/auth-password"
	totp "goframework.io/auth-totp"
	"goframework.io/resilience"
)

// MinPassword is the fewest characters a password may have (NIST SP
// 800-63B's eight).
const MinPassword = chatapi.MinPassword

// Sign-in tries: a handle may fail tryBurst times at once, then once each
// trySpacing seconds (a wrong password, or a wrong two-step code); the
// server takes serverBurst tries at once, serverRate a second, right or
// wrong (each costs a password's hash).
const (
	tryBurst    = 5
	trySpacing  = 12.0
	serverBurst = 50
	serverRate  = 10.0
	keptLimits  = 10000 // handles whose tries are counted at once
)

// tries throttles sign-ins, by handle and in all.
type tries struct {
	lock    sync.Mutex
	handles map[string]*resilience.Limiter
	all     *resilience.Limiter
}

func newTries() *tries {
	return &tries{handles: map[string]*resilience.Limiter{}, all: resilience.NewLimiter(serverRate, serverBurst)}
}

// allow says whether name may try now: the server takes a try, and name
// has failures left.
func (thisRef *tries) allow(name string) bool {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.limiter(name).Tokens() >= 1 && thisRef.all.Allow()
}

// server says whether the server takes a try now, of a sign-in that names
// no handle (a provider's, a passkey's).
func (thisRef *tries) server() bool {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.all.Allow()
}

// failed counts a failed try of name's.
func (thisRef *tries) failed(name string) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.limiter(name).Allow()
}

func (thisRef *tries) limiter(name string) *resilience.Limiter {
	limiter, ok := thisRef.handles[name]
	if !ok {
		if len(thisRef.handles) >= keptLimits {
			// Forget the handles whose tries are back to full: they would
			// start full anyway.
			for name, l := range thisRef.handles {
				if l.Tokens() >= tryBurst {
					delete(thisRef.handles, name)
				}
			}
		}
		limiter = resilience.NewLimiter(1/trySpacing, tryBurst)
		thisRef.handles[name] = limiter
	}
	return limiter
}

// secrets are what a user signs in with: key and pending opened (the
// otpauth:// URIs), storedPending as stored (sealed), for a compare-and-set.
type secrets struct {
	password, key, recovery, pending string
	storedPending                    string
	step                             int64
}

func (thisRef *Core) secretsOf(ctx context.Context, q querier, userID string) (secrets, error) {
	var s secrets
	err := q.QueryRowContext(ctx, `SELECT password, totp_key, totp_step, recovery, totp_pending FROM users WHERE id = ?`, userID).
		Scan(&s.password, &s.key, &s.step, &s.recovery, &s.storedPending)
	if err != nil {
		return s, notFound(err, "user")
	}
	if s.key, err = openFor(thisRef.sealer, userID, s.key); err != nil {
		return s, err
	}
	s.pending, err = openFor(thisRef.sealer, userID, s.storedPending)
	return s, err
}

// SignIn proves a user by their password, and their authenticator app's
// code (or a recovery code) when two-step sign-in is on, and adds a device
// of theirs, returning its token.
func (thisRef *Core) SignIn(ctx context.Context, in chatapi.SignIn) (chatapi.SignedIn, error) {
	switch {
	case in.With != nil && in.Passkey != nil:
		return chatapi.SignedIn{}, invalid("a provider's sign-in or a passkey's, not both")
	case in.With != nil:
		return thisRef.signInWith(ctx, in)
	case in.Passkey != nil:
		return thisRef.signInWithPasskey(ctx, in)
	}
	handle := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Handle), "@"))
	if !thisRef.tries.allow(handle) {
		return chatapi.SignedIn{}, chatapi.ErrTooManyTries
	}
	signedIn, err := thisRef.signIn(ctx, handle, in)
	if errors.Is(err, chatapi.ErrSignIn) {
		thisRef.tries.failed(handle)
	}
	return signedIn, err
}

func (thisRef *Core) signIn(ctx context.Context, handle string, in chatapi.SignIn) (chatapi.SignedIn, error) {
	user, err := userByHandle(ctx, thisRef.db, handle)
	var s secrets
	if err == nil {
		s, err = thisRef.secretsOf(ctx, thisRef.db, user.ID)
	}
	if errors.Is(err, chatapi.ErrNotFound) || (err == nil && (user.Deactivated || s.password == "")) {
		// The same work as for a user who has a password: the time does
		// not tell who does.
		thisRef.passwords.VerifyMissing(ctx, in.Password)
		return chatapi.SignedIn{}, chatapi.ErrSignIn
	}
	if err != nil {
		return chatapi.SignedIn{}, err
	}
	ok, rehash, err := thisRef.passwords.Verify(ctx, in.Password, s.password)
	if errors.Is(err, password.ErrTooLong) || (err == nil && !ok) {
		return chatapi.SignedIn{}, chatapi.ErrSignIn
	}
	if err != nil {
		return chatapi.SignedIn{}, err
	}
	if s.key != "" {
		if strings.TrimSpace(in.Code) == "" {
			return chatapi.SignedIn{}, chatapi.ErrCodeNeeded
		}
		if err := thisRef.useCode(ctx, user.ID, s, in.Code); err != nil {
			return chatapi.SignedIn{}, err
		}
	}
	var token string
	err = thisRef.update(ctx, func(t *tx) error {
		if rehash {
			// Made under another policy, or by another system: stored
			// again as this server hashes now, while the password is here.
			if again, err := thisRef.passwords.Hash(ctx, in.Password); err == nil {
				if _, err := t.ExecContext(ctx, `UPDATE users SET password = ? WHERE id = ? AND password = ?`, again, user.ID, s.password); err != nil {
					return err
				}
			}
		}
		token, err = t.addDevice(ctx, user.ID, in.Device)
		return err
	})
	if err != nil {
		return chatapi.SignedIn{}, err
	}
	return chatapi.SignedIn{Token: token, User: user}, nil
}

// admit finishes the sign-in of the user a provider or a passkey proved:
// refused when they are deactivated; then their two-step code, when it is
// on (asked for with ErrCodeNeeded, once codeNeeded kept the proof for
// the sign-in that brings it), unless codeNeeded is nil (a passkey, two
// steps on its own); then a device of theirs.
func (thisRef *Core) admit(ctx context.Context, userID string, in chatapi.SignIn, codeNeeded func(chatapi.User) error) (chatapi.SignedIn, error) {
	user, err := userByID(ctx, thisRef.db, userID)
	if errors.Is(err, chatapi.ErrNotFound) || (err == nil && user.Deactivated) {
		return chatapi.SignedIn{}, chatapi.ErrSignIn
	}
	if err != nil {
		return chatapi.SignedIn{}, err
	}
	s, err := thisRef.secretsOf(ctx, thisRef.db, user.ID)
	if err != nil {
		return chatapi.SignedIn{}, err
	}
	if s.key != "" && codeNeeded != nil {
		if strings.TrimSpace(in.Code) == "" {
			if err := codeNeeded(user); err != nil {
				return chatapi.SignedIn{}, err
			}
			return chatapi.SignedIn{}, chatapi.ErrCodeNeeded
		}
		if !thisRef.tries.allow("user:" + user.ID) {
			return chatapi.SignedIn{}, chatapi.ErrTooManyTries
		}
		if err := thisRef.useCode(ctx, user.ID, s, in.Code); err != nil {
			if errors.Is(err, chatapi.ErrSignIn) {
				thisRef.tries.failed("user:" + user.ID)
			}
			return chatapi.SignedIn{}, err
		}
	}
	var token string
	err = thisRef.update(ctx, func(t *tx) error {
		token, err = t.addDevice(ctx, user.ID, in.Device)
		return err
	})
	if err != nil {
		return chatapi.SignedIn{}, err
	}
	return chatapi.SignedIn{Token: token, User: user}, nil
}

// useCode takes a code of the user's authenticator app, or one of their
// recovery codes, each good once: the step or the codes left are stored
// only if no other sign-in stored them first.
func (thisRef *Core) useCode(ctx context.Context, userID string, s secrets, code string) error {
	key, err := totp.ParseURI(s.key)
	if err != nil {
		return fmt.Errorf("core: the user's two-step key: %w", err)
	}
	if step, err := key.Verify(code, thisRef.now(), s.step); err == nil {
		return thisRef.compareAndSet(ctx, `UPDATE users SET totp_step = ? WHERE id = ? AND totp_step = ?`, step, userID, s.step)
	}
	left, err := totp.UseRecoveryCode(ctx, s.recovery, code)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return chatapi.ErrSignIn
	}
	return thisRef.compareAndSet(ctx, `UPDATE users SET recovery = ? WHERE id = ? AND recovery = ?`, left, userID, s.recovery)
}

// compareAndSet runs an update that changes one row only if it is as it
// was read: none changed is another sign-in's use of the same code.
func (thisRef *Core) compareAndSet(ctx context.Context, query string, args ...any) error {
	return thisRef.update(ctx, func(t *tx) error {
		result, err := t.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return chatapi.ErrSignIn
		}
		return nil
	})
}

// SetPassword sets the actor's password; current must be the one they have,
// if they have one, else a passkey of theirs proves it is them, if they
// have one.
func (thisRef *Core) SetPassword(ctx context.Context, actor Actor, change chatapi.PasswordChange) error {
	if err := thisRef.reauthenticate(ctx, actor, chatapi.Reauth{Password: change.Current, Passkey: change.Passkey}); err != nil {
		return err
	}
	return thisRef.storePassword(ctx, actor.UserID, change.New)
}

// reauthenticate proves again that actor is the user, before a change to
// how they sign in: their password when they have one; else, when they
// have passkeys, one of them (a ceremony BeginPasskeyCheck began); else
// nothing (a user an admin made, signed in by the admin's token, has
// nothing to prove it with).
func (thisRef *Core) reauthenticate(ctx context.Context, actor Actor, reauth chatapi.Reauth) error {
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return err
	}
	if s.password != "" {
		return thisRef.checkPassword(ctx, actor, s, reauth.Password)
	}
	count, err := passkeyCount(ctx, thisRef.db, actor.UserID)
	if err != nil || count == 0 {
		return err
	}
	if reauth.Passkey == nil {
		return fmt.Errorf("%w: you have no password: prove it is you with one of your passkeys", chatapi.ErrForbidden)
	}
	return thisRef.checkPasskey(ctx, actor, *reauth.Passkey)
}

// checkPassword checks that pw is actor's password, as s holds it.
func (thisRef *Core) checkPassword(ctx context.Context, actor Actor, s secrets, pw string) error {
	if !thisRef.tries.allow("user:" + actor.UserID) {
		return chatapi.ErrTooManyTries
	}
	if ok, _, err := thisRef.passwords.Verify(ctx, pw, s.password); s.password == "" || err != nil || !ok {
		thisRef.tries.failed("user:" + actor.UserID)
		return fmt.Errorf("%w: the password is not right", chatapi.ErrForbidden)
	}
	return nil
}

// RemovePassword removes actor's password, given it, when they hold
// MinPasskeys passkeys at least: they then sign in with those (or a linked
// provider). Two-step sign-in stays as it was: a provider's sign-in still
// asks the code, and turning it off needs a password set again.
func (thisRef *Core) RemovePassword(ctx context.Context, actor Actor, pw string) error {
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return err
	}
	if s.password == "" {
		return invalid("you have no password")
	}
	if err := thisRef.checkPassword(ctx, actor, s, pw); err != nil {
		return err
	}
	return thisRef.update(ctx, func(t *tx) error {
		count, err := passkeyCount(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		if count < MinPasskeys {
			return invalid("a password is removed only when you hold %d passkeys at least (you have %d): add them first", MinPasskeys, count)
		}
		result, err := t.ExecContext(ctx, `UPDATE users SET password = '' WHERE id = ? AND password = ?`, actor.UserID, s.password)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return invalid("the password changed meanwhile: try again")
		}
		return nil
	})
}

// ResetPassword sets the password of the user with the handle given,
// without the current one: the admin's, from the server's command line.
func (thisRef *Core) ResetPassword(ctx context.Context, handle, newPassword string) error {
	user, err := userByHandle(ctx, thisRef.db, handle)
	if err != nil {
		return err
	}
	return thisRef.storePassword(ctx, user.ID, newPassword)
}

func (thisRef *Core) storePassword(ctx context.Context, userID, newPassword string) error {
	if utf8.RuneCountInString(newPassword) < MinPassword {
		return invalid("a password needs %d characters at least", MinPassword)
	}
	stored, err := thisRef.passwords.Hash(ctx, newPassword)
	if errors.Is(err, password.ErrTooLong) {
		return invalid("the password is too long")
	}
	if err != nil {
		return err
	}
	return thisRef.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `UPDATE users SET password = ? WHERE id = ?`, stored, userID)
		return err
	})
}

// StartTwoStep makes a key for the actor's authenticator app, kept until
// ConfirmTwoStep turns it on.
func (thisRef *Core) StartTwoStep(ctx context.Context, actor Actor) (chatapi.TwoStepKey, error) {
	user, err := userByID(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return chatapi.TwoStepKey{}, err
	}
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return chatapi.TwoStepKey{}, err
	}
	if s.password == "" {
		return chatapi.TwoStepKey{}, invalid("set a password first")
	}
	org, err := orgOf(ctx, thisRef.db)
	if err != nil {
		return chatapi.TwoStepKey{}, err
	}
	// The app shows the issuer and the account; neither may hold a colon.
	issuer := strings.TrimSpace(strings.ReplaceAll(org.Name, ":", " "))
	if issuer == "" {
		issuer = "comms-chat-team"
	}
	key, err := totp.NewKey(issuer, "@"+user.Handle)
	if err != nil {
		return chatapi.TwoStepKey{}, err
	}
	err = thisRef.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `UPDATE users SET totp_pending = ? WHERE id = ?`, sealFor(thisRef.sealer, actor.UserID, key.URI()), actor.UserID)
		return err
	})
	return chatapi.TwoStepKey{URI: key.URI(), Secret: key.SecretText()}, err
}

// RecoveryCodes is how many recovery codes turning two-step sign-in on
// gives.
const RecoveryCodes = 10

// ConfirmTwoStep turns two-step sign-in on with the key StartTwoStep made,
// given a code of it, and returns the recovery codes.
func (thisRef *Core) ConfirmTwoStep(ctx context.Context, actor Actor, code string) ([]string, error) {
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return nil, err
	}
	if s.pending == "" {
		return nil, invalid("no two-step key begun: start again")
	}
	key, err := totp.ParseURI(s.pending)
	if err != nil {
		return nil, err
	}
	if !thisRef.tries.allow("user:" + actor.UserID) {
		return nil, chatapi.ErrTooManyTries
	}
	step, err := key.Verify(code, thisRef.now(), 0)
	if err != nil {
		thisRef.tries.failed("user:" + actor.UserID)
		return nil, fmt.Errorf("%w: not the app's code", chatapi.ErrInvalid)
	}
	codes, stored, err := totp.NewRecoveryCodes(ctx, RecoveryCodes)
	if err != nil {
		return nil, err
	}
	err = thisRef.compareAndSet(ctx, `UPDATE users SET totp_key = totp_pending, totp_pending = '', totp_step = ?, recovery = ? WHERE id = ? AND totp_pending = ?`,
		step, stored, actor.UserID, s.storedPending)
	if errors.Is(err, chatapi.ErrSignIn) {
		return nil, invalid("the two-step key changed meanwhile: start again")
	}
	return codes, err
}

// StopTwoStep turns two-step sign-in off, given the actor's password.
func (thisRef *Core) StopTwoStep(ctx context.Context, actor Actor, pw string) error {
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return err
	}
	if err := thisRef.checkPassword(ctx, actor, s, pw); err != nil {
		return err
	}
	return thisRef.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `UPDATE users SET totp_key = '', totp_step = 0, recovery = '', totp_pending = '' WHERE id = ?`, actor.UserID)
		return err
	})
}
