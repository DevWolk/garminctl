package connect

import (
	"context"
	"time"
)

// How often a delivery looks for the file that Connect was asked to queue, how long it
// waits in between, and how long Connect may take to list its queue, which needs less
// than a second as a rule.
const (
	deliveryTries = 4
	deliveryDelay = 1500 * time.Millisecond
	lookLimit     = 5 * time.Second
)

// sleepCtx waits for d unless ctx ends first.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
