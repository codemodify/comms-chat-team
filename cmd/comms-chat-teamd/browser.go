package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// NoBrowser set (to anything) in the environment keeps the command line
// from opening a browser, as --no-browser does.
const NoBrowser = "COMMS_CHAT_TEAM_NO_BROWSER"

// openBrowser opens an address in the person's default browser. Tests put
// their own in its place: no test opens a browser.
var openBrowser = openInBrowser

// openInBrowser opens address with the system's opener: open on macOS,
// url.dll's FileProtocolHandler on Windows, xdg-open elsewhere, not
// waited for.
//
// R92: goframework has this as desktop-ui/platform's OpenURI, which links
// the toolkit's painting and fonts with it; this copy goes once the
// framework has it in a module of its own.
func openInBrowser(address string) error {
	if !strings.HasPrefix(address, "https://") && !strings.HasPrefix(address, "http://") {
		return errors.New("not a web address")
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", address)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		command = exec.Command("xdg-open", address)
	}
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}

// browserWanted says whether to open a browser by itself: not when the
// person said not to (--no-browser, or NoBrowser in the environment), nor
// without a display, as over SSH, on the systems whose browsers need X11
// or Wayland. The address is printed either way.
func browserWanted(noBrowser bool, getenv func(string) string) bool {
	if noBrowser || getenv(NoBrowser) != "" {
		return false
	}
	switch runtime.GOOS {
	case "darwin", "windows":
		// SSH sessions there have no desktop to open it on either.
		return getenv("SSH_CONNECTION") == "" && getenv("SSH_TTY") == ""
	}
	return getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}

// wantBrowser is browserWanted for this process.
func wantBrowser(noBrowser bool) bool {
	return browserWanted(noBrowser, os.Getenv)
}
