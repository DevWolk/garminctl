// Package native supplies application reads and package preparation to a native host.
package native

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/application"
)

const phaseCanceling = "canceling"

// Scope borrows the host's existing admission, cancellation and join boundary.
type Scope interface {
	Acquire() (context.Context, func(), error)
	Backend() (string, bool, error)
}

// Factory builds the feature's actions without IO once the window knows its
// backend: the address, and whether the window owns it.
type Factory func(address string, owned bool) (application.Actions, error)

// Service exposes application metadata and window-owned package preparation.
type Service struct {
	scope        Scope
	factory      Factory
	mu           sync.Mutex
	actions      *application.Actions
	operationMu  sync.Mutex
	operation    *downloadOperation
	nextDownload uint64
	installation *installationOperation
	nextInstall  uint64
}

// NewService constructs no runtime, requests or background work.
func NewService(scope Scope, factory Factory) *Service {
	return &Service{scope: scope, factory: factory}
}

// Info reads independent desktop, CLI and backend observations.
func (s *Service) Info() (*application.InventoryResult, error) {
	return invokeRead(s, func(ctx context.Context, a *application.Actions) (*application.InventoryResult, error) {
		return a.ReadInventory.Run(ctx)
	})
}

// History reads saved releases with current channel policy, without network IO.
func (s *Service) History(includePrerelease bool) (*application.ReleaseHistoryResult, error) {
	return invokeRead(s, func(ctx context.Context, a *application.Actions) (*application.ReleaseHistoryResult, error) {
		return a.ReadReleaseHistory.Run(ctx, includePrerelease)
	})
}

// Check explicitly refreshes releases, with visible cached fallback on failure.
func (s *Service) Check(includePrerelease bool) (*application.ReleaseHistoryResult, error) {
	return invokeRead(s, func(ctx context.Context, a *application.Actions) (*application.ReleaseHistoryResult, error) {
		return a.CheckReleaseHistory.Run(ctx, includePrerelease)
	})
}

func invokeRead[T any](s *Service, read func(context.Context, *application.Actions) (*T, error)) (*T, error) {
	if s.scope == nil {
		return nil, errors.New("native window is not configured")
	}

	ctx, release, err := s.scope.Acquire()
	if err != nil {
		return nil, err
	}
	defer release()

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	actions, err := s.source()
	if err != nil {
		return nil, err
	}

	result, err := read(ctx, actions)
	if canceled := ctx.Err(); canceled != nil {
		return nil, canceled
	}

	return result, err
}

// source builds the actions once: the backend of a window does not change.
func (s *Service) source() (*application.Actions, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.actions != nil {
		return s.actions, nil
	}

	if s.factory == nil {
		return nil, errors.New("application information is not configured")
	}

	address, owned, err := s.scope.Backend()
	if err != nil {
		return nil, err
	}

	actions, err := s.factory(address, owned)
	if err != nil {
		return nil, err
	}

	s.actions = &actions

	return s.actions, nil
}
