#!/usr/bin/env bash
# The bridges with the real programs: the server finds bin/bridge-fake
# beside it, a channel is bridged, the fake platform's events come in, a
# public reply goes out.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
E2E=${E2E_ROOT:-/tmp/cct-e2e}
ROOT=$E2E/bridgerun RUN=/tmp/ccbr-run
PIDS=()
cleanup() { kill "${PIDS[@]}" 2>/dev/null; wait 2>/dev/null; }
trap cleanup EXIT
rm -rf "$ROOT" "$RUN"; mkdir -p "$ROOT/platform" "$RUN/server" "$RUN/ana"; chmod -R 700 "$RUN"
cd "$REPO"
as() { local who=$1; shift; HOME=$ROOT/$who XDG_CONFIG_HOME=$ROOT/$who/c XDG_DATA_HOME=$ROOT/$who/d XDG_STATE_HOME=$ROOT/$who/s XDG_RUNTIME_DIR=$RUN/$who COMMS_CHAT_TEAMD_WEB=off "$@"; }
ANA=$(as server bin/comms-chat-team-server init --org Acme --handle ana --name "Ana" | sed -n 's/.*: //p' | tail -1)
as server bin/comms-chat-team-server serve > "$ROOT/server.log" 2>&1 & PIDS+=($!)
sleep 1
as ana bin/comms-chat-teamd setup --server "unix://$RUN/server/comms-chat-team-server/server.sock" --token="$ANA" >/dev/null
as ana bin/comms-chat-teamd serve > "$ROOT/ana.log" 2>&1 & PIDS+=($!)
sleep 1.5
as ana bin/comms-chat-teamd create-channel --name social
echo "== bridge it"
as server bin/comms-chat-team-server bridge add --channel social --connector bridge-fake --settings "folder=$ROOT/platform"
echo "== on the platform: the brand's post, a comment"
echo '{"kind":"post","id":"p1","author":{"id":"self","self":true},"text":"v2 is out"}' >> "$ROOT/platform/inbox.jsonl"
echo '{"kind":"comment","id":"c1","parent":"p1","author":{"id":"u1","handle":"alice","name":"Alice"},"text":"Does it import from v1?"}' >> "$ROOT/platform/inbox.jsonl"
sleep 7
as ana bin/comms-chat-teamd history --channel social
echo "== ana answers publicly in the post's topic"
as ana bin/comms-chat-teamd send --channel social --topic "v2 is out" --public --text "Yes, it does."
as ana bin/comms-chat-teamd send --channel social --topic "v2 is out" --text "internal: ping product about v1 import docs"
sleep 3
echo "-- the platform's outbox:"; cat "$ROOT/platform/outbox.jsonl"
as ana bin/comms-chat-teamd history --channel social
as server bin/comms-chat-team-server bridge list
echo "-- server log:"; cat "$ROOT/server.log"
