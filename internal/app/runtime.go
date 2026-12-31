// Package app assembles process owners and transport shells. Feature behavior
// belongs to the feature packages; shells receive their dependencies from here.
package app

import (
	"context"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// NewRuntime creates the owners of the watch and of the jobs of one process.
func NewRuntime(ctx context.Context, open watchsession.Opener, host container.Host) *process.Runtime {
	return process.New(ctx, open, host.Cache)
}
