package watch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// BackupRequest names the destination and top-level folders to skip.
type BackupRequest struct {
	Destination string
	Skip        []string
}

// BackupResult counts successfully copied files and bytes.
type BackupResult struct {
	Files int
	Bytes int
}

// stepwise borrows the watch anew for every file.
type stepwise struct {
	watch *watchsession.Manager
	epoch watchsession.ConnectionEpoch
}

func (s stepwise) List(ctx context.Context, path string) ([]device.Entry, error) {
	return s.watch.UseAt(ctx, s.epoch, func(ctx context.Context, sess *watchsession.Session) ([]device.Entry, error) {
		return sess.List(ctx, path)
	})
}

func (s stepwise) ReadFile(ctx context.Context, path string) ([]byte, error) {
	return s.watch.UseAt(ctx, s.epoch, func(ctx context.Context, sess *watchsession.Session) ([]byte, error) {
		return sess.ReadFile(ctx, path)
	})
}

// BackupObserver hears of every file.
type BackupObserver struct {
	Copied  func(path string, bytes int)
	Skipped func(path string, err error)
}

// BackupAction copies the storage of the watch into a folder the caller names.
type BackupAction struct{ watch *watchsession.Manager }

// Run tells the observer of every file.
func (a BackupAction) Run(ctx context.Context, request BackupRequest, observer BackupObserver) (*BackupResult, error) {
	return copyStorage(ctx, a.watch, request, observer)
}

// CacheBackup is a backup in a folder garminctl chose.
type CacheBackup struct {
	BackupResult

	Destination string
	Skipped     int // files that could not be read
}

// BackupToCacheAction copies the storage of the watch into a new folder of the
// cache. The caller cannot choose the folder, so it cannot write elsewhere.
type BackupToCacheAction struct {
	watch *watchsession.Manager
	root  BackupRoot
}

// Run leaves out the top-level folders in skip; nil leaves out the media. A copy
// that fails is deleted: nobody would learn where it is.
func (a BackupToCacheAction) Run(ctx context.Context, skip []string) (*CacheBackup, error) {
	if skip == nil {
		skip = []string{"Music", "Podcasts", "Audiobooks"}
	}

	parent := string(a.root)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp(parent, time.Now().Format("20060102-150405")+"-*")
	if err != nil {
		return nil, err
	}

	out := &CacheBackup{Destination: dir}

	result, err := copyStorage(ctx, a.watch, BackupRequest{Destination: dir, Skip: skip}, BackupObserver{Skipped: func(string, error) { out.Skipped++ }})
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}

	out.BackupResult = *result

	return out, nil
}

// copyStorage copies files beneath an os.Root, preserving the existing
// best-effort read policy. It borrows the watch for one file at a time: a full copy
// may take longer than one lease lasts.
func copyStorage(ctx context.Context, watch *watchsession.Manager, request BackupRequest, observer BackupObserver) (*BackupResult, error) {
	return watch.Job(ctx, func(ctx context.Context, epoch watchsession.ConnectionEpoch) (*BackupResult, error) {
		if err := os.MkdirAll(request.Destination, 0o750); err != nil {
			return nil, err
		}

		root, err := os.OpenRoot(request.Destination)
		if err != nil {
			return nil, err
		}
		defer root.Close()

		b := &backupRun{source: stepwise{watch, epoch}, observer: observer, root: root, skip: map[string]bool{}}

		for _, s := range request.Skip {
			if s = strings.TrimSpace(s); s != "" {
				b.skip[strings.ToLower(s)] = true
			}
		}

		if err := b.walk(ctx, ""); err != nil {
			return nil, err
		}

		return &b.result, nil
	})
}

type backupRun struct {
	source   stepwise
	observer BackupObserver
	root     *os.Root
	skip     map[string]bool
	result   BackupResult
}

func (b *backupRun) walk(ctx context.Context, dir string) error {
	entries, err := b.source.List(ctx, dir)
	if err != nil {
		return err
	}

	for _, e := range entries {
		p := e.Name
		if dir != "" {
			p = dir + "/" + e.Name
		}

		if dir == "" && b.skip[strings.ToLower(e.Name)] {
			continue
		}

		if e.Dir {
			if err := b.walk(ctx, p); err != nil {
				return err
			}

			continue
		}

		if err := b.copyFile(ctx, p); err != nil {
			return err
		}
	}

	return nil
}

func (b *backupRun) copyFile(ctx context.Context, p string) error {
	data, err := b.source.ReadFile(ctx, p)
	if _, refused := errors.AsType[*watchsession.OpenError](err); refused {
		return err // the watch is not lent any more: that is no fault of this file
	}

	if err != nil {
		if lost := device.Lost(ctx, err); lost != nil {
			return lost
		}

		if b.observer.Skipped != nil {
			b.observer.Skipped(p, err)
		}

		return nil
	}

	rel := filepath.FromSlash(p)
	if dir := filepath.Dir(rel); dir != "." {
		if err := b.root.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}

	if err := b.root.WriteFile(rel, data, 0o600); err != nil {
		return err
	}

	b.result.Files++

	b.result.Bytes += len(data)
	if b.observer.Copied != nil {
		b.observer.Copied(p, len(data))
	}

	return nil
}
