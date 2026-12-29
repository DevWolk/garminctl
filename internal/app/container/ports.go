package container

import (
	"context"
	"path/filepath"

	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	watchcli "github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ports supplies what a feature asks for by a named type: the process owners,
// folders and services, and the operations of other features. Every reader and
// callback runs within the lease of the session it is given.
var ports = do.Package(
	do.Lazy(func(i do.Injector) (*watchsession.Manager, error) {
		return do.MustInvoke[*process.Runtime](i).Manager(), nil
	}),
	do.Lazy(func(i do.Injector) (mcpx.Binder, error) {
		return do.MustInvoke[*process.Runtime](i).RequestContext, nil
	}),
	do.Lazy(func(i do.Injector) (*connect.SyncCoordinator, error) {
		return do.MustInvoke[*process.Runtime](i).Sync, nil
	}),
	do.Lazy(func(i do.Injector) (*health.ActivityCoordinator, error) {
		return do.MustInvoke[*process.Runtime](i).Activities, nil
	}),
	do.Lazy(func(do.Injector) (*fit.Profile, error) { return fit.MustProfile(), nil }),
	do.Lazy(func(do.Injector) (watchcli.Discover, error) { return devicehost.Devices, nil }),

	do.Lazy(func(i do.Injector) (apps.SchemaCacheFor, error) {
		return do.MustInvoke[*process.Runtime](i).AppSchemaCacheFor, nil
	}),
	do.Lazy(func(i do.Injector) (store.InstalledApps, error) {
		return do.MustInvoke[apps.Actions](i).Registry.Run, nil
	}),
	do.Lazy(func(i do.Injector) (updates.InstalledApps, error) {
		return do.MustInvoke[apps.Actions](i).Registry.Run, nil
	}),
	do.Lazy(func(i do.Injector) (updates.InvalidateFor, error) {
		cacheFor := do.MustInvoke[apps.SchemaCacheFor](i)
		return func(sess *watchsession.Session) func(uint64) { return cacheFor(sess).Reset }, nil
	}),
	do.Lazy(func(i do.Injector) (watch.AppCount, error) {
		registry := do.MustInvoke[apps.Actions](i).Registry

		return func(ctx context.Context, sess *watchsession.Session) (int, error) {
			entries, err := registry.Run(ctx, sess)
			return len(entries), err
		}, nil
	}),

	do.Lazy(func(do.Injector) (*settings.SnapshotStore, error) { return settings.DefaultSnapshotStore(), nil }),
	do.Lazy(func(do.Injector) (upkeep.CacheDir, error) { return paths.Cache, nil }),
	do.Lazy(func(do.Injector) (watch.BackupRoot, error) {
		return func() string { return filepath.Join(paths.Cache(), "backups") }, nil
	}),
	// Garmin's satellite data service, its plain client and the cache folder
	// that keeps downloads and rate limits between runs.
	do.Lazy(func(do.Injector) (upkeep.SatelliteConfig, error) {
		return upkeep.SatelliteConfig{BaseURL: upkeep.DefaultSatelliteURL, Client: upkeep.SatelliteHTTPClient, StateDir: filepath.Join(paths.Cache(), "satellite")}, nil
	}),

	do.Lazy(func(i do.Injector) (connect.Config, error) {
		cacheFor := do.MustInvoke[apps.SchemaCacheFor](i)

		return connect.Config{
			Invalidated: func(sess *watchsession.Session, generation uint64) { cacheFor(sess).Reset(generation) },
			Claims:      do.MustInvoke[*process.Runtime](i).MessageClaims(),
		}, nil
	}),
	do.Lazy(func(i do.Injector) (health.AccessFor, error) {
		cloudFor := do.MustInvoke[connect.CloudFor](i)

		return func(sess *watchsession.Session) health.AccountAccess {
			cloud := cloudFor(sess)
			client := cloud.Client()

			return health.AccountAccess{Client: client, DisplayName: cloud.DisplayName, DeviceXML: cloud.DeviceXML, CacheDir: cloud.CacheDirectory(), ProfileID: client.ProfileID}
		}, nil
	}),
	do.Lazy(func(i do.Injector) (workouts.Account, error) { return do.MustInvoke[*gc.Client](i), nil }),
	do.Lazy(func(i do.Injector) (workouts.DeliveryFor, error) {
		cloudFor := do.MustInvoke[connect.CloudFor](i)
		return func(sess *watchsession.Session) workouts.Delivery { return workoutQueue{cloud: cloudFor(sess)} }, nil
	}),
)

// workoutQueue narrows Connect delivery to the workouts consumer contract.
// Each result is used only while the supplied Session's lease remains held.
type workoutQueue struct{ cloud *connect.Cloud }

func (q workoutQueue) DeviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return q.cloud.DeviceXML(ctx)
}

func (q workoutQueue) PullQueued(ctx context.Context) ([]connect.PulledFile, error) {
	return q.cloud.PullQueued(ctx, "workouts")
}
