#!/usr/bin/env bash
# End-to-end run of the real binaries: a server, and a client daemon for
# ana and one for bob, each in a home of its own. The server goes away and
# comes back in the middle.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
E2E=${E2E_ROOT:-/tmp/cct-e2e}
BIN=$REPO/bin
ROOT=$E2E/e2e
RUN=/tmp/cct-run
rm -rf "$ROOT" "$RUN"; mkdir -p "$ROOT" "$RUN"; chmod 700 "$RUN"

as() { # as <who> <command...>: run with that person's own folders
	local who=$1; shift
	mkdir -p "$RUN/$who"; chmod 700 "$RUN/$who"
	HOME="$ROOT/$who" XDG_CONFIG_HOME="$ROOT/$who/config" XDG_DATA_HOME="$ROOT/$who/data" \
		XDG_STATE_HOME="$ROOT/$who/state" XDG_RUNTIME_DIR="$RUN/$who" "$@"
}
step() { echo; echo "== $*"; }

step "server: init the org, add bob"
ANA=$(as server "$BIN/comms-chat-team-server" init --org Acme --handle ana --name Ana | sed -n 's/.*: //p' | tail -1)
BOB=$(as server "$BIN/comms-chat-team-server" user add --handle bob --name Bob | sed -n 's/.*: //p' | tail -1)
echo "tokens: ana ${ANA:0:6}…, bob ${BOB:0:6}…"
SOCK="unix://$RUN/server/comms-chat-team-server/server.sock"

as server "$BIN/comms-chat-team-server" serve > "$ROOT/server.log" 2>&1 &
SERVER=$!
sleep 1

step "client daemons: setup and serve (ana and bob)"
as ana "$BIN/comms-chat-teamd" setup --server "$SOCK" --token "$ANA"
as bob "$BIN/comms-chat-teamd" setup --server "$SOCK" --token "$BOB"
# each listens on its own loopback port for its web UI
as ana bash -c "COMMS_CHAT_TEAMD_LISTEN=unix://$RUN/ana/comms-chat-team/client.sock,ws://127.0.0.1:7491/clients $BIN/comms-chat-teamd serve" > "$ROOT/ana.log" 2>&1 &
ANAD=$!
as bob bash -c "COMMS_CHAT_TEAMD_WEB=off COMMS_CHAT_TEAMD_LISTEN=unix://$RUN/bob/comms-chat-team/client.sock,ws://127.0.0.1:7492/clients $BIN/comms-chat-teamd serve" > "$ROOT/bob.log" 2>&1 &
BOBD=$!
sleep 2
ana() { as ana env COMMS_CHAT_TEAMD_LISTEN="unix://$RUN/ana/comms-chat-team/client.sock" "$BIN/comms-chat-teamd" "$@"; }
bob() { as bob env COMMS_CHAT_TEAMD_LISTEN="unix://$RUN/bob/comms-chat-team/client.sock" "$BIN/comms-chat-teamd" "$@"; }

ana status

step "ana makes #general and #support (topics required); bob watches"
ana create-channel --name general
ana create-channel --name support --topics required
sleep 1
bob join --channel general
bob watch > "$ROOT/bob-watch.log" 2>&1 &
WATCH=$!
sleep 1
ana send --channel general --text "hello from ana"
ana send --channel support --topic "Login fails" --text "since 9:00"
ana send --channel support --text "no topic: refused"
sleep 1
ana status
bob status

step "the server goes away"
kill -TERM $SERVER; wait $SERVER 2>/dev/null
sleep 1
ana status
ana send --channel general --text "written while the server was away"
ana history --channel general

step "the server comes back"
as server "$BIN/comms-chat-team-server" serve >> "$ROOT/server.log" 2>&1 &
SERVER=$!
sleep 5
ana status
ana history --channel general

step "what bob's watch saw"
cat "$ROOT/bob-watch.log"

step "logs"
echo "-- server"; cat "$ROOT/server.log"
echo "-- ana's daemon"; cat "$ROOT/ana.log"

kill $WATCH $ANAD $BOBD $SERVER 2>/dev/null
wait 2>/dev/null
echo; echo "done"
