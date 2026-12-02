// Command bridge-mastodon is the Mastodon bridge connector as a program: a
// plugin the server daemon starts (internal/bridges/mastodon says what it
// does).
package main

import (
	"fmt"
	"os"

	"github.com/codemodify/comms-chat-team/internal/bridges/mastodon"
	plugin "goframework.io/app-plugin"
)

// Version is the connector's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-version") {
		fmt.Println("bridge-mastodon", Version)
		return
	}
	plugin.ServeDefinition(mastodon.Definition())
}
