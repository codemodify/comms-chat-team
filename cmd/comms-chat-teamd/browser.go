package main

import (
	"os"

	open "goframework.io/system-open"
)

// NoBrowser set (to anything) in the environment keeps the command line
// from opening a browser, as --no-browser does.
const NoBrowser = "COMMS_CHAT_TEAM_NO_BROWSER"

// openBrowser opens a web address (https or http, nothing else) in the
// person's default browser, through system-open, not waited for. Tests
// put their own in its place: no test opens a browser.
var openBrowser = func(address string) error { return open.URI(address, "https", "http") }

// openPossible says whether a browser could show anything here
// (system-open's Possible: not over SSH, nor without a display on Linux
// and the BSDs, nor with GOFRAMEWORK_SYSTEM_OPEN=off). Tests put their own
// in its place.
var openPossible = open.Possible

// browserWanted says whether to open a browser by itself: not when the
// person said not to (--no-browser, or NoBrowser in the environment), nor
// where opening one could show nothing. The address is printed either
// way.
func browserWanted(noBrowser bool, getenv func(string) string) bool {
	return !noBrowser && getenv(NoBrowser) == "" && openPossible()
}

// wantBrowser is browserWanted for this process.
func wantBrowser(noBrowser bool) bool {
	return browserWanted(noBrowser, os.Getenv)
}
