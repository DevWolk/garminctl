package web

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type probeDevice struct {
	device.Device
	stat func(context.Context) error
}

func (d probeDevice) Stat(ctx context.Context, _ string) (device.Entry, error) {
	return device.Entry{}, d.stat(ctx)
}

func probeService(t *testing.T, stat func(context.Context) error) (*Server, watchsession.ConnectionEpoch) {
	t.Helper()

	root := t.TempDir()
	manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
		d, err := device.NewDirFS(root)
		return probeDevice{Device: d, stat: stat}, err
	})
	t.Cleanup(manager.Drop)

	epoch, err := manager.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{manager: manager}
	s.features.WatchModel = func(context.Context, *watchsession.Session) (string, error) { return "", nil }

	return s, epoch
}

func TestPluggedWatchIsNamed(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, model string
		err         error
		want        string
		lost        bool
	}{
		{name: "model", model: "Forerunner 965", want: "Forerunner 965"},
		{name: "no model", want: "Watch"},
		{name: "unreadable model", err: errors.New("synthetic read failure"), want: "Watch"},
		{name: "unplugged at once", err: device.ErrDisconnected, lost: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, _ := probeService(t, func(context.Context) error { return tt.err })
			s.features.WatchModel = func(ctx context.Context, sess *watchsession.Session) (string, error) {
				_, err := sess.Stat(ctx, "GARMIN")
				return tt.model, err
			}
			current := s.manager.CurrentEpoch()

			epoch, name, ok := s.tryOpen(t.Context(), current)
			if ok == tt.lost || name != tt.want || epoch != current {
				t.Fatalf("epoch=%d name=%q ok=%t", epoch, name, ok)
			}

			if ended := s.manager.CurrentEpoch() == 0; ended != tt.lost {
				t.Fatalf("connection ended=%t", ended)
			}
		})
	}
}

// The connection that was seen may be gone. Opening another one is up to the
// next tick, which first notes that the watch was unplugged.
func TestPluggedWatchIsTheOneThatWasSeen(t *testing.T) {
	t.Parallel()

	s, _ := probeService(t, func(context.Context) error { return nil })
	seen := s.manager.CurrentEpoch()
	s.manager.Drop()

	if _, _, ok := s.tryOpen(t.Context(), seen); ok || s.manager.CurrentEpoch() != 0 {
		t.Fatal("another connection was opened for the one that was seen")
	}
}

func TestAutomaticSyncTakesAWatchThatWasLetGo(t *testing.T) {
	t.Parallel()

	s, _ := probeService(t, func(context.Context) error { return nil })
	s.manager.LetGo()

	if _, _, ok := s.tryOpen(t.Context(), 0); !ok || s.manager.CurrentEpoch() == 0 {
		t.Fatal("the watch was not opened")
	}
}

func TestProbeRetainsSessionOnNonDisconnectErrors(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		err  error
	}{
		{name: "busy", err: device.ErrBusy},
		{name: "pre-I/O deadline", err: context.DeadlineExceeded},
		{name: "pre-I/O cancellation", err: context.Canceled},
		{name: "domain error", err: errors.New("invalid bridge label")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, open := probeService(t, func(context.Context) error { return tt.err })
			if !s.probe(t.Context(), true) || s.manager.CurrentEpoch() != open {
				t.Fatal("probe discarded a usable session")
			}

			if s.probe(t.Context(), false) {
				t.Fatal("failed probe invented a newly confirmed connection")
			}
		})
	}
}

func TestProbeDropsTypedDisconnect(t *testing.T) {
	t.Parallel()

	s, _ := probeService(t, func(context.Context) error {
		return errors.Join(device.ErrDisconnected, context.DeadlineExceeded)
	})
	if s.probe(t.Context(), false) || s.manager.CurrentEpoch() != 0 {
		t.Fatal("probe retained a broken transport")
	}
}

func TestProbeLateDeadlineRetainsSession(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		s, open := probeService(t, func(ctx context.Context) error {
			close(entered)
			<-release // models an ordinary device mutex that ignores cancellation

			return ctx.Err()
		})

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()

		result := make(chan bool, 1)
		go func() { result <- s.probe(ctx, true) }()

		<-entered
		<-ctx.Done()
		close(release)

		if !<-result || s.manager.CurrentEpoch() != open {
			t.Fatal("late deadline dropped the session after waiting for the device")
		}
	})
}

func TestSkippedProbePreservesEitherPreviousObservation(t *testing.T) {
	t.Parallel()

	called := false
	s, _ := probeService(t, func(context.Context) error { called = true; return nil })

	testdump.Borrow(t, s.manager)

	if !s.probe(t.Context(), true) || s.probe(t.Context(), false) || called {
		t.Fatal("busy probe touched USB or changed previous observation")
	}
}

func TestPollConnectionConfirmsEachEpochOnce(t *testing.T) {
	t.Parallel()
	s, _ := probeService(t, func(context.Context) error { return nil })

	var state watchState

	first, _, ok := s.pollConnection(t.Context(), &state)
	if !ok || first == 0 {
		t.Fatal("API-opened connection was not observed")
	}

	if _, _, ok := s.pollConnection(t.Context(), &state); ok {
		t.Fatal("same epoch repeated connection actions")
	}

	s.manager.Drop()

	if _, _, ok := s.pollConnection(t.Context(), &state); ok {
		t.Fatal("missing connection was reported connected")
	}

	second, err := s.manager.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	observed, _, ok := s.pollConnection(t.Context(), &state)
	if !ok || observed != second || second == first {
		t.Fatalf("replacement epoch not observed: first=%d current=%d observed=%d", first, second, observed)
	}
}

func TestPollConnectionSkippedProbeDoesNotInventConnection(t *testing.T) {
	t.Parallel()
	s, _ := probeService(t, func(context.Context) error { return nil })

	_, giveBack := testdump.Borrow(t, s.manager)

	var state watchState
	if _, _, ok := s.pollConnection(t.Context(), &state); ok || state.connected {
		t.Fatal("busy probe invented connection observation")
	}

	giveBack()

	if _, _, ok := s.pollConnection(t.Context(), &state); !ok {
		t.Fatal("idle confirmed epoch was not observed")
	}
}
