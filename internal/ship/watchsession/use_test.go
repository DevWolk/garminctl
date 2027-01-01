package watchsession

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

// useManager lends dev and counts how often it is opened.
func useManager(t *testing.T, dev *leaseDevice) (*Manager, *atomic.Int32) {
	t.Helper()

	opens := new(atomic.Int32)

	return NewManager(func(context.Context) (device.Device, error) {
		opens.Add(1)
		return dev, nil
	}), opens
}

func TestUseLendsTheWatchAndTakesItBack(t *testing.T) {
	t.Parallel()

	failure := errors.New("synthetic failure")

	for _, tt := range []struct {
		name      string
		read, err error // what the watch and what the work answer
		drops     bool
	}{
		{name: "success"},
		{name: "failure", err: failure},
		{name: "cancelled work", err: context.Canceled},
		{name: "busy watch", read: device.ErrBusy, err: device.ErrBusy},
		{name: "lost watch", read: device.ErrDisconnected, err: device.ErrDisconnected, drops: true},
		{name: "lost watch that the work only describes", read: device.ErrDisconnected, drops: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dev := &leaseDevice{readErr: tt.read}
			manager, _ := useManager(t, dev)
			t.Cleanup(func() { closeManager(t, manager) })

			var ended <-chan struct{}

			got, err := manager.Use(t.Context(), func(ctx context.Context, sess *Session) (string, error) {
				ended = ctx.Done()

				if ctx.Err() != nil || sess.Epoch() != manager.CurrentEpoch() || sess.Epoch() == 0 {
					t.Error("body did not get the current connection")
				}

				if operations := manager.Gate().Snapshot().Operations; operations != 1 {
					t.Errorf("operations during the work = %d", operations)
				}

				if _, err := sess.ReadFile(ctx, "GARMIN/test"); !errors.Is(err, tt.read) {
					t.Errorf("read = %v", err)
				}

				return "value", tt.err
			})
			if got != "value" || !errors.Is(err, tt.err) {
				t.Fatalf("Use = %q, %v", got, err)
			}

			if _, unopened := errors.AsType[*OpenError](err); unopened {
				t.Fatal("an error of the work looks like a watch that was not lent")
			}

			select {
			case <-ended:
			default:
				t.Fatal("the context of the work outlived it")
			}

			if manager.Gate().Snapshot().Operations != 0 {
				t.Fatal("the watch was not taken back")
			}

			if dropped := manager.CurrentEpoch() == 0; dropped != tt.drops || (dev.closes.Load() == 1) != tt.drops {
				t.Fatalf("dropped=%t closes=%d", dropped, dev.closes.Load())
			}
		})
	}
}

// readOnce is work that reads one file.
func readOnce(ctx context.Context, sess *Session) ([]byte, error) {
	return sess.ReadFile(ctx, "GARMIN/test")
}

// Whoever waits for the watch must not get one that is gone.
func TestUseClosesALostWatchBeforeItGivesItBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dev := &leaseDevice{readErr: device.ErrDisconnected}
		manager, opens := useManager(t, dev)
		t.Cleanup(func() { closeManager(t, manager) })

		returned, late := false, false
		dev.closing = func() {
			synctest.Wait() // for everyone who can go on already

			late = returned
		}

		next := make(chan error, 1)

		_, err := manager.Use(t.Context(), func(ctx context.Context, sess *Session) ([]byte, error) {
			go func() {
				_, err := manager.Connect(t.Context())
				next <- err
			}()

			synctest.Wait() // it waits for the watch

			return readOnce(ctx, sess)
		})
		returned = true

		if nextErr := <-next; !errors.Is(err, device.ErrDisconnected) || late || nextErr != nil || opens.Load() != 2 {
			t.Fatalf("Use = %v, closed after it returned = %t; the next one got %v after %d openings", err, late, nextErr, opens.Load())
		}
	})
}

// Another program can take the watch then, so a use that waits must not open it either.
func TestNothingOpensAWatchThatWasLetGo(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		manager, opens := useManager(t, &leaseDevice{})
		t.Cleanup(func() { closeManager(t, manager) })

		waiting := make(chan error, 1)

		_, _ = manager.Use(t.Context(), func(ctx context.Context, _ *Session) (any, error) {
			go func() {
				_, err := manager.Connect(t.Context())
				waiting <- err
			}()

			synctest.Wait() // it waits for the watch
			manager.LetGo()

			<-ctx.Done()

			return nil, ctx.Err()
		})

		_, later := manager.Connect(t.Context())
		if waited := <-waiting; !errors.Is(waited, errLetGo) || !errors.Is(later, errLetGo) || opens.Load() != 1 || manager.CurrentEpoch() != 0 {
			t.Fatalf("the waiting use got %v and a later one %v after %d openings", waited, later, opens.Load())
		}

		manager.Allow()

		if _, err := manager.Connect(t.Context()); err != nil || opens.Load() != 2 {
			t.Fatalf("Connect = %v after %d openings", err, opens.Load())
		}
	})
}

func TestAnOpeningDoesNotOutliveLetGo(t *testing.T) {
	t.Parallel()

	var manager *Manager

	dev := &leaseDevice{}
	manager = NewManager(func(context.Context) (device.Device, error) {
		manager.LetGo()
		return dev, nil
	})

	t.Cleanup(func() { closeManager(t, manager) })

	if _, err := manager.Connect(t.Context()); !errors.Is(err, errLetGo) || manager.CurrentEpoch() != 0 || dev.closes.Load() != 1 {
		t.Fatalf("Connect = %v, connection %d, closed %d times", err, manager.CurrentEpoch(), dev.closes.Load())
	}
}

func TestUseReportsAWatchItCouldNotClose(t *testing.T) {
	t.Parallel()

	failure := errors.New("synthetic close failure")
	manager, opens := useManager(t, &leaseDevice{readErr: device.ErrDisconnected, closeErr: failure})

	_, err := manager.Use(t.Context(), readOnce)
	if !errors.Is(err, device.ErrDisconnected) || !errors.Is(err, failure) {
		t.Fatalf("Use = %v", err)
	}

	if _, err := manager.Connect(t.Context()); !errors.Is(err, failure) || opens.Load() != 1 {
		t.Fatalf("Connect = %v after %d openings", err, opens.Load())
	}
}

// The file may be written already, so the answer counts.
func TestUseKeepsAnAnswerWhenItCannotCloseTheWatch(t *testing.T) {
	t.Parallel()

	failure := errors.New("synthetic close failure")
	manager, opens := useManager(t, &leaseDevice{closeErr: failure})

	answer, err := manager.Use(t.Context(), func(context.Context, *Session) (string, error) {
		manager.Drop()
		return "written", nil
	})
	if answer != "written" || err != nil {
		t.Fatalf("Use = %q, %v", answer, err)
	}

	if _, err := manager.Connect(t.Context()); !errors.Is(err, failure) || opens.Load() != 1 {
		t.Fatalf("Connect = %v after %d openings", err, opens.Load())
	}

	if err := manager.Close(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("Close = %v", err)
	}
}

// The HTTP server recovers a panic of a handler and goes on.
func TestUseTakesTheWatchBackAfterAPanic(t *testing.T) {
	t.Parallel()

	manager, _ := useManager(t, &leaseDevice{})
	t.Cleanup(func() { closeManager(t, manager) })

	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()

		_, _ = manager.Use(t.Context(), func(context.Context, *Session) (any, error) { panic("synthetic") })
	}()

	if operations := manager.Gate().Snapshot().Operations; operations != 0 {
		t.Fatalf("operations after the panic = %d", operations)
	}

	if _, err := manager.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestUseNamesAWatchThatIsNotThere(t *testing.T) {
	t.Parallel()

	missing := errors.New("no Garmin watch found")
	manager := NewManager(func(context.Context) (device.Device, error) { return nil, missing })

	t.Cleanup(func() { closeManager(t, manager) })

	never := func(context.Context, *Session) (any, error) {
		t.Error("work began without a watch")
		return nil, nil
	}

	_, err := manager.Use(t.Context(), never)
	if _, unopened := errors.AsType[*OpenError](err); !unopened || !errors.Is(err, missing) || err.Error() != missing.Error() {
		t.Fatalf("Use = %v", err)
	}

	_, err = manager.UseAt(t.Context(), 7, never)
	if _, unopened := errors.AsType[*OpenError](err); !unopened || !errors.Is(err, ErrSessionChanged) {
		t.Fatalf("UseAt = %v", err)
	}
}

func TestUseAtStaysOnOneConnection(t *testing.T) {
	t.Parallel()

	manager, opens := useManager(t, &leaseDevice{})
	t.Cleanup(func() { closeManager(t, manager) })

	first, err := manager.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	used := func(_ context.Context, sess *Session) (ConnectionEpoch, error) { return sess.Epoch(), nil }
	if epoch, err := manager.UseAt(t.Context(), first, used); err != nil || epoch != first {
		t.Fatalf("UseAt = %d, %v", epoch, err)
	}

	manager.Drop()

	second, err := manager.Connect(t.Context())
	if err != nil || second == first || opens.Load() != 2 {
		t.Fatalf("second connection = %d, %v after %d openings", second, err, opens.Load())
	}

	if _, err := manager.UseAt(t.Context(), first, used); !errors.Is(err, ErrSessionChanged) {
		t.Fatalf("a job went on with another connection: %v", err)
	}
}

// Such a call would wait for itself until its lease ends, and everybody else with it.
func TestTheWatchIsNotLentToACallThatHasIt(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		manager := NewManager(func(context.Context) (device.Device, error) { return &leaseDevice{}, nil })

		for name, borrow := range map[string]func(context.Context, func(context.Context, *Session) (any, error)) (any, error){
			"Use": manager.Use[any], "UseCurrent": manager.UseCurrent[any],
		} {
			_, err := manager.Use(t.Context(), func(ctx context.Context, _ *Session) (any, error) {
				return borrow(ctx, func(context.Context, *Session) (any, error) {
					t.Errorf("%s lent the watch a second time", name)

					return nil, nil
				})
			})
			if !errors.Is(err, errNested) {
				t.Errorf("%s inside a loan = %v", name, err)
			}
		}

		if _, err := NewManager(func(context.Context) (device.Device, error) { return &leaseDevice{}, nil }).Use(t.Context(), func(ctx context.Context, _ *Session) (any, error) {
			return manager.Use(ctx, func(context.Context, *Session) (any, error) { return nil, nil })
		}); err != nil {
			t.Errorf("another watch was refused: %v", err)
		}

		closeManager(t, manager)
	})
}

func TestUseCurrentOpensNoWatch(t *testing.T) {
	t.Parallel()

	manager, opens := useManager(t, &leaseDevice{})
	t.Cleanup(func() { closeManager(t, manager) })

	failure := errors.New("synthetic failure")
	current := func(_ context.Context, sess *Session) (ConnectionEpoch, error) {
		if operations := manager.Gate().Snapshot().Operations; operations != 1 {
			t.Errorf("operations during the work = %d", operations)
		}

		if sess == nil {
			return 0, failure
		}

		return sess.Epoch(), failure
	}

	if epoch, err := manager.UseCurrent(t.Context(), current); epoch != 0 || !errors.Is(err, failure) || opens.Load() != 0 {
		t.Fatalf("without a watch = %d, %v after %d openings", epoch, err, opens.Load())
	}

	open, err := manager.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if epoch, err := manager.UseCurrent(t.Context(), current); epoch != open || !errors.Is(err, failure) {
		t.Fatalf("with watch %d = %d, %v", open, epoch, err)
	}

	if manager.Gate().Snapshot().Operations != 0 {
		t.Fatal("the work was not ended")
	}
}

// The answer needs no watch, so it does not fail with the one before it.
func TestUseCurrentGoesOnWhenTheWatchIsLostWhileItWaits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		manager, opens := useManager(t, &leaseDevice{readErr: device.ErrDisconnected})
		t.Cleanup(func() { closeManager(t, manager) })

		answered := make(chan bool, 1)

		_, err := manager.Use(t.Context(), func(ctx context.Context, sess *Session) ([]byte, error) {
			go func() {
				answer, err := manager.UseCurrent(t.Context(), func(_ context.Context, sess *Session) (bool, error) { return sess == nil, nil })
				answered <- answer && err == nil
			}()

			synctest.Wait() // it waits for the watch

			return readOnce(ctx, sess)
		})
		if !errors.Is(err, device.ErrDisconnected) || !<-answered || opens.Load() != 1 {
			t.Fatalf("Use = %v; the answer beside it failed, or opened the watch (%d openings)", err, opens.Load())
		}
	})
}

func TestUseCurrentIsRefusedLikeOtherWork(t *testing.T) {
	t.Parallel()

	for name, prepare := range map[string]func(*Manager) error{
		"without a watch": func(*Manager) error { return nil },
		"with a watch":    func(manager *Manager) error { _, err := manager.Connect(t.Context()); return err },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			manager, _ := useManager(t, &leaseDevice{})
			t.Cleanup(func() { closeManager(t, manager) })

			if err := prepare(manager); err != nil {
				t.Fatal(err)
			}

			manager.Gate().Stop()

			_, err := manager.UseCurrent(t.Context(), func(context.Context, *Session) (any, error) {
				t.Error("work began while the application stops")
				return nil, nil
			})
			if !errors.Is(err, lifecycle.ErrStopped) {
				t.Fatalf("UseCurrent = %v", err)
			}
		})
	}
}

func TestJobKeepsItsPlaceButNotTheWatch(t *testing.T) {
	t.Parallel()

	manager, opens := useManager(t, &leaseDevice{})
	t.Cleanup(func() { closeManager(t, manager) })

	failure := errors.New("synthetic failure")

	got, err := manager.Job(t.Context(), func(ctx context.Context, epoch ConnectionEpoch) (ConnectionEpoch, error) {
		if state := manager.Gate().Snapshot(); state.Jobs != 1 || state.Operations != 0 {
			t.Errorf("between two steps = %+v", state)
		}

		step, err := manager.UseAt(ctx, epoch, func(_ context.Context, sess *Session) (ConnectionEpoch, error) { return sess.Epoch(), nil })
		if err != nil || step != epoch || ctx.Err() != nil {
			t.Errorf("step on connection %d = %d, %v, %v", epoch, step, err, ctx.Err())
		}

		manager.Drop()

		<-ctx.Done() // the job ends with its connection

		return step, failure
	})
	if got == 0 || !errors.Is(err, failure) || opens.Load() != 1 {
		t.Fatalf("Job = %d, %v after %d openings", got, err, opens.Load())
	}

	if state := manager.Gate().Snapshot(); state.Jobs != 0 || state.Operations != 0 {
		t.Fatalf("after the job = %+v", state)
	}
}

func TestJobSaysWhyItWasCancelled(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		end       func(manager *Manager, leave func())
		want, not error
	}{
		"the connection ended": {end: func(manager *Manager, _ func()) { manager.Drop() }, want: ErrSessionChanged, not: context.Canceled},
		"the caller left":      {end: func(_ *Manager, leave func()) { leave() }, want: context.Canceled, not: ErrSessionChanged},
		"the caller left in the middle of a call": { // which ends the connection too
			end: func(manager *Manager, leave func()) { leave(); manager.Drop() }, want: context.Canceled, not: ErrSessionChanged,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			manager, _ := useManager(t, &leaseDevice{})
			t.Cleanup(func() { closeManager(t, manager) })

			ctx, leave := context.WithCancel(t.Context())
			defer leave()

			_, err := manager.Job(ctx, func(ctx context.Context, _ ConnectionEpoch) (any, error) {
				tt.end(manager, leave)
				<-ctx.Done()

				return nil, ctx.Err()
			})
			if !errors.Is(err, tt.want) || errors.Is(err, tt.not) {
				t.Fatalf("Job = %v", err)
			}
		})
	}
}

func TestJobNeedsAWatchToBegin(t *testing.T) {
	t.Parallel()

	missing := errors.New("no Garmin watch found")
	manager := NewManager(func(context.Context) (device.Device, error) { return nil, missing })

	t.Cleanup(func() { closeManager(t, manager) })

	_, err := manager.Job(t.Context(), func(context.Context, ConnectionEpoch) (any, error) {
		t.Error("the job began without a watch")
		return nil, nil
	})
	if !errors.Is(err, missing) || manager.Gate().Snapshot().Jobs != 0 {
		t.Fatalf("Job = %v", err)
	}
}
