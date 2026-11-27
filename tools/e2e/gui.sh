#!/usr/bin/env bash
# The web UI end to end: a server, ana's client daemon serving the page,
# bob's sending, and headless Chromium driving ana's page (web_cdp.mjs).
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
E2E=${E2E_ROOT:-/tmp/cct-e2e}
ROOT=$E2E/webrun RUN=/tmp/ccweb-run
PIDS=()
cleanup() { kill "${PIDS[@]}" 2>/dev/null; wait 2>/dev/null; }
trap cleanup EXIT
rm -rf "$ROOT" "$RUN"; mkdir -p "$ROOT/shots" "$RUN/server" "$RUN/ana" "$RUN/bob"; chmod -R 700 "$RUN"
cd "$REPO"
as() { local who=$1; shift; HOME=$ROOT/$who XDG_CONFIG_HOME=$ROOT/$who/c XDG_DATA_HOME=$ROOT/$who/d XDG_STATE_HOME=$ROOT/$who/s XDG_RUNTIME_DIR=$RUN/$who "$@"; }
bob() { as bob env COMMS_CHAT_TEAMD_WEB=off bin/comms-chat-teamd "$@"; }

ANA=$(as server bin/comms-chat-team-server init --org Acme --handle ana --name "Ana Ionescu" | sed -n 's/.*: //p' | tail -1)
BOB=$(as server bin/comms-chat-team-server user add --handle bob --name "Bob Smith" | sed -n 's/.*: //p' | tail -1)
as server bin/comms-chat-team-server serve > "$ROOT/server.log" 2>&1 & PIDS+=($!)
sleep 1
SOCK=unix://$RUN/server/comms-chat-team-server/server.sock
as ana bin/comms-chat-teamd setup --server "$SOCK" --token="$ANA" >/dev/null
bob setup --server "$SOCK" --token="$BOB" >/dev/null
as ana bin/comms-chat-teamd serve > "$ROOT/ana.log" 2>&1 & PIDS+=($!)
bob serve > "$ROOT/bob.log" 2>&1 & PIDS+=($!)
sleep 2
for c in general random; do as ana bin/comms-chat-teamd create-channel --name $c >/dev/null; done
as ana bin/comms-chat-teamd create-channel --name support --topics required >/dev/null
sleep 1
bob join --channel general; bob join --channel random
bob send --channel general --text "hello from bob" >/dev/null
bob send --channel random --text "anyone for lunch?" >/dev/null
sleep 1
bob send --channel general --text "Deploy is green, shipping at 5." >/dev/null; sleep 1

for look in dark light; do
	flag=""; [ $look = light ] && flag=--light
	as ana bin/comms-chat-team-gui --headless "$ROOT/shots/gui-$look.png" $flag 2>&1 | grep -v '^$'
done
