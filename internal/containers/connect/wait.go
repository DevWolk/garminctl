package connect

import (
	"context"
	"time"
)

// How often a delivery looks for the file that Connect was asked to queue, and how
// long it waits in between.
const (
	deliveryTries = 4
	deliveryDelay = 1500 * time.Millisecond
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
