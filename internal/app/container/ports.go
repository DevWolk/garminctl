package container

import (
	"context"
	"io"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ports supplies what a feature asks for by a named type: the process owners,
// folders and services, and the operations of other features. Every reader and
// callback runs within the lease of the session it is given.
func ports(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*watchsession.Manager, error) {
		return di.Need[*process.Runtime](r).Manager(), nil
	})
	di.Provide(r, func(r *di.Resolver) (mcpx.Binder, error) {
		return di.Need[*process.Runtime](r).RequestContext, nil
	})
	di.Provide(r, func(r *di.Resolver) (*connect.SyncCoordinator, error) {
		return di.Need[*process.Runtime](r).Sync, nil
	})
	di.Provide(r, func(r *di.Resolver) (*health.ActivityCoordinator, error) {
		return di.Need[*process.Runtime](r).Activities, nil
	})
	di.Provide(r, func(*di.Resolver) (*fit.Profile, error) { return fit.MustProfile(), nil })
	di.Provide(r, func(*di.Resolver) (watch.Discover, error) { return devicehost.Devices, nil })

	di.Provide(r, func(r *di.Resolver) (apps.SchemaCacheFor, error) {
		return di.Need[*process.Runtime](r).AppSchemaCacheFor, nil
	})
	di.Provide(r, func(r *di.Resolver) (store.InstalledApps, error) {
		return di.Need[apps.Actions](r).Registry.Run, nil
	})
	di.Provide(r, func(r *di.Resolver) (updates.InstalledApps, error) {
		return di.Need[apps.Actions](r).Registry.Run, nil
	})
	di.Provide(r, func(r *di.Resolver) (updates.InvalidateFor, error) {
		cacheFor := di.Need[apps.SchemaCacheFor](r)
		return func(sess *watchsession.Session) func(uint64) { return cacheFor(sess).Reset }, nil
	})
	di.Provide(r, func(r *di.Resolver) (watch.AppCount, error) {
		registry := di.Need[apps.Actions](r).Registry

		return func(ctx context.Context, sess *watchsession.Session) (int, error) {
			entries, err := registry.Run(ctx, sess)
			return len(entries), err
		}, nil
	})

	di.Provide(r, func(*di.Resolver) (upkeep.CacheDir, error) { return paths.Cache, nil })
	di.Provide(r, func(*di.Resolver) (watch.BackupRoot, error) {
		return func() string { return filepath.Join(paths.Cache(), "backups") }, nil
	})
	// Garmin's satellite data service, its plain client and the cache folder
	// that keeps downloads and rate limits between runs.
	di.Provide(r, func(*di.Resolver) (upkeep.SatelliteConfig, error) {
		return upkeep.SatelliteConfig{BaseURL: upkeep.DefaultSatelliteURL, Client: upkeep.SatelliteHTTPClient, StateDir: filepath.Join(paths.Cache(), "satellite")}, nil
	})

	di.Provide(r, func(r *di.Resolver) (connect.Config, error) {
		cacheFor := di.Need[apps.SchemaCacheFor](r)

		return connect.Config{
			Invalidated: func(sess *watchsession.Session, generation uint64) { cacheFor(sess).Reset(generation) },
			CacheDir:    paths.Cache(),
			Claims:      di.Need[*process.Runtime](r).MessageClaims(),
		}, nil
	})
	di.Provide(r, func(r *di.Resolver) (health.AccessFor, error) {
		cloudFor := di.Need[connect.CloudFor](r)

		return func(sess *watchsession.Session) health.AccountAccess {
			cloud := cloudFor(sess)
			client := cloud.Client()

			return health.AccountAccess{Client: client, DisplayName: cloud.DisplayName, DeviceXML: cloud.DeviceXML, CacheDir: cloud.CacheDirectory(), ProfileID: client.ProfileID}
		}, nil
	})
	di.Provide(r, func(*di.Resolver) (health.ExportDir, error) {
		return func() string { return filepath.Join(paths.Cache(), "exports") }, nil
	})
	di.Provide(r, func(r *di.Resolver) (workouts.Account, error) {
		return workoutAccount{di.Need[connect.OpenAccount](r)}, nil
	})
	di.Provide(r, func(r *di.Resolver) (workouts.DeliveryFor, error) {
		cloudFor := di.Need[connect.CloudFor](r)
		return func(sess *watchsession.Session) workouts.Delivery { return workoutQueue{cloud: cloudFor(sess)} }, nil
	})
}

// workoutAccount opens the account with its first request: some workout commands
// need none.
type workoutAccount struct{ open connect.OpenAccount }

func (a workoutAccount) GetJSON(ctx context.Context, path string, out any) error {
	return a.open().GetJSON(ctx, path, out)
}

func (a workoutAccount) SendJSON(ctx context.Context, method, path string, in, out any) error {
	return a.open().SendJSON(ctx, method, path, in, out)
}

func (a workoutAccount) SendForm(ctx context.Context, method, path string, body io.Reader, out any) error {
	return a.open().SendForm(ctx, method, path, body, out)
}

// workoutQueue narrows Connect delivery to the workouts consumer contract.
// Each result is used only while the supplied Session's lease remains held.
type workoutQueue struct{ cloud *connect.Cloud }

func (q workoutQueue) DeviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return q.cloud.DeviceXML(ctx)
}

func (q workoutQueue) PullQueued(ctx context.Context) ([]connect.PulledFile, error) {
	return q.cloud.PullQueued(ctx, "workouts")
}
