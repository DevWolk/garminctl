package testdump

import (
	"context"
	"sync"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Borrow holds the watch while a test does something else, as one long operation
// would. giveBack ends that, or else the end of the test.
func Borrow(t *testing.T, manager *watchsession.Manager) (sess *watchsession.Session, giveBack func()) {
	t.Helper()

	lent, back, ended := make(chan *watchsession.Session), make(chan struct{}), make(chan error, 1)

	go func() {
		_, err := manager.Use(context.WithoutCancel(t.Context()), func(_ context.Context, sess *watchsession.Session) (any, error) {
			lent <- sess

			<-back

			return nil, nil
		})
		ended <- err
	}()

	select {
	case sess = <-lent:
	case err := <-ended:
		t.Fatal(err)
	}

	giveBack = sync.OnceFunc(func() {
		close(back)

		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(giveBack)

	return sess, giveBack
}
