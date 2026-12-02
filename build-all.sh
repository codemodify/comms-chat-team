#!/bin/sh
# build-all.sh: comms-chat-team's release build (appkatalog's spec, 8.1): every
# program of appkatalog-app.json for every platform of this release into
# dist/<os>-<arch>/bin/ (.exe on Windows), as the packager takes them.
#
#   ./build-all.sh                         every platform
#   PLATFORMS="linux/amd64" ./build-all.sh  some of them
#
# Against the goframework workspace (go.work) offline by default; a release
# against a published goframework sets GOWORK=off and GOPROXY. Each line
# below is dir|program|package|tags|flags, as goframework.io's
# tools/footprint-apps.json lists the release programs: windowsgui adds
# -H windowsgui on Windows (no console window), cgo builds with cgo, which
# only the machine's own platform can do here: the others are said, not
# hidden. It ends with the list of what did not build, and fails then.
set -u
cd "$(dirname "$0")"
here=$(pwd)
platforms=${PLATFORMS:-"linux/amd64 linux/arm64 windows/amd64 windows/arm64 freebsd/amd64 darwin/amd64 darwin/arm64"}
export GOPROXY="${GOPROXY:-off}" GOFLAGS="${GOFLAGS:+$GOFLAGS }-trimpath"
# The version (the owner, 2026-12-02: every app's is its release's date,
# yyyy.mm.dd): VERSION, set here into each program's version variable,
# the one place; "dev" without it. VERSION=2026.12.02 ./build-all.sh
VERSION=${VERSION:-dev}
xversion="-X main.Version=$VERSION -X github.com/codemodify/comms-chat-team/internal/tui.Version=$VERSION -X github.com/codemodify/comms-chat-team/internal/gui.Version=$VERSION"
programs='
.|comms-chat-team-server|./cmd/comms-chat-team-server||
.|comms-chat-teamd|./cmd/comms-chat-teamd||windowsgui
.|comms-chat-team-gui|./cmd/comms-chat-team-gui||
.|comms-chat-team-tui|./cmd/comms-chat-team-tui||
.|comms-chat-team-wui|./cmd/comms-chat-team-wui||
.|bridge-bluesky|./cmd/bridge-bluesky||
.|bridge-mastodon|./cmd/bridge-mastodon||
.|bridge-feed|./cmd/bridge-feed||
'
failed=""
for platform in $platforms; do
	os=${platform%/*} arch=${platform#*/}
	out="$here/dist/$os-$arch/bin"
	mkdir -p "$out"
	ext=""
	[ "$os" = windows ] && ext=.exe
	for line in $programs; do
		IFS='|' read -r dir name package tags flags <<EOF
$line
EOF
		ldflags="-s -w $xversion"
		case ",$flags," in *,windowsgui,*) [ "$os" = windows ] && ldflags="$ldflags -H windowsgui" ;; esac
		cgo=0
		case ",$flags," in *,cgo,*) cgo=1 ;; esac
		# FreeBSD and NetBSD: the GPU (goframework's graphics-paint2d-gpu-gles,
		# through system-native-dl) needs the C library's environ exported,
		# which these two flags allow (R426); a program that does not import
		# system-native-dl (all but the GUIs) is built the same with them.
		alltags=$tags gcflags=""
		case $os in freebsd|netbsd) alltags=${tags:+$tags,}dl_std gcflags=-gcflags=goframework.io/system-native-dl=-std ;; esac
		echo "build-all.sh: $os/$arch $name"
		if ! (cd "$dir" && CGO_ENABLED=$cgo GOOS=$os GOARCH=$arch go build -tags "$alltags" $gcflags -ldflags "$ldflags" -o "$out/$name$ext" "$package"); then
			failed="$failed $os/$arch:$name"
		fi
	done
done
if [ -n "$failed" ]; then
	echo "build-all.sh: not built:$failed" >&2
	exit 1
fi
