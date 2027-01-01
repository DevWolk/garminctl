package watch_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const backupMissingPath = "missing"

// backupWatch lists entries and reads all of them but one.
type backupWatch struct {
	device.Device

	entries []device.Entry
	err     error
}

func (backupWatch) Close() error { return nil }

func (d backupWatch) List(context.Context, string) ([]device.Entry, error) { return d.entries, nil }

func (d backupWatch) Read(_ context.Context, path string) ([]byte, error) {
	if path == backupMissingPath {
		return nil, d.err
	}

	return []byte{1, 2, 3}, nil
}

func backupManager(t *testing.T, dev device.Device) *watchsession.Manager {
	t.Helper()

	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })

	t.Cleanup(func() {
		if err := manager.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	return manager
}

func backupAction(manager *watchsession.Manager) watch.BackupAction {
	return watch.New(manager, nil, nil, nil, "", nil).Backup
}

func TestBackupRetainsReadFailurePolicy(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		err      error
		terminal bool
	}{
		{name: "missing", err: device.ErrNotFound},
		{name: "ordinary read failure", err: errors.New("synthetic read failure")},
		{name: "cancel", err: context.Canceled, terminal: true},
		{name: "deadline", err: context.DeadlineExceeded, terminal: true},
		{name: "disconnect", err: device.ErrDisconnected, terminal: true},
		{name: "disconnect with deadline", err: errors.Join(device.ErrDisconnected, context.DeadlineExceeded), terminal: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			source := backupWatch{entries: []device.Entry{{Name: backupMissingPath}, {Name: "good"}}, err: test.err}
			skipped, copied := 0, 0
			observer := watch.BackupObserver{
				Skipped: func(path string, err error) {
					skipped++

					if path != backupMissingPath || !errors.Is(err, test.err) {
						t.Errorf("skip path=%s error=%v", path, err)
					}
				},
				Copied: func(path string, size int) {
					copied++

					if path != "good" || size != 3 {
						t.Errorf("copied path=%s size=%d", path, size)
					}
				},
			}

			result, err := backupAction(backupManager(t, source)).Run(t.Context(), watch.BackupRequest{Destination: t.TempDir()}, observer)
			if test.terminal {
				if !errors.Is(err, test.err) || result != nil || copied != 0 || skipped != 0 {
					t.Fatalf("terminal backup result=%+v error=%v copied=%d skipped=%d", result, err, copied, skipped)
				}

				return
			}

			if err != nil || copied != 1 || skipped != 1 {
				t.Fatalf("partial backup result=%+v error=%v copied=%d skipped=%d", result, err, copied, skipped)
			}

			requireBackupResult(t, result, watch.BackupResult{Files: 1, Bytes: 3})
		})
	}
}

func TestBackupCannotEscapeDestinationThroughReportedNames(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	manager := backupManager(t, backupWatch{entries: []device.Entry{{Name: "../escape.bin"}}})

	result, err := backupAction(manager).Run(t.Context(), watch.BackupRequest{Destination: filepath.Join(parent, "dest")}, watch.BackupObserver{})
	if err == nil || result != nil {
		t.Fatalf("escaping name accepted: result=%+v error=%v", result, err)
	}

	if _, err := os.Stat(filepath.Join(parent, "escape.bin")); !os.IsNotExist(err) {
		t.Fatalf("backup escaped destination: %v", err)
	}
}

func requireBackupResult(t *testing.T, got *watch.BackupResult, want watch.BackupResult) {
	t.Helper()

	if got == nil || *got != want {
		t.Fatalf("backup result=%+v want %+v", got, want)
	}
}

func TestBackupToCacheChoosesANewFolderAndLeavesOutMedia(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "backups")
	manager := backupManager(t, backupWatch{entries: []device.Entry{{Name: backupMissingPath}, {Name: "good"}, {Name: "Music"}, {Name: "Podcasts"}, {Name: "Audiobooks"}}, err: device.ErrNotFound})
	action := watch.New(manager, nil, nil, nil, watch.BackupRoot(root), nil).BackupToCache

	first, err := action.Run(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	want := watch.CacheBackup{Files: 1, Bytes: 3, Destination: first.Destination, Skipped: 1}
	if *first != want || filepath.Dir(first.Destination) != root {
		t.Fatalf("backup=%+v, want %+v", first, want)
	}

	if data, err := os.ReadFile(filepath.Join(first.Destination, "good")); err != nil || len(data) != 3 {
		t.Fatalf("copied file=%v error=%v", data, err)
	}

	second, err := action.Run(t.Context(), []string{})
	if err != nil || second.Destination == first.Destination || second.Files != 4 {
		t.Fatalf("backup with media=%+v error=%v", second, err)
	}
}

func TestAFailedBackupToCacheLeavesNoFolder(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	manager := backupManager(t, backupWatch{entries: []device.Entry{{Name: "first"}, {Name: backupMissingPath}}, err: device.ErrDisconnected})

	backup, err := watch.New(manager, nil, nil, nil, watch.BackupRoot(root), nil).BackupToCache.Run(t.Context(), nil)
	if !errors.Is(err, device.ErrDisconnected) || backup != nil {
		t.Fatalf("backup=%+v error=%v", backup, err)
	}

	if left, err := os.ReadDir(root); err != nil || len(left) != 0 {
		t.Fatalf("left %v, %v", left, err)
	}
}

// stepWatch calls check in every operation of a watch.
type stepWatch struct {
	device.Device

	check func()
}

func (d stepWatch) List(ctx context.Context, path string) ([]device.Entry, error) {
	d.check()
	return d.Device.List(ctx, path)
}

func (d stepWatch) Read(ctx context.Context, path string) ([]byte, error) {
	d.check()
	return d.Device.Read(ctx, path)
}

// A full copy may take longer than one lease lasts, and others may use the watch
// while a file is written to the disk.
func TestBackupBorrowsTheWatchForEachFile(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Watch(t)

	var manager *watchsession.Manager

	operations := 0
	manager = backupManager(t, stepWatch{Device: dev, check: func() {
		operations++

		if state := manager.Gate().Snapshot(); state.Operations != 1 || state.Jobs != 1 {
			t.Errorf("while the watch is read = %+v", state)
		}
	}})

	copied := 0
	observer := watch.BackupObserver{Copied: func(string, int) {
		copied++

		if state := manager.Gate().Snapshot(); state.Operations != 0 || state.Jobs != 1 {
			t.Errorf("while a file is written = %+v", state)
		}
	}}

	if _, err := backupAction(manager).Run(t.Context(), watch.BackupRequest{Destination: t.TempDir()}, observer); err != nil || copied == 0 || operations <= copied {
		t.Fatalf("error=%v files=%d operations=%d", err, copied, operations)
	}

	if state := manager.Gate().Snapshot(); state.Operations != 0 || state.Jobs != 0 {
		t.Fatalf("after the backup = %+v", state)
	}
}

func TestAStoppingApplicationEndsABackup(t *testing.T) {
	t.Parallel()

	root, reads := t.TempDir(), 0

	var manager *watchsession.Manager

	manager = backupManager(t, stepWatch{Device: backupWatch{entries: []device.Entry{{Name: "first"}, {Name: "second"}}}, check: func() {
		if reads++; reads == 2 { // the first is the listing
			manager.Gate().Stop()
		}
	}})

	backup, err := watch.New(manager, nil, nil, nil, watch.BackupRoot(root), nil).BackupToCache.Run(t.Context(), nil)
	if left, readErr := os.ReadDir(root); !errors.Is(err, lifecycle.ErrStopped) || readErr != nil || len(left) != 0 {
		t.Fatalf("backup=%+v error=%v, left %v, %v", backup, err, left, readErr)
	}
}

func TestBackupToCacheRunsAsAJob(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Watch(t)

	var manager *watchsession.Manager

	manager = backupManager(t, stepWatch{Device: dev, check: func() {
		if state := manager.Gate().Snapshot(); state.Operations != 1 || state.Jobs != 1 {
			t.Errorf("while the watch is read = %+v", state)
		}
	}})

	backup, err := watch.New(manager, nil, nil, nil, watch.BackupRoot(t.TempDir()), nil).BackupToCache.Run(t.Context(), nil)
	if err != nil || backup.Files == 0 {
		t.Fatalf("backup=%+v error=%v", backup, err)
	}
}

func TestBackupDoesNotGoOnWithAnotherConnection(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Watch(t)
	opened, copied := 0, 0
	manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
		opened++
		return dev, nil
	})

	t.Cleanup(manager.Drop)

	observer := watch.BackupObserver{Copied: func(string, int) {
		copied++

		manager.Drop()
	}}

	result, err := backupAction(manager).Run(t.Context(), watch.BackupRequest{Destination: t.TempDir()}, observer)
	if !errors.Is(err, watchsession.ErrSessionChanged) || result != nil || copied != 1 || opened != 1 {
		t.Fatalf("backup = %+v, %v after %d files and %d openings", result, err, copied, opened)
	}
}
