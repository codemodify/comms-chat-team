// Command bridge-fake is the fake bridge connector as a program: a plugin
// the server daemon starts (internal/bridges/fake says what it does).
package main

import (
	"github.com/codemodify/comms-chat-team/internal/bridges/fake"
	plugin "goframework.io/app-plugin"
)

func main() { plugin.ServeDefinition(fake.Definition()) }
