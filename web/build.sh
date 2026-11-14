#!/bin/sh
# Builds the web UI's page into ../internal/webui/frontend, which the client
# daemon embeds: index.html as it is, src/main.ts bundled into app.js.
# Needs tsc and esbuild; goframework.io's TypeScript client is taken from
# the workspace ($GOFRAMEWORK, by default ~/go/src/goframework.io) until it
# is published. src/clientapi.ts is generated: go generate ./clientapi.
set -eu
cd "$(dirname "$0")"
GOFRAMEWORK="${GOFRAMEWORK:-$HOME/go/src/goframework.io}"
client="$GOFRAMEWORK/app-client-typescript/src/index.ts"
[ -f "$client" ] || { echo "build.sh: no $client (set GOFRAMEWORK)" >&2; exit 1; }
tsc -p tsconfig.json
# No --sourcemap: the shipped page carries no source map.
esbuild src/main.ts --bundle --format=esm --target=es2022 \
	--alias:app-client-typescript="$client" \
	--minify \
	--outfile=../internal/webui/frontend/app.js
cp index.html ../internal/webui/frontend/index.html
