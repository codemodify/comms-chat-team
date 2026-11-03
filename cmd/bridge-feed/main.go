// Command bridge-feed is the web feed (RSS, Atom) bridge connector as a
// program: a plugin the server daemon starts (internal/bridges/feed says
// what it does).
package main

import (
	"github.com/codemodify/comms-chat-team/internal/bridges/feed"
	plugin "goframework.io/app-plugin"
)

func main() { plugin.ServeDefinition(feed.Definition()) }
