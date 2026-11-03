// Command bridge-mastodon is the Mastodon bridge connector as a program: a
// plugin the server daemon starts (internal/bridges/mastodon says what it
// does).
package main

import (
	"github.com/codemodify/comms-chat-team/internal/bridges/mastodon"
	plugin "goframework.io/app-plugin"
)

func main() { plugin.ServeDefinition(mastodon.Definition()) }
