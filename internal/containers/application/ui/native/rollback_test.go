package native_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/application"
	applicationnative "github.com/DevWolk/garminctl/internal/containers/application/ui/native"
)

// rollbackWindow adds the close postponement a native window lends to confirmed work.
type rollbackWindow struct {
	*installWindow
	holds   atomic.Int32
	refusal error
	// leased records a hold that ended while the operation still held its Scope lease.
	leased atomic.Bool
}

func (w *rollbackWindow) HoldClose() (func(), error) {
	if w.refusal != nil {
		return nil, w.refusal
	}

	w.holds.Add(1)

	return sync.OnceFunc(func() {
		w.leased.Store(w.active.Load() != 0)
		w.holds.Add(-1)
	}), nil
}

func nativeRollbackFixture(t *testing.T, c *computer) (*applicationnative.Service, *installWindow) {
	t.Helper()

	s, w := nativeRollbackWindowFixture(t, c)

	return s, w.installWindow
}

func nativeRollbackWindowFixture(t *testing.T, c *computer) (*applicationnative.Service, *rollbackWindow) {
	t.Helper()
	w := &rollbackWindow{installWindow: &installWindow{current: t.Context, owned: true, exited: make(chan struct{})}}

	return applicationnative.NewService(w, c.factory), w
}

func rollbackRequest() application.RollbackRequest {
	return application.RollbackRequest{Package: application.PreflightRequest{Tag: olderTestTag, CacheID: savedPackage(olderTestTag).ID}, SnapshotID: olderBackupID}
}

// refusesStop fails the test when a rollback nobody confirmed stops the backend.
func refusesStop(t *testing.T) func(context.Context) error {
	t.Helper()

	return func(context.Context) error {
		t.Error("unconfirmed rollback stopped the backend")

		return errComputerUnexpected
	}
}

func waitRollbackReview(t *testing.T, s *applicationnative.Service) *applicationnative.InstallationState {
	t.Helper()

	bound, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for {
		state, err := s.InstallationStatus()
		if err != nil {
			t.Fatal(err)
		}

		if state.Phase == "review" {
			return state
		}

		select {
		case <-bound.Done():
			t.Fatalf("review not ready: %+v", state)
		case <-ticker.C:
		}
	}
}

func nativeRollbackConsent(review *application.DataRestoreView) application.RollbackConsent {
	return application.RollbackConsent{Installation: application.InstallConsent{Confirmed: true, EditsResolved: true}, Data: application.RestoreConsent{Confirmed: true, EditsResolved: true, ReviewID: review.ReviewID}}
}

func TestNativeRollbackWaitsForExactReviewAndReleasesBeforeExit(t *testing.T) {
	t.Parallel()

	c := new(computer)
	s, w := nativeRollbackFixture(t, c)

	initial, err := s.StartRollback(rollbackRequest())
	if err != nil {
		t.Fatal(err)
	}

	state := assertNativeRollbackReview(t, s, w, &c.stops, initial.ID)
	if _, err := s.ConfirmRollback(initial.ID, nativeRollbackConsent(state.Review)); err != nil {
		t.Fatal(err)
	}

	select {
	case <-w.exited:
	case <-time.After(time.Second):
		t.Fatal("rollback did not exit")
	}

	if w.tooEarly.Load() || c.resumes.Load() != 1 || c.stops.Load() != 1 {
		t.Fatalf("exit retained scope or preparation: closes=%d stops=%d early=%v", c.resumes.Load(), c.stops.Load(), w.tooEarly.Load())
	}

	if _, err := s.ConfirmRollback(initial.ID, nativeRollbackConsent(state.Review)); err == nil {
		t.Fatal("confirmation replayed")
	}
}

func TestNativeRollbackCancelJoinsReviewCleanup(t *testing.T) {
	t.Parallel()

	cleanup := make(chan struct{})
	finish := sync.OnceFunc(func() { close(cleanup) })
	t.Cleanup(finish)

	s, w := nativeRollbackFixture(t, &computer{stop: refusesStop(t), resume: func() { <-cleanup }})

	first, err := s.StartRollback(rollbackRequest())
	if err != nil {
		t.Fatal(err)
	}

	waitRollbackReview(t, s)

	state, err := s.CancelInstallation(first.ID)
	if err != nil || !state.Active || state.Phase != installPhaseCanceling {
		t.Fatalf("cancel=%+v %v", state, err)
	}

	if _, err := s.StartRollback(rollbackRequest()); err == nil || w.active.Load() != 1 {
		t.Fatal("cleanup released slot early")
	}

	finish()

	if state := waitInstallation(t, s); state.Phase != "canceled" || w.active.Load() != 0 {
		t.Fatalf("cleanup did not join: %+v scope=%d", state, w.active.Load())
	}
}

func assertNativeRollbackReview(t *testing.T, s *applicationnative.Service, w *installWindow, stops *atomic.Int32, id uint64) *applicationnative.InstallationState {
	t.Helper()

	state := waitRollbackReview(t, s)
	if state.Kind != "rollback" || !state.Active || !state.CanCancel || state.Review == nil || stops.Load() != 0 || w.active.Load() != 1 {
		t.Fatalf("review=%+v stops=%d active=%d", state, stops.Load(), w.active.Load())
	}

	state.Review.Changes[0].Path = "review-caller-change"

	state = waitRollbackReview(t, s)
	if state.Review.Changes[0].Path == "review-caller-change" {
		t.Fatal("review aliases service state")
	}

	if _, err := s.StartInstallation(installationRequest(), installationConsent()); err == nil {
		t.Fatal("installer bypassed rollback slot")
	}

	bad := nativeRollbackConsent(state.Review)

	bad.Data.ReviewID = "other"
	if value, err := s.ConfirmRollback(id, bad); err == nil || value != nil || stops.Load() != 0 {
		t.Fatal("wrong review confirmed")
	}

	return state
}

func TestNativeRollbackWindowCloseCancelsReviewAndJoinsCleanup(t *testing.T) {
	t.Parallel()

	parent, cancel := context.WithCancel(t.Context())
	defer cancel()

	cleanup, entered := make(chan struct{}), make(chan struct{})
	finish := sync.OnceFunc(func() { close(cleanup) })
	t.Cleanup(finish)

	s, w := nativeRollbackFixture(t, &computer{stop: refusesStop(t), resume: func() { close(entered); <-cleanup }})
	w.current = func() context.Context { return parent }

	if _, err := s.StartRollback(rollbackRequest()); err != nil {
		t.Fatal(err)
	}

	waitRollbackReview(t, s)
	cancel()

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("window cancellation did not close preparation")
	}

	if w.active.Load() != 1 {
		t.Fatal("window scope released before preparation joined")
	}

	finish()

	bound, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for w.active.Load() != 0 {
		select {
		case <-bound.Done():
			t.Fatal("window scope did not join")
		case <-ticker.C:
		}
	}

	select {
	case <-w.exited:
		t.Fatal("canceled review requested installer exit")
	default:
	}
}

func TestNativeRollbackRefusesReusedOwnerAndUnconfirmedReview(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"reused", "install consent", "data consent", "unresolved installation edits", "stale operation"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, w := nativeRollbackFixture(t, &computer{stop: refusesStop(t)})
			if name == "reused" {
				w.owned = false
				if value, err := s.StartRollback(rollbackRequest()); value != nil || err == nil || w.active.Load() != 0 {
					t.Fatalf("reused owner admitted=%+v %v", value, err)
				}

				return
			}

			first, err := s.StartRollback(rollbackRequest())
			if err != nil {
				t.Fatal(err)
			}

			state := waitRollbackReview(t, s)
			consent := nativeRollbackConsent(state.Review)
			id := first.ID

			switch name {
			case "install consent":
				consent.Installation.Confirmed = false
			case "data consent":
				consent.Data.Confirmed = false
			case "unresolved installation edits":
				consent.Installation.EditsResolved = false
			case "stale operation":
				id++
			}

			if value, err := s.ConfirmRollback(id, consent); value != nil || err == nil {
				t.Fatalf("unconfirmed rollback=%+v %v", value, err)
			}

			if _, err := s.CancelInstallation(first.ID); err != nil {
				t.Fatal(err)
			}

			waitInstallation(t, s)
		})
	}
}

func TestNativeRollbackConfirmedWorkOutlivesAWindowCloseRequest(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		window, closeWindow := context.WithCancel(t.Context())
		defer closeWindow()

		// Each reports whether the context lent to that phase has ended.
		var preparation, work func() error

		running, finished := make(chan struct{}), make(chan struct{})
		finish := sync.OnceFunc(func() { close(finished) })

		defer finish()

		s, w := nativeRollbackWindowFixture(t, &computer{maintain: func(ctx context.Context) { preparation = ctx.Err }, stop: func(ctx context.Context) error {
			work = ctx.Err

			close(running)
			<-finished

			return ctx.Err()
		}})
		w.current = func() context.Context { return window }

		initial, err := s.StartRollback(rollbackRequest())
		if err != nil {
			t.Fatal(err)
		}

		synctest.Wait()

		review, err := s.InstallationStatus()
		if err != nil || review.Phase != "review" || w.holds.Load() != 0 {
			t.Fatalf("review=%+v holds=%d %v", review, w.holds.Load(), err)
		}

		if _, err := s.ConfirmRollback(initial.ID, nativeRollbackConsent(review.Review)); err != nil {
			t.Fatal(err)
		}

		<-running

		if w.holds.Load() != 1 {
			t.Fatal("confirmed work did not postpone window close")
		}

		closeWindow()
		synctest.Wait()

		if work() != nil || preparation() != nil {
			t.Fatalf("window close reached confirmed work: work=%v preparation=%v", work(), preparation())
		}

		finish()
		<-w.exited
		synctest.Wait()

		if w.tooEarly.Load() || w.holds.Load() != 0 || w.leased.Load() {
			t.Fatalf("exit or close hold preceded Scope release: early=%v holds=%d leased=%v", w.tooEarly.Load(), w.holds.Load(), w.leased.Load())
		}
	})
}

func TestNativeRollbackWorkDeadlineStartsAtConfirmation(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var budget time.Duration

		s, w := nativeRollbackFixture(t, &computer{stop: func(ctx context.Context) error {
			if deadline, ok := ctx.Deadline(); ok {
				budget = time.Until(deadline)
			}

			select {
			case <-ctx.Done():
			case <-time.After(time.Minute): // stop, restore and commit outlast the review deadline
			}

			return ctx.Err()
		}})

		initial, err := s.StartRollback(rollbackRequest())
		if err != nil {
			t.Fatal(err)
		}

		synctest.Wait()

		review, err := s.InstallationStatus()
		if err != nil || review.Phase != "review" {
			t.Fatalf("review=%+v %v", review, err)
		}

		time.Sleep(25*time.Minute - 2*time.Second) // the user reads the review

		if _, err := s.ConfirmRollback(initial.ID, nativeRollbackConsent(review.Review)); err != nil {
			t.Fatal(err)
		}

		<-w.exited
		synctest.Wait()

		final, err := s.InstallationStatus()
		if err != nil || final.Result == nil || final.Result.State != application.HandoffAccepted || final.Error != "" || budget != 25*time.Minute {
			t.Fatalf("late confirmation ran on the review deadline: budget=%v final=%+v %v", budget, final, err)
		}
	})
}

func TestNativeRollbackLeavesDataAloneWhenTheWindowCannotBeHeld(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"already closing", "no postponement"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := &computer{stop: refusesStop(t)}

			if name == "no postponement" {
				w := &installWindow{current: t.Context, owned: true, exited: make(chan struct{})}
				s := applicationnative.NewService(w, c.factory)

				if value, err := s.StartRollback(rollbackRequest()); value != nil || err == nil || w.active.Load() != 0 {
					t.Fatalf("rollback admitted=%+v %v", value, err)
				}

				return
			}

			s, w := nativeRollbackWindowFixture(t, c)
			w.refusal = context.Canceled

			initial, err := s.StartRollback(rollbackRequest())
			if err != nil {
				t.Fatal(err)
			}

			review := waitRollbackReview(t, s)
			if _, err := s.ConfirmRollback(initial.ID, nativeRollbackConsent(review.Review)); err != nil {
				t.Fatal(err)
			}

			if state := waitInstallation(t, s); state.Active || state.StopRequested || state.Restore != nil {
				t.Fatalf("state=%+v", state)
			}

			select {
			case <-w.exited:
				t.Fatal("refused rollback requested installer exit")
			default:
			}
		})
	}
}
