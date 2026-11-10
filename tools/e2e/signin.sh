#!/usr/bin/env bash
# Sign-in end to end over the real binaries: the admin sets bob a password,
# bob's daemon signs in with it, bob turns two-step sign-in on, and a second
# device of bob's signs in with the password and a recovery code.
set -u
trap 'kill $(jobs -p) 2>/dev/null' EXIT
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
E2E=${E2E_ROOT:-/tmp/cct-e2e}
BIN=$REPO/bin
ROOT=$E2E/signin
RUN=/tmp/cct-run
rm -rf "$ROOT" "$RUN"; mkdir -p "$ROOT" "$RUN"; chmod 700 "$RUN"
as() { local who=$1; shift; mkdir -p "$RUN/$who"; chmod 700 "$RUN/$who"
	HOME="$ROOT/$who" XDG_CONFIG_HOME="$ROOT/$who/config" XDG_DATA_HOME="$ROOT/$who/data" \
	XDG_STATE_HOME="$ROOT/$who/state" XDG_RUNTIME_DIR="$RUN/$who" "$@"; }
step() { echo; echo "== $*"; }
totp() { python3 -I -c '
import base64,hmac,hashlib,struct,time,sys
s=sys.argv[1].replace(" ","").upper(); s+="="*(-len(s)%8)
k=base64.b32decode(s); c=int(time.time())//30
h=hmac.new(k,struct.pack(">Q",c),hashlib.sha1).digest(); o=h[-1]&15
print("%06d"%((struct.unpack(">I",h[o:o+4])[0]&0x7fffffff)%1000000))' "$1"; }

step "server: init, add bob, set bob's password"
as server "$BIN/comms-chat-team-server" init --org Acme --handle ana --name Ana >/dev/null
as server "$BIN/comms-chat-team-server" user add --handle bob --name Bob >/dev/null
echo "correct horse" | as server "$BIN/comms-chat-team-server" user password --handle bob
SOCK="unix://$RUN/server/comms-chat-team-server/server.sock"
as server "$BIN/comms-chat-team-server" serve > "$ROOT/server.log" 2>&1 & SERVER=$!
sleep 1

step "bob: a wrong password, then setup --handle"
echo "wrong horse" | as bob "$BIN/comms-chat-teamd" setup --server "$SOCK" --handle bob --device laptop
echo "correct horse" | as bob "$BIN/comms-chat-teamd" setup --server "$SOCK" --handle bob --device laptop
grep -c '"token": "cct_' "$ROOT/bob/config/comms-chat-team/comms-chat-teamd.json" | sed 's/^/token saved: /'
as bob bash -c "COMMS_CHAT_TEAMD_WEB=off COMMS_CHAT_TEAMD_LISTEN=unix://$RUN/bob/comms-chat-team/client.sock $BIN/comms-chat-teamd serve" > "$ROOT/bob.log" 2>&1 & BOBD=$!
sleep 2
bob() { as bob env COMMS_CHAT_TEAMD_LISTEN="unix://$RUN/bob/comms-chat-team/client.sock" "$BIN/comms-chat-teamd" "$@"; }
bob status | head -2

step "bob: two-step on"
mkfifo "$ROOT/in"
bob two-step on < "$ROOT/in" > "$ROOT/two-step.out" 2>&1 & TWO=$!
exec 5> "$ROOT/in"
for _ in $(seq 50); do grep -q "type in the key: " "$ROOT/two-step.out" && break; sleep 0.2; done
KEY=$(sed -n 's/.*type in the key: //p' "$ROOT/two-step.out")
echo "(QR code shown: $(grep -c '█' "$ROOT/two-step.out") lines; key ${#KEY} characters)"
totp "$KEY" >&5; exec 5>&-
wait $TWO
sed -n '/^Two-step/,$p' "$ROOT/two-step.out" > "$ROOT/codes.out"
head -1 "$ROOT/codes.out"
RECOVERY=$(sed -n 2p "$ROOT/codes.out" | tr -d ' ')
echo "recovery codes: $(grep -c '^  ' "$ROOT/codes.out")"

step "bob's second device: password alone, then password + recovery code"
printf 'correct horse\n\n' | as bob2 "$BIN/comms-chat-teamd" setup --server "$SOCK" --handle bob --device phone
printf 'correct horse\n%s\n' "$RECOVERY" | as bob2 "$BIN/comms-chat-teamd" setup --server "$SOCK" --handle bob --device phone
printf 'correct horse\n%s\n' "$RECOVERY" | as bob3 "$BIN/comms-chat-teamd" setup --server "$SOCK" --handle bob --device tablet

step "bob: password change, two-step off"
printf 'correct horse\nbattery staple\n' | bob password
echo "correct horse" | bob two-step off
echo "battery staple" | bob two-step off
echo "battery staple" | as bob4 "$BIN/comms-chat-teamd" setup --server "$SOCK" --handle bob --device desk

step "server log"
cat "$ROOT/server.log"
kill $BOBD $SERVER 2>/dev/null; wait 2>/dev/null
echo; echo done
