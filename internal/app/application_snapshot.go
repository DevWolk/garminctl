package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/hostfile"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

var errApplicationDataDirectory = errors.New("application data directory is unavailable")

type applicationDataSnapshots struct{ build string }

// ownedDataSnapshots ties each copy to the owned backend: a copy needs its
// maintenance and ends with it.
type ownedDataSnapshots struct {
	applicationDataSnapshots

	bind func(context.Context) (context.Context, context.CancelFunc, error)
}

func (s ownedDataSnapshots) Create(ctx context.Context, info application.PreflightInfo) (*application.DataSnapshot, error) {
	bound, cancel, err := s.bind(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	return s.applicationDataSnapshots.Create(bound, info)
}

// ForgetApplicationSessionCopies deletes the saved Connect session and pending
// verification state from every application data backup, so that signing out
// leaves no copy a later restore could bring back. The backups stay usable.
func ForgetApplicationSessionCopies(ctx context.Context) error {
	_, backups, ok := applicationDataRoot()
	if !ok {
		return errApplicationDataDirectory
	}

	name := filepath.Base(gc.DefaultStorePath())

	return hostfile.NewSnapshotReader(backups).Forget(ctx, application.StateAreaConfig, name, name+".mfa")
}

// pruneApplicationBackups keeps the newest backups once a forward update was
// handed to the installer. Pruning earlier would let each refused or cancelled
// attempt evict a backup that an older version's rollback needs. A leftover that
// cannot be removed now must not fail the update.
func pruneApplicationBackups(ctx context.Context) {
	_, backups, ok := applicationDataRoot()
	if !ok {
		return
	}

	if err := hostfile.NewSnapshotReader(backups).Prune(ctx, application.RetainedBackups); err != nil {
		slog.Warn("application backup retention left files behind", "error", err)
	}
}

type applicationBackupMetadata struct {
	Current, Update application.PackageRecord
	Formats         *application.StateFormats `json:",omitempty"`
}

func (s applicationDataSnapshots) Create(ctx context.Context, info application.PreflightInfo) (*application.DataSnapshot, error) {
	config, backups, ok := applicationDataRoot()
	if !ok {
		return nil, errApplicationDataDirectory
	}

	value := applicationBackupMetadata{Current: info.Current, Update: info.Update}
	if s.build != "" && s.build == info.Current.Tag && s.build == info.Inventory.CLI.Version {
		formats := application.CurrentStateFormats()
		value.Formats = &formats
	}

	metadata, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	store := hostfile.NewSnapshotStore(backups, applicationSnapshotSources(config), applicationSnapshotPath)

	result, err := store.Create(ctx, metadata)
	if err != nil {
		return nil, err
	}

	var bytes int64
	for _, file := range result.Files {
		bytes += file.Bytes
	}

	return &application.DataSnapshot{ID: result.ID, Directory: result.Directory, Files: len(result.Files), Bytes: bytes}, nil
}

func applicationSnapshotPath(area, relative string) hostfile.SnapshotKind {
	switch application.StatePath(area, relative) {
	case application.StateFile:
		return hostfile.SnapshotFile
	case application.StateDirectory:
		return hostfile.SnapshotDirectory
	default:
		return hostfile.SnapshotIgnore
	}
}

func (b *ApplicationBackend) snapshotContextFor(address string, owned bool) func(context.Context) (context.Context, context.CancelFunc, error) {
	return func(ctx context.Context) (context.Context, context.CancelFunc, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		if !owned {
			return nil, nil, errors.New("application data backup requires the owned backend")
		}

		runtime, err := b.current(address)
		if err != nil {
			return nil, nil, err
		}

		if runtime.Manager().Gate().Snapshot().State != lifecycle.Maintenance {
			return nil, nil, errors.New("application data backup requires active maintenance")
		}

		bound, cancel := runtime.RequestContext(ctx)

		return bound, cancel, nil
	}
}
