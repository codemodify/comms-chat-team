#!/usr/bin/env bash
# bridge-feed with the real programs: a feed served on localhost, a
# channel bridged to it, its entries as topics, a public reply refused.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
E2E=${E2E_ROOT:-/tmp/cct-e2e}
ROOT=$E2E/feedrun RUN=/tmp/ccfd-run
PIDS=()
cleanup() { kill "${PIDS[@]}" 2>/dev/null; wait 2>/dev/null; }
trap cleanup EXIT
rm -rf "$ROOT" "$RUN"; mkdir -p "$ROOT/www" "$RUN/server" "$RUN/ana"; chmod -R 700 "$RUN"
cat > "$ROOT/www/feed.atom" <<'X'
<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Acme releases</title>
<entry><id>v2</id><title>v2 is out</title><link href="https://acme.example/v2"/><updated>2026-11-02T10:00:00Z</updated><summary>Faster &amp; smaller.</summary></entry>
</feed>
X
python3 -m http.server 18481 --bind 127.0.0.1 --directory "$ROOT/www" >/dev/null 2>&1 & PIDS+=($!)
cd "$REPO"
as() { local who=$1; shift; HOME=$ROOT/$who XDG_CONFIG_HOME=$ROOT/$who/c XDG_DATA_HOME=$ROOT/$who/d XDG_STATE_HOME=$ROOT/$who/s XDG_RUNTIME_DIR=$RUN/$who COMMS_CHAT_TEAMD_WEB=off "$@"; }
ANA=$(as server bin/comms-chat-team-server init --org Acme --handle ana --name "Ana" | sed -n 's/.*: //p' | tail -1)
as server bin/comms-chat-team-server serve > "$ROOT/server.log" 2>&1 & PIDS+=($!)
sleep 1
as ana bin/comms-chat-teamd setup --server "unix://$RUN/server/comms-chat-team-server/server.sock" --token="$ANA" >/dev/null
as ana bin/comms-chat-teamd serve > "$ROOT/ana.log" 2>&1 & PIDS+=($!)
sleep 1.5
as ana bin/comms-chat-teamd create-channel --name releases
as server bin/comms-chat-team-server bridge add --channel releases --connector bridge-feed --settings "url=http://127.0.0.1:18481/feed.atom,poll=2"
sleep 6
as ana bin/comms-chat-teamd history --channel releases
echo "== a public reply"
as ana bin/comms-chat-teamd send --channel releases --topic "v2 is out" --public --text "Nice."
sleep 4
as ana bin/comms-chat-teamd history --channel releases
as server bin/comms-chat-team-server bridge list
echo "-- server log:"; tail -5 "$ROOT/server.log"
