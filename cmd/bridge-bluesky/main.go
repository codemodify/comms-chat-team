// Command bridge-bluesky is the Bluesky bridge connector as a program: a
// plugin the server daemon starts (internal/bridges/bluesky says what it
// does).
package main

import (
	"github.com/codemodify/comms-chat-team/internal/bridges/bluesky"
	plugin "goframework.io/app-plugin"
)

func main() { plugin.ServeDefinition(bluesky.Definition()) }
