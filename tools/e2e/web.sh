#!/usr/bin/env bash
# The web UI end to end: a server, ana's client daemon and her web UI
# (comms-chat-team-wui) serving the page, bob's sending, and headless Chromium driving ana's page (web_cdp.mjs).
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
as bob env COMMS_CHAT_TEAMD_WEB=off bin/comms-chat-teamd serve > "$ROOT/bob.log" 2>&1 & PIDS+=($!)
as ana bin/comms-chat-team-wui --sign-in > "$ROOT/ana-wui.log" 2>&1 & PIDS+=($!)
sleep 2
for c in general random; do as ana bin/comms-chat-teamd create-channel --name $c >/dev/null; done
as ana bin/comms-chat-teamd create-channel --name support --topics required >/dev/null
sleep 1
bob join --channel general; bob join --channel random
bob send --channel general --text "hello from bob" >/dev/null
bob send --channel random --text "anyone for lunch?" >/dev/null
sleep 1
# A bridged channel over the fake platform (bin/bridge-fake, found beside the server).
mkdir -p "$ROOT/platform"
as ana bin/comms-chat-teamd create-channel --name social >/dev/null
as server bin/comms-chat-team-server bridge add --channel social --connector bridge-fake --settings "folder=$ROOT/platform" >/dev/null
echo '{"kind":"post","id":"p1","author":{"id":"self","self":true},"text":"v2 is out"}' >> "$ROOT/platform/inbox.jsonl"
echo '{"kind":"comment","id":"c1","parent":"p1","author":{"id":"u1","handle":"alice","name":"Alice"},"text":"Does it import from v1?"}' >> "$ROOT/platform/inbox.jsonl"
export PLATFORM="$ROOT/platform"
export IMAGE="$REPO/docs/screenshots/desktop.png"
URL=$(as ana bin/comms-chat-team-wui --sign-in link) # sign-in is off by default: on here, the launch link checked

echo "-- without a session the page and its WebSocket are refused; a launch link is good once:"
SPENT=$(as ana bin/comms-chat-teamd web)
node -e '
const status = async (url) => (await fetch(url, { redirect: "manual" })).status;
console.log("  the page, no session: " + (await status("http://127.0.0.1:7482/") === 401 ? "refused" : "SERVED (wrong)"));
const ws = new WebSocket("ws://127.0.0.1:7482/clients", { headers: { Origin: "http://127.0.0.1:7482" }, protocols: ["v1.app-plugin.goframework.io"] });
await new Promise((resolve) => { ws.onopen = () => { console.log("  the WebSocket, no session: OPENED (wrong)"); ws.close(); resolve(); }; ws.onerror = () => { console.log("  the WebSocket, no session: refused"); resolve(); }; });
console.log("  a link, first use: " + (await status(process.argv[1]) === 200 ? "signed in" : "REFUSED (wrong)"));
console.log("  the same link again: " + (await status(process.argv[1]) === 401 ? "refused" : "TAKEN (wrong)"));
' "$SPENT"

export MENTION_CMD="cd $REPO && HOME=$ROOT/bob XDG_CONFIG_HOME=$ROOT/bob/c XDG_DATA_HOME=$ROOT/bob/d XDG_STATE_HOME=$ROOT/bob/s XDG_RUNTIME_DIR=$RUN/bob COMMS_CHAT_TEAMD_WEB=off bin/comms-chat-teamd send --channel random --text '@ana are you joining? Table for six at noon.'"
export DM_CMD="cd $REPO && HOME=$ROOT/bob XDG_CONFIG_HOME=$ROOT/bob/c XDG_DATA_HOME=$ROOT/bob/d XDG_STATE_HOME=$ROOT/bob/s XDG_RUNTIME_DIR=$RUN/bob COMMS_CHAT_TEAMD_WEB=off bin/comms-chat-teamd dm --to ana --text \"yes, what's up?\""
export READ_CMD="cd $REPO && HOME=$ROOT/bob XDG_CONFIG_HOME=$ROOT/bob/c XDG_DATA_HOME=$ROOT/bob/d XDG_STATE_HOME=$ROOT/bob/s XDG_RUNTIME_DIR=$RUN/bob COMMS_CHAT_TEAMD_WEB=off bin/comms-chat-teamd history --channel general --read"
export MD_CMD="cd $REPO && HOME=$ROOT/bob XDG_CONFIG_HOME=$ROOT/bob/c XDG_DATA_HOME=$ROOT/bob/d XDG_STATE_HOME=$ROOT/bob/s XDG_RUNTIME_DIR=$RUN/bob COMMS_CHAT_TEAMD_WEB=off bin/comms-chat-teamd send --channel general --text '**bold** and \`go test\`, see https://example.com <b>raw</b>'"
node "$HERE/web_cdp.mjs" "$URL" "$ROOT/shots"
