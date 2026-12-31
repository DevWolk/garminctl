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

func closeOwner(t *testing.T, manager *watchsession.Manager) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := manager.Close(ctx); err != nil {
		t.Error(err)
	}
}
