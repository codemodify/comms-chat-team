package server

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
)

// TestASignOutIsAnsweredBeforeItsConnectionEnds (R385): twenty devices
// sign themselves out at once (RevokeDevice of the device asking): each
// call is answered (no "disconnected" in place of its reply), then its
// connection ends. clienthost's CloseAfterReply in place of a Close after
// 200 ms. Run it many times over: go test -race -count=50 -run ThisTest.
func TestASignOutIsAnsweredBeforeItsConnectionEnds(t *testing.T) {
	address, _, _, c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const devices = 20
	var wg sync.WaitGroup
	failed := make(chan error, devices)
	for i := range devices {
		_, token, err := c.AddUser(ctx, core.NewUser{Handle: fmt.Sprintf("user%d", i)}, "laptop")
		if err != nil {
			t.Fatal(err)
		}
		server, connection, err := connect(t, address, token, make(chan chatapi.Event, 1024))
		if err != nil {
			t.Fatal(err)
		}
		devicesOf, err := server.Devices(ctx)
		if err != nil || len(devicesOf) != 1 {
			t.Fatalf("user%d's devices: %v, %v", i, devicesOf, err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := server.RevokeDevice(ctx, devicesOf[0].ID); err != nil {
				failed <- fmt.Errorf("user%d's sign-out: %w", i, err)
				return
			}
			select {
			case <-connection.Done():
			case <-ctx.Done():
				failed <- fmt.Errorf("user%d stays connected after signing out", i)
			}
		}()
	}
	wg.Wait()
	close(failed)
	for err := range failed {
		t.Error(err)
	}
}
