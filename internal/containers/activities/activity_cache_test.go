package activities

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type activityBarrierDevice struct {
	device.Device
	mu           sync.Mutex
	reads        map[string]int
	blocked      string
	entered      chan struct{}
	gate         <-chan struct{}
	trace        chan string
	ignoreCancel bool
	reason       error // a cancelled read names it
	closeOnce    sync.Once
	closeErr     error
}

func (d *activityBarrierDevice) List(ctx context.Context, path string) ([]device.Entry, error) {
	entries, err := d.Device.List(ctx, path)
	if path == "GARMIN/Activity" {
		slices.SortFunc(entries, func(a, b device.Entry) int { return strings.Compare(a.Name, b.Name) })
	}

	return entries, err
}

func (d *activityBarrierDevice) Close() error {
	d.closeOnce.Do(func() { d.closeErr = d.Device.Close() })
	return d.closeErr
}

func (d *activityBarrierDevice) Read(ctx context.Context, path string) ([]byte, error) {
	if strings.HasPrefix(path, "GARMIN/Activity/") {
		if d.trace != nil {
			d.trace <- path
		}

		d.mu.Lock()
		d.reads[path]++
		first := d.reads[path] == 1 && path == d.blocked
		d.mu.Unlock()

		if first {
			close(d.entered)

			if d.ignoreCancel {
				<-d.gate
				return d.Device.Read(ctx, path)
			}

			select {
			case <-d.gate:
			case <-ctx.Done():
				return nil, errors.Join(ctx.Err(), d.reason)
			}
		}
	}

	return d.Device.Read(ctx, path)
}

func activityTestDevice(t *testing.T, count int) (*activityBarrierDevice, []device.Entry) {
	t.Helper()
	root := testdump.Root(t)

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile("../../ship/fit/testdata/WalkingWalk.fit")
	if err != nil {
		t.Fatal(err)
	}

	entries := make([]device.Entry, count)
	for i := range count {
		name := fmt.Sprintf("activity-%02d.fit", i)
		if err := dev.Write(t.Context(), "GARMIN/Activity/"+name, data); err != nil {
			t.Fatal(err)
		}

		entries[i] = device.Entry{Name: name, Size: int64(len(data))}
	}

	tracked := &activityBarrierDevice{Device: dev, reads: make(map[string]int), entered: make(chan struct{})}

	t.Cleanup(func() {
		if err := tracked.Close(); err != nil {
			t.Error(err)
		}
	})

	return tracked, entries
}

func waitActivityBarrier(t *testing.T, entered <-chan struct{}) {
	t.Helper()

	select {
	case <-entered:
	case <-time.After(testdump.Patience):
		t.Fatal("activity barrier was not reached")
	}
}

func awaitActivityResult(t *testing.T, done <-chan error) {
	t.Helper()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(testdump.Patience):
		t.Fatal("activity job did not finish")
	}
}

func TestActivityCacheMergeRetainsConcurrentIndependentEntries(t *testing.T) {
	t.Parallel()
	dev, entries := activityTestDevice(t, 2)

	gate := make(chan struct{})
	defer close(gate)

	dev.gate, dev.blocked = gate, "GARMIN/Activity/"+entries[0].Name
	svc := newActivityReader(fit.MustProfile(), watchsession.New(dev))
	cache := &summaryCache{folder: t.TempDir()}

	done := make(chan error, 1)
	go func() { done <- svc.decodeInto(t.Context(), cache, 1, entries[0]) }()

	waitActivityBarrier(t, dev.entered)

	if err := newActivityReader(fit.MustProfile(), watchsession.New(dev)).decodeInto(t.Context(), cache, 1, entries[1]); err != nil {
		t.Fatal(err)
	}

	gate <- struct{}{}

	awaitActivityResult(t, done)

	if kept := cache.read(1); len(kept.Entries) != 2 {
		t.Fatalf("independent cache entry lost: %v", kept.Entries)
	}
}

func TestSummariesAddedAtOnceAreAllKept(t *testing.T) {
	t.Parallel()

	cache := &summaryCache{folder: t.TempDir()}

	var adding sync.WaitGroup

	for i := range 50 {
		adding.Go(func() {
			if err := cache.add(1, keptSummary{File: strconv.Itoa(i)}); err != nil {
				t.Error(err)
			}
		})
	}

	adding.Wait()

	if kept := cache.read(1); len(kept.Entries) != 50 {
		t.Fatalf("%d of 50 summaries are kept", len(kept.Entries))
	}
}

// A page that waits for the decoding lists the activities every few seconds.
func TestAListingThatChangesNothingWritesNothing(t *testing.T) {
	t.Parallel()

	cache := &summaryCache{folder: t.TempDir()}
	if err := cache.notePending(1, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(cache.path(1)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the file was written: %v", err)
	}
}

func TestDecodingSkipsAFileThatIsInTheCache(t *testing.T) {
	t.Parallel()
	dev, entries := activityTestDevice(t, 1)

	reader := newActivityReader(fit.MustProfile(), watchsession.New(dev))
	cache := &summaryCache{folder: t.TempDir()}

	for range 2 {
		if err := reader.decodeInto(t.Context(), cache, 1, entries[0]); err != nil {
			t.Fatal(err)
		}
	}

	if n := dev.reads["GARMIN/Activity/"+entries[0].Name]; n != 1 {
		t.Fatalf("the file was read %d times", n)
	}

	entries[0].Size++ // another recording under the same name

	if err := reader.decodeInto(t.Context(), cache, 1, entries[0]); err != nil {
		t.Fatal(err)
	}

	if n := dev.reads["GARMIN/Activity/"+entries[0].Name]; n != 2 {
		t.Fatalf("the new recording was read %d times", n-1)
	}
}

func TestActivityCacheReplacementFailureCleansTemporaryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	cp := filepath.Join(dir, "activities-1.json")
	if err := os.Mkdir(cp, 0o700); err != nil {
		t.Fatal(err)
	}
	// A nonempty directory forces replacement to fail on Unix and Windows.
	if err := os.WriteFile(filepath.Join(cp, "keep"), []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := (&summaryCache{folder: dir}).add(1, keptSummary{File: "new.fit"}); err == nil {
		t.Fatal("failed cache replacement reported success")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 || entries[0].Name() != "activities-1.json" {
		t.Fatalf("temporary file leaked: %v", entries)
	}

	previous, err := os.ReadFile(filepath.Join(cp, "keep"))
	if err != nil || string(previous) != "previous" {
		t.Fatalf("previous cache changed: %q, %v", previous, err)
	}
}
