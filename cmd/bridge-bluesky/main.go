// Command bridge-bluesky is the Bluesky bridge connector as a program: a
// plugin the server daemon starts (internal/bridges/bluesky says what it
// does).
package main

import (
	"fmt"
	"os"

	"github.com/codemodify/comms-chat-team/internal/bridges/bluesky"
	plugin "goframework.io/app-plugin"
)

// Version is the connector's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-version") {
		fmt.Println("bridge-bluesky", Version)
		return
	}
	plugin.ServeDefinition(bluesky.Definition())
}
