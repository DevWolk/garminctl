package watch

import (
	"context"
	"fmt"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ListFilesAction lists a folder of the watch in transport order.
type ListFilesAction struct{}

// Run lists dir; "" is the storage root.
func (ListFilesAction) Run(ctx context.Context, sess *watchsession.Session, dir string) ([]device.Entry, error) {
	return sess.List(ctx, dir)
}

// ReadFileAction reads one file of the watch.
type ReadFileAction struct{}

// Run returns the content of the file at p.
func (ReadFileAction) Run(ctx context.Context, sess *watchsession.Session, p string) ([]byte, error) {
	return sess.ReadFile(ctx, p)
}

// WriteFileAction writes one file. The session refuses the files the watch
// maintains itself.
type WriteFileAction struct{}

// Run writes data to p.
func (WriteFileAction) Run(ctx context.Context, sess *watchsession.Session, p string, data []byte) error {
	return sess.WriteFile(ctx, p, data)
}

// DeleteFileAction deletes one file.
type DeleteFileAction struct{}

// Preview returns the file Run would delete and refuses a folder.
func (DeleteFileAction) Preview(ctx context.Context, sess *watchsession.Session, p string) (device.Entry, error) {
	entry, err := sess.Stat(ctx, p)
	if err != nil {
		return device.Entry{}, err
	}

	if entry.Dir {
		return device.Entry{}, fmt.Errorf("%s is a folder; only files can be deleted", p)
	}

	return entry, nil
}

// Run deletes the file at p. There is no undo.
func (DeleteFileAction) Run(ctx context.Context, sess *watchsession.Session, p string) error {
	return sess.DeleteFile(ctx, p)
}

// MakeDirectoryAction creates one folder.
type MakeDirectoryAction struct{}

// Run creates the folder p.
func (MakeDirectoryAction) Run(ctx context.Context, sess *watchsession.Session, p string) error {
	return sess.Mkdir(ctx, p)
}
