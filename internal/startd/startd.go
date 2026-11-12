// Package startd starts the client daemon (comms-chat-teamd serve) for a
// UI when it is not running, through goframework's
// app-plugin/client/ensure (R114): the user's service first, else the
// comms-chat-teamd next to the UI's program, else on PATH, detached, its
// output in comms-chat-teamd.log in the user's log folder for
// comms-chat-team. A package of its own, so that the daemon, which reads
// clientconf too, links none of it.
package startd

import (
	"context"
	"slices"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-plugin/client/ensure/userservice"
)

// Name is the client daemon's program, and its user service's name.
const Name = "comms-chat-teamd"

// Starting is what a UI says while the daemon starts.
const Starting = "Starting " + Name + "…"

// Ensure makes sure the client daemon answers at address, starting it
// when it does not. It starts one only for an address the settings make
// it listen at (loaded.Listen): another (--daemon) is someone else's to
// start, and is only dialled by the connection. configFile is the
// settings file given to the UI, passed on to the daemon. starting is
// told when it starts one. Its error is a sentence for the UI to show.
func Ensure(ctx context.Context, loaded clientconf.Loaded, configFile, address string, starting func()) error {
	if !slices.Contains(loaded.Listen, address) {
		return nil
	}
	args := []string{"serve"}
	if configFile != "" {
		args = append(args, "--config", configFile)
	}
	options := ensure.Options{
		Name:    Name,
		Address: address,
		Args:    args,
		Logs:    loaded.Places.Logs,
		Starting: func(ensure.How) {
			if starting != nil {
				starting()
			}
		},
	}
	if configFile == "" {
		// the user's service reads the user's settings: not for another file
		options.Service = userservice.Starter(Name)
	}
	_, err := ensure.Daemon(ctx, options)
	return err
}
