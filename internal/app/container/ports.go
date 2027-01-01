package container

import (
	"context"
	"net/http"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ports supplies what a feature asks for by a named type: the process owners,
// folders and services, and the operations of other features. A callback that is given
// a session runs within its lease.
func ports(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*watchsession.Manager, error) {
		return di.Need[*process.Runtime](r).Manager(), nil
	})
	di.Provide(r, func(r *di.Resolver) (*connect.SyncCoordinator, error) {
		return di.Need[*process.Runtime](r).Sync, nil
	})
	di.Provide(r, func(r *di.Resolver) (*activities.ActivityCoordinator, error) {
		return di.Need[*process.Runtime](r).Activities, nil
	})
	di.Provide(r, func(*di.Resolver) (*fit.Profile, error) { return fit.MustProfile(), nil })
	di.Provide(r, func(*di.Resolver) (watch.Discover, error) { return devicehost.Devices, nil })

	di.Provide(r, func(r *di.Resolver) (store.InstalledApps, error) {
		return di.Need[apps.Actions](r).Registry.Run, nil
	})
	di.Provide(r, func(r *di.Resolver) (updates.InstalledApps, error) {
		return di.Need[apps.Actions](r).Registry.Run, nil
	})
	di.Provide(r, func(r *di.Resolver) (watch.AppCount, error) {
		registry := di.Need[apps.Actions](r).Registry

		return func(ctx context.Context, sess *watchsession.Session) (int, error) {
			entries, err := registry.Run(ctx, sess)
			return len(entries), err
		}, nil
	})

	di.Provide(r, func(r *di.Resolver) (watch.SettingsChanges, error) {
		pending := di.Need[settings.Actions](r).Pending

		return func(ctx context.Context, sess *watchsession.Session, path string, file *fit.File) ([]string, bool, error) {
			changes, err := pending.Run(ctx, sess, path, file)
			if err != nil {
				return nil, false, err
			}

			return changes.Lines, changes.Own, nil
		}, nil
	})

	di.Provide(r, func(r *di.Resolver) (http.RoundTripper, error) { return di.Need[Host](r).Transport, nil })
	di.Provide(r, func(r *di.Resolver) (*ciqstore.Client, error) {
		return ciqstore.New(di.Need[Host](r).Transport, inCache(r, "appsettings")), nil
	})
	di.Provide(r, func(r *di.Resolver) (*settings.SnapshotStore, error) {
		return &settings.SnapshotStore{Dir: inCache(r, "settings")}, nil
	})
	di.Provide(r, func(r *di.Resolver) (apps.BackupDir, error) { return apps.BackupDir(inCache(r, "")), nil })
	di.Provide(r, func(r *di.Resolver) (upkeep.CacheDir, error) { return upkeep.CacheDir(inCache(r, "")), nil })
	di.Provide(r, func(r *di.Resolver) (watch.BackupRoot, error) { return watch.BackupRoot(inCache(r, "backups")), nil })
	di.Provide(r, func(r *di.Resolver) (activities.ExportDir, error) {
		return activities.ExportDir(inCache(r, "exports")), nil
	})

	di.Provide(r, func(r *di.Resolver) (connect.Config, error) {
		return connect.Config{CacheDir: inCache(r, ""), Deliveries: di.Need[*process.Runtime](r).Deliveries()}, nil
	})
	di.Provide(r, func(r *di.Resolver) (health.OpenAccount, error) {
		cloudFor := di.Need[connect.CloudFor](r)

		return func() health.AccountAccess {
			cloud := cloudFor(0)
			client := cloud.Client()

			return health.AccountAccess{Client: client, DisplayName: cloud.DisplayName, CacheDir: cloud.CacheDirectory(), ProfileID: client.ProfileID}
		}, nil
	})
	di.Provide(r, func(r *di.Resolver) (activities.OpenAccount, error) {
		open := di.Need[connect.OpenAccount](r)

		return func() activities.Account { return open() }, nil
	})
	di.Provide(r, func(r *di.Resolver) (activities.RestingHR, error) {
		return di.Need[health.Actions](r).RestingHR.Run, nil
	})
	di.Provide(r, func(r *di.Resolver) (workouts.Account, error) {
		return workoutAccount{di.Need[connect.OpenAccount](r)}, nil
	})
	di.Provide(r, func(r *di.Resolver) (workouts.DeliveryFor, error) {
		cloudFor := di.Need[connect.CloudFor](r)

		return func(epoch watchsession.ConnectionEpoch) workouts.Delivery {
			return workoutQueue{cloud: cloudFor(epoch)}
		}, nil
	})
}

// inCache names a folder in the cache of the host.
func inCache(r *di.Resolver, name string) string { return filepath.Join(di.Need[Host](r).Cache, name) }

// workoutAccount opens the account with its first request: some workout commands
// need none.
type workoutAccount struct{ open connect.OpenAccount }

func (a workoutAccount) GetJSON(ctx context.Context, path string, out any) error {
	return a.open().GetJSON(ctx, path, out)
}

func (a workoutAccount) SendJSON(ctx context.Context, method, path string, in, out any) error {
	return a.open().SendJSON(ctx, method, path, in, out)
}

func (a workoutAccount) PostForm(ctx context.Context, path string, out any) error {
	return a.open().PostForm(ctx, path, out)
}

// workoutQueue narrows Connect delivery to the workouts consumer contract.
type workoutQueue struct{ cloud *connect.Cloud }

func (q workoutQueue) DeviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return q.cloud.DeviceXML(ctx)
}

func (q workoutQueue) Deliver(ctx context.Context, request func() error) (pulled []connect.PulledFile, queued bool, err error) {
	return q.cloud.Deliver(ctx, "workouts", request)
}
