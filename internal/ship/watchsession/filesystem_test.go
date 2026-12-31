package watchsession

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

type mutationTestDevice struct {
	*cacheTestDevice
	failure error
}

func (*mutationTestDevice) Stat(_ context.Context, p string) (device.Entry, error) {
	return device.Entry{Name: p}, nil
}

func (d *mutationTestDevice) Write(context.Context, string, []byte) error {
	d.replace("changed")
	return d.failure
}

func (d *mutationTestDevice) Delete(context.Context, string) error {
	d.replace("changed")
	return d.failure
}

func (d *mutationTestDevice) Mkdir(context.Context, string) error {
	d.replace("changed")
	return d.failure
}

func (*mutationTestDevice) ListHidden(context.Context, string) ([]device.Entry, error) {
	return []device.Entry{{Name: "hidden.PRG"}}, nil
}

func (d *mutationTestDevice) WriteHidden(ctx context.Context, dir, name string, data []byte) error {
	return d.Write(ctx, dir+"/"+name, data)
}

func (d *mutationTestDevice) DeleteHidden(ctx context.Context, dir, name string) error {
	return d.Delete(ctx, dir+"/"+name)
}

func (d *mutationTestDevice) MtpRead(context.Context, uint32, []uint32) ([]byte, uint32, []uint32, error) {
	d.replace("changed")
	return nil, 0x2001, nil, d.failure
}

func TestFailedMutationInvalidatesRawCache(t *testing.T) {
	t.Parallel()

	operations := map[string]func(context.Context, *Session) error{
		"write":        func(ctx context.Context, s *Session) error { return s.WriteFile(ctx, "file", nil) },
		"delete":       func(ctx context.Context, s *Session) error { return s.DeleteFile(ctx, "file") },
		"mkdir":        func(ctx context.Context, s *Session) error { return s.Mkdir(ctx, "dir") },
		"hidden write": func(ctx context.Context, s *Session) error { return s.WriteHidden(ctx, "dir", "file", nil) },
		"hidden delete": func(ctx context.Context, s *Session) error {
			return s.DeleteHidden(ctx, "dir", "file")
		},
		"raw opcode": func(ctx context.Context, s *Session) error {
			_, _, _, err := s.RawMTPRead(ctx, 0x9999, nil)
			return err
		},
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			failure := errors.New("failure after possible storage change")
			d := &mutationTestDevice{cacheTestDevice: &cacheTestDevice{data: []byte("old")}, failure: failure}
			sess := New(d)
			readCachedTestValue(t, sess, true)

			if err := operation(t.Context(), sess); !errors.Is(err, failure) {
				t.Fatalf("mutation error = %v", err)
			}

			if got := readCachedTestValue(t, sess, true); string(got) != "changed" || d.readCount() != 2 {
				t.Fatalf("failed mutation retained stale cache: %q, reads=%d", got, d.readCount())
			}
		})
	}
}

func TestDeleteFileRefusesFoldersAndMaintainedFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "GARMIN", "Settings"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(root, "GARMIN", "Empty"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(PathSettings)), []byte("settings"), 0o600); err != nil {
		t.Fatal(err)
	}

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	for _, p := range []string{PathSettings, `\garmin\settings\SETTINGS.FIT`, PathAppsConfig, "GARMIN/Empty"} {
		if err := New(dev).DeleteFile(t.Context(), p); !errors.Is(err, device.ErrInvalidArgument) {
			t.Errorf("delete %s = %v, want a refusal", p, err)
		}
	}

	for _, p := range []string{PathSettings, "GARMIN/Empty"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
			t.Errorf("%s was deleted: %v", p, err)
		}
	}
}

func TestOptionalCapabilitiesAreExplicitlyUnsupported(t *testing.T) {
	t.Parallel()

	sess := New(&cacheTestDevice{})
	_, storageErr := sess.StorageInfo(t.Context())
	_, listErr := sess.ListHidden(t.Context(), "dir")
	_, _, _, rawErr := sess.RawMTPRead(t.Context(), 0x9999, nil)

	for _, err := range []error{
		storageErr, listErr, rawErr,
		sess.WriteHidden(t.Context(), "dir", "file", nil), sess.DeleteHidden(t.Context(), "dir", "file"),
	} {
		if !errors.Is(err, ErrCapabilityUnavailable) {
			t.Fatalf("unsupported capability error = %v", err)
		}
	}
}

func TestReadFilePreservesDirectReadCachePolicy(t *testing.T) {
	t.Parallel()

	d := &cacheTestDevice{data: []byte("fresh source")}
	sess := New(d)

	first, err := sess.ReadFile(t.Context(), "file")
	if err != nil {
		t.Fatal(err)
	}

	d.mu.Lock()
	handedOver := &first[0] == &d.lastRead[0]
	d.mu.Unlock()

	if string(first) != "fresh source" || !handedOver {
		t.Fatalf("fresh read copied the transport's buffer or changed it: %q", first)
	}

	d.replace("cached snapshot")

	if got, err := sess.ReadCached(t.Context(), "file"); err != nil || string(got) != "cached snapshot" {
		t.Fatalf("fresh read unexpectedly populated the cache: %q, %v", got, err)
	}

	d.replace("new source")

	if got, err := sess.ReadFile(t.Context(), "file"); err != nil || string(got) != "new source" {
		t.Fatalf("fresh read used cached bytes: %q, %v", got, err)
	}

	if got, err := sess.ReadCached(t.Context(), "file"); err != nil || string(got) != "cached snapshot" || d.readCount() != 3 {
		t.Fatalf("fresh read replaced the cache: %q, %v, reads=%d", got, err, d.readCount())
	}
}

func TestMutationDoesNotDispatchWithCancelledContext(t *testing.T) {
	t.Parallel()

	d := &mutationTestDevice{cacheTestDevice: &cacheTestDevice{data: []byte("original")}}
	sess := New(d)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, err := range []error{
		sess.WriteFile(ctx, "file", nil), sess.DeleteFile(ctx, "file"), sess.Mkdir(ctx, "dir"),
		sess.WriteHidden(ctx, "dir", "file", nil), sess.DeleteHidden(ctx, "dir", "file"),
	} {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pre-dispatch cancellation = %v", err)
		}
	}

	if got := readCachedTestValue(t, sess, true); string(got) != "original" {
		t.Fatalf("cancelled mutation touched storage: %q", got)
	}
}

func TestLateReadCannotRefillCacheAfterFailedWrite(t *testing.T) {
	t.Parallel()

	gate := make(chan struct{})

	var release sync.Once

	unblock := func() { release.Do(func() { close(gate) }) }
	t.Cleanup(unblock)

	d := &mutationTestDevice{
		cacheTestDevice: &cacheTestDevice{data: []byte("old"), entered: make(chan struct{}), release: gate},
		failure:         errors.New("failure after side effect"),
	}
	sess := New(d)
	result := make(chan cacheReadResult, 1)

	ctx := t.Context()
	go func() { data, err := sess.ReadCached(ctx, "file"); result <- cacheReadResult{data, err} }()

	<-d.entered

	if err := sess.WriteFile(ctx, "file", nil); !errors.Is(err, d.failure) {
		t.Fatalf("write error = %v", err)
	}

	if got, err := sess.ReadCached(ctx, "file"); err != nil || string(got) != "changed" {
		t.Fatalf("new cache value = %q, %v", got, err)
	}

	unblock()

	if old := <-result; old.err != nil || string(old.data) != "old" {
		t.Fatalf("old snapshot = %q, %v", old.data, old.err)
	}

	if got, err := sess.ReadCached(ctx, "file"); err != nil || string(got) != "changed" || d.readCount() != 2 {
		t.Fatalf("late read replaced post-write cache: %q, %v, reads=%d", got, err, d.readCount())
	}
}

func TestProtectedPaths(t *testing.T) {
	t.Parallel()

	for p, want := range map[string]bool{
		"GARMIN/Settings/Settings.fit": true,
		`garmin\settings\SETTINGS.FIT`: true,
		"/GARMIN/GarminDevice.xml":     true,
		"GARMIN/Device.fit":            true,
		"GARMIN/Apps/OUT.BIN":          true,
		"GARMIN/Apps/../Apps/OUT.BIN":  true,
		"GARMIN/NewFiles/settings.fit": false,
		"GARMIN/Settings/other.fit":    false,
		"Music/Settings.fit":           false,
	} {
		if got := Protected(p); got != want {
			t.Errorf("Protected(%q)=%v want %v", p, got, want)
		}
	}
}
