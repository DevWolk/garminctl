package testdump

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// Watch returns a dump with stable transport metadata for contract snapshots.
// File contents use the shared fixtures; Info, listing order/times and Storage are
// synthetic inputs rather than values normalized out of an adapter response.
func Watch(tb testing.TB) (device.Device, string) {
	tb.Helper()

	root := Root(tb)
	for _, dir := range []string{"GARMIN/NewFiles", "Music", "Podcasts", "Audiobooks"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o750); err != nil {
			tb.Fatal(err)
		}
	}

	for path, data := range map[string][]byte{
		"GARMIN/notes.txt":              []byte("synthetic text\n"),
		"GARMIN/sample.bin":             {0, 1, 2, 3},
		"GARMIN/NewFiles/pending-a.FIT": []byte("pending-a"),
		"GARMIN/NewFiles/pending-b.FIT": []byte("pending-b"),
		"Music/song.mp3":                []byte("synthetic audio"),
		"Podcasts/episode.mp3":          []byte("synthetic podcast"),
		"Audiobooks/chapter.mp3":        []byte("synthetic audiobook"),
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), data, 0o600); err != nil {
			tb.Fatal(err)
		}
	}

	dev, err := OpenWatch(root)
	if err != nil {
		tb.Fatal(err)
	}

	tb.Cleanup(func() { _ = dev.Close() }) // Windows deletes no folder that is open

	return dev, root
}

// OpenWatch reopens an existing fixture with the same synthetic transport data.
// The caller owns the returned handle, including when no managed lease opens it.
func OpenWatch(root string) (device.Device, error) {
	dir, err := device.NewDirFS(root)
	if err != nil {
		return nil, err
	}

	return &contractWatch{Device: dir}, nil
}

type contractWatch struct{ device.Device }

func (*contractWatch) Info() device.Info {
	return device.Info{ID: "fixture:watch", Name: "Fixture watch", Manufacturer: "Garmin", Description: "synthetic transport"}
}

func (d *contractWatch) List(ctx context.Context, path string) ([]device.Entry, error) {
	entries, err := d.Device.List(ctx, path)
	if err != nil {
		return nil, err
	}

	for i := range entries {
		entries[i].Modified = "2000-01-02T03:04:05"
	}

	slices.SortFunc(entries, func(a, b device.Entry) int { return strings.Compare(a.Name, b.Name) })

	return entries, nil
}

func (*contractWatch) Storage(context.Context) (device.Storage, error) {
	return device.Storage{CapacityBytes: 1_000_000_000, FreeBytes: 750_000_000, Description: "synthetic storage"}, nil
}
