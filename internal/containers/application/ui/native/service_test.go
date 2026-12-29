package native_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/application"
	applicationnative "github.com/DevWolk/garminctl/internal/containers/application/ui/native"
)

type windowFixture struct {
	current  func() context.Context
	releases atomic.Int32
}

func (w *windowFixture) Acquire() (context.Context, func(), error) {
	if w.current == nil {
		return nil, nil, errors.New("window not started")
	}

	if err := w.current().Err(); err != nil {
		return nil, nil, err
	}

	return w.current(), func() { w.releases.Add(1) }, nil
}
func (*windowFixture) Backend() (string, bool, error) { return "http://127.0.0.1:8787", false, nil }

func TestNativeReadServiceBuildsActionsOnceAndSeparatesSavedFromRefresh(t *testing.T) {
	t.Parallel()

	window := &windowFixture{current: t.Context}
	c := new(computer)
	created := 0
	service := applicationnative.NewService(window, func(address string, owned bool) (application.Actions, error) {
		created++

		if address != "http://127.0.0.1:8787" || owned {
			t.Fatal("backend identity changed")
		}

		return c.factory(address, owned)
	})

	if created != 0 {
		t.Fatal("constructor performed work")
	}

	if result, err := service.Info(); err != nil || result == nil || result.Desktop.Version != runningTestTag {
		t.Fatalf("result=%+v error=%v", result, err)
	}

	saved, err := service.History(false)
	assertReadPolicy(t, saved, err, selectedTestTag, true)

	if c.feedChecks.Load() != 0 {
		t.Fatal("reading the saved history contacted the feed")
	}

	fresh, err := service.Check(true)
	assertReadPolicy(t, fresh, err, "v2.0.0-beta.1", false)

	if created != 1 || window.releases.Load() != 3 || c.feedChecks.Load() != 1 {
		t.Fatalf("created=%d releases=%d checks=%d", created, window.releases.Load(), c.feedChecks.Load())
	}
}

func TestNativeReadServiceRejectsBeforeStartupAndAfterClose(t *testing.T) {
	t.Parallel()

	window := &windowFixture{}
	created := 0

	service := applicationnative.NewService(window, func(address string, owned bool) (application.Actions, error) {
		created++

		return new(computer).factory(address, owned)
	})
	if _, err := service.Info(); err == nil || created != 0 {
		t.Fatalf("pre-start error=%v created=%d", err, created)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	window.current = func() context.Context { return ctx }

	if _, err := service.Check(false); !errors.Is(err, context.Canceled) || created != 0 {
		t.Fatalf("closed error=%v created=%d", err, created)
	}
}

func TestNativeReadServiceJoinsScopeAfterCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	window := &windowFixture{current: func() context.Context { return ctx }}
	entered := make(chan struct{})
	c := &computer{inspect: func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()

		return ctx.Err()
	}}
	service := applicationnative.NewService(window, c.factory)
	done := make(chan error, 1)

	go func() { _, err := service.Info(); done <- err }()

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("inventory not entered")
	}

	cancel()

	if err := <-done; !errors.Is(err, context.Canceled) || window.releases.Load() != 1 {
		t.Fatalf("error=%v releases=%d", err, window.releases.Load())
	}
}

func assertReadPolicy(t *testing.T, result *application.ReleaseHistoryResult, err error, available string, fromCache bool) {
	t.Helper()

	if err != nil || result == nil || result.FromCache != fromCache || result.Available == nil || result.Available.Tag != available {
		t.Fatalf("history=%+v error=%v, want %s from cache %t", result, err, available, fromCache)
	}
}
