package core

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	cbor "goframework.io/codecs-data-cbor"
	cose "goframework.io/cryptography-cose"
)

// testOrigin and testRPID are the passkeys' settings in the tests: the
// web UI of the user's machine.
const (
	testOrigin = "http://localhost:7482"
	testRPID   = "localhost"
)

// authenticator is the tests' own passkey (ES256), answering as a browser
// and an authenticator together would. auth-webauthn ships no test
// authenticator an application can import (ledger R76): this is the
// smallest one, attestation "none".
type authenticator struct {
	key       *ecdsa.PrivateKey
	id        []byte
	publicKey []byte // COSE_Key
	handle    []byte // the user handle it was made for
	count     uint32
}

func newAuthenticator(t *testing.T) *authenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	coseKey, err := cose.NewKey(cose.ES256, key.Public())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := coseKey.Encode()
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	rand.Read(id)
	return &authenticator{key: key, id: id, publicKey: encoded}
}

var b64 = base64.RawURLEncoding

// clientData is the browser's client data for a ceremony's options.
func clientData(t *testing.T, kind, options string) []byte {
	t.Helper()
	var parsed struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal([]byte(options), &parsed); err != nil || parsed.Challenge == "" {
		t.Fatalf("the options: %v, %s", err, options)
	}
	data, _ := json.Marshal(map[string]any{"type": kind, "challenge": parsed.Challenge, "origin": testOrigin, "crossOrigin": false})
	return data
}

// authData is the authenticator data: user present and verified, the
// credential attested when registering.
func (thisRef *authenticator) authData(attested bool) []byte {
	hash := sha256.Sum256([]byte(testRPID))
	flags := byte(0x01 | 0x04) // UP, UV
	if attested {
		flags |= 0x40 // AT
	}
	data := append(hash[:], flags)
	data = binary.BigEndian.AppendUint32(data, thisRef.count)
	if attested {
		data = append(data, make([]byte, 16)...) // AAGUID
		data = binary.BigEndian.AppendUint16(data, uint16(len(thisRef.id)))
		data = append(append(data, thisRef.id...), thisRef.publicKey...)
	}
	return data
}

// register answers a registration's options.
func (thisRef *authenticator) register(t *testing.T, options string) string {
	t.Helper()
	var parsed struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	json.Unmarshal([]byte(options), &parsed)
	thisRef.handle, _ = b64.DecodeString(parsed.User.ID)
	object, err := cbor.Encode(cbor.Map{{Key: "fmt", Value: "none"}, {Key: "attStmt", Value: cbor.Map{}}, {Key: "authData", Value: thisRef.authData(true)}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(thisRef.id), "rawId": b64.EncodeToString(thisRef.id), "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{"clientDataJSON": b64.EncodeToString(clientData(t, "webauthn.create", options)),
			"attestationObject": b64.EncodeToString(object), "transports": []string{"internal"}},
		"clientExtensionResults": map[string]any{"credProps": map[string]any{"rk": true}},
	})
	return string(data)
}

// signIn answers a sign-in's options, its count raised by step.
func (thisRef *authenticator) signIn(t *testing.T, options string, step uint32) string {
	t.Helper()
	thisRef.count += step
	client := clientData(t, "webauthn.get", options)
	authData := thisRef.authData(false)
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, authData...), hash[:]...))
	signature, err := thisRef.key.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(thisRef.id), "rawId": b64.EncodeToString(thisRef.id), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64.EncodeToString(client), "authenticatorData": b64.EncodeToString(authData),
			"signature": b64.EncodeToString(signature), "userHandle": b64.EncodeToString(thisRef.handle)},
		"clientExtensionResults": map[string]any{},
	})
	return string(data)
}

func newOrgWithPasskeys(t *testing.T) org {
	return newOrgWith(t, Options{Passkeys: &PasskeySettings{ID: testRPID, Name: "Acme", Origins: []string{testOrigin}}})
}

func TestPasskeys(t *testing.T) {
	o := newOrgWithPasskeys(t)
	ctx := context.Background()
	passkey := newAuthenticator(t)

	// Ana registers one while signed in.
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner))
	registered := must[chatapi.Passkey](t)(o.core.FinishPasskey(ctx, o.owner, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.register(t, start.Options), Name: "laptop"}))
	if registered.Name != "laptop" || registered.ID != b64.EncodeToString(passkey.id) {
		t.Fatalf("registered %+v", registered)
	}
	// A ceremony is good once.
	if _, err := o.core.FinishPasskey(ctx, o.owner, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.register(t, start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a ceremony again: %v", err)
	}
	// The same credential is not registered twice, to anyone.
	anas := passkey.handle
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.member))
	if _, err := o.core.FinishPasskey(ctx, o.member, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.register(t, start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a passkey registered twice: %v", err)
	}
	passkey.handle = anas
	// Nor finished by another user.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner))
	if _, err := o.core.FinishPasskey(ctx, o.member, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: newAuthenticator(t).register(t, start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("another user's ceremony: %v", err)
	}

	// A client without a token signs in with it, as ana.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	signedIn, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.signIn(t, start.Options, 1)}})
	if err != nil {
		t.Fatal(err)
	}
	if actor, err := o.core.Authenticate(ctx, signedIn.Token); err != nil || actor.UserID != o.owner.UserID {
		t.Fatalf("the new token: %+v, %v", actor, err)
	}
	// A registration's ceremony does not sign in.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.signIn(t, start.Options, 1)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a registration's ceremony signing in: %v", err)
	}
	// A count that goes back is refused (a copied authenticator?).
	passkey.count = 0
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.signIn(t, start.Options, 1)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a count gone back: %v", err)
	}
	passkey.count = 10
	// A passkey of nobody's is refused.
	stranger := newAuthenticator(t)
	stranger.handle = passkey.handle
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: stranger.signIn(t, start.Options, 1)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a passkey not registered: %v", err)
	}

	// With two-step sign-in on, the code is wanted after the passkey.
	key := turnTwoStepOn(t, o)
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	answer := chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.signIn(t, start.Options, 1)}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &answer}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("without the code: %v", err)
	}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Code: "000000", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong code: %v", err)
	}
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	answer = chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.signIn(t, start.Options, 1)}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &answer}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("without the code: %v", err)
	}
	*o.clock = o.clock.Add(60e9)
	code := must[string](t)(key.Code(*o.clock))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Code: code, Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony}}); err != nil {
		t.Fatalf("with the code: %v", err)
	}

	methods := must[chatapi.SignInMethods](t)(o.core.SignInMethods(ctx, o.owner))
	if !methods.PasskeysOn || len(methods.Passkeys) != 1 || methods.Passkeys[0].LastUsed.IsZero() || !methods.TwoStep || !methods.Password {
		t.Fatalf("the methods: %+v", methods)
	}
	// Removed, it signs in no one.
	if err := o.core.RemovePasskey(ctx, o.member, registered.ID); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("another user's passkey removed: %v", err)
	}
	if err := o.core.RemovePasskey(ctx, o.owner, registered.ID); err != nil {
		t.Fatal(err)
	}
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: passkey.signIn(t, start.Options, 1)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a passkey removed: %v", err)
	}
}

func TestPasskeysOff(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.BeginPasskey(ctx, nil); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("passkeys not set up: %v", err)
	}
	if _, err := Open(":memory:", Options{Passkeys: &PasskeySettings{ID: "example.com", Origins: []string{"http://example.com"}}}); err == nil {
		t.Fatal("an http origin that is not localhost was taken")
	}
}
