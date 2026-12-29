package connect

import (
	"context"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// statusOf reads the status through the one cloud of a test.
func statusOf(t *testing.T, cloud *Cloud) *CloudStatus {
	t.Helper()

	return StatusAction{func(*watchsession.Session) *Cloud { return cloud }}.Run(t.Context(), cloud.session)
}

func quiet(string) {}

func acquireLease(t *testing.T, manager *watchsession.Manager) *watchsession.Lease {
	t.Helper()

	lease, err := manager.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := lease.Release(); err != nil {
			t.Error(err)
		}
	})

	return lease
}

func closeOwner(t *testing.T, manager *watchsession.Manager) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := manager.Close(ctx); err != nil {
		t.Error(err)
	}
}
