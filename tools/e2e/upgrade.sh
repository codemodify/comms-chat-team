#!/usr/bin/env bash
# The org and ana's cache made by the binaries before kept events (OLD),
# then the new ones (NEW) over the same folders: ana's daemon follows on
# from the event its cache holds, with no snapshot, and gets what was
# written while it was away.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
E2E=${E2E_ROOT:-/tmp/cct-e2e}
S=$E2E
OLD=$S/oldbin
NEW=$REPO/bin
ROOT=$S/upgrade
RUN=/tmp/cct-run
rm -rf "$ROOT" "$RUN"; mkdir -p "$ROOT" "$RUN"; chmod 700 "$RUN"
as() {
	local who=$1; shift
	mkdir -p "$RUN/$who"; chmod 700 "$RUN/$who"
	HOME="$ROOT/$who" XDG_CONFIG_HOME="$ROOT/$who/config" XDG_DATA_HOME="$ROOT/$who/data" \
		XDG_STATE_HOME="$ROOT/$who/state" XDG_RUNTIME_DIR="$RUN/$who" "$@"
}
ANA=$(as server "$OLD/comms-chat-team-server" init --org Acme --handle ana --name Ana | sed -n 's/.*: //p' | tail -1)
SOCK="unix://$RUN/server/comms-chat-team-server/server.sock"
CL="unix://$RUN/ana/comms-chat-team/client.sock"
serve() { as server "$1/comms-chat-team-server" serve >> "$ROOT/server.log" 2>&1 & SERVER=$!; }
daemon() { as ana env COMMS_CHAT_TEAMD_WEB=off COMMS_CHAT_TEAMD_LISTEN="$CL" "$1/comms-chat-teamd" serve >> "$ROOT/ana.log" 2>&1 & ANAD=$!; }
ana() { local bin=$1; shift; as ana env COMMS_CHAT_TEAMD_LISTEN="$CL" "$bin/comms-chat-teamd" "$@"; }

echo "== old binaries"
serve "$OLD"; sleep 1
as ana "$OLD/comms-chat-teamd" setup --server "$SOCK" --token "$ANA"
daemon "$OLD"; sleep 2
ana "$OLD" create-channel --name general; sleep 1
ana "$OLD" send --channel general --text "before the upgrade"; sleep 1
kill $ANAD; wait $ANAD 2>/dev/null
kill $SERVER; wait $SERVER 2>/dev/null

echo "== the new binaries over the old org and cache"
serve "$NEW"; sleep 1
daemon "$NEW"; sleep 3
ana "$NEW" status
ana "$NEW" send --channel general --text "after the upgrade"; sleep 1
ana "$NEW" history --channel general
kill $ANAD; wait $ANAD 2>/dev/null
kill $SERVER; wait $SERVER 2>/dev/null
echo "== ana's cache and the server's log"
python3 -I - "$(find "$ROOT/ana" -name '*.db' | head -1)" "$(find "$ROOT/server" -name '*.db' | head -1)" <<'PY'
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
print("cache meta:", dict(r for r in c.execute("SELECT key, value FROM meta WHERE key LIKE 'lastEvent%'")))
print("cache updates by kind:", c.execute("SELECT kind, COUNT(*) FROM updates GROUP BY kind").fetchall())
s = sqlite3.connect(sys.argv[2])
print("server event_log:", s.execute("SELECT * FROM event_log").fetchall())
PY
echo "== ana's daemon's log"; cat "$ROOT/ana.log"
