package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type updateDevice struct {
	device.Device
	writes, mkdirs int
}

func (d *updateDevice) Write(ctx context.Context, path string, data []byte) error {
	d.writes++
	return d.Device.Write(ctx, path, data)
}

func (d *updateDevice) Mkdir(ctx context.Context, path string) error {
	d.mkdirs++
	return d.Device.Mkdir(ctx, path)
}

func updateWatch(t *testing.T, dev device.Device) *watchsession.Manager {
	t.Helper()

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })

	t.Cleanup(func() {
		if err := watch.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	return watch
}

func updateDirectory(t *testing.T) device.Device {
	t.Helper()

	dev, err := device.NewDirFS(testdump.UpdateRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	return dev
}

func TestInstallValidatesBeforeDeviceMutation(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"checksum", "size", "software", ""} {
		t.Run("mode="+mode, func(t *testing.T) {
			t.Parallel()

			transport := testdump.UpdateTransport(mode)

			tracked := &updateDevice{Device: updateDirectory(t)}

			result, err := New(transport, nil, updateWatch(t, tracked), nil).InstallSoftware.Run(t.Context(), testdump.UpdatePart)
			if mode != "" {
				if err == nil || tracked.writes != 0 || tracked.mkdirs != 0 {
					t.Fatalf("verification failure mutated device: err=%v writes=%d mkdirs=%d", err, tracked.writes, tracked.mkdirs)
				}

				return
			}

			if err != nil || result.Path != "Garmin/RemoteSW/GUPDATE.GCD" || !result.RestartRequired || tracked.writes != 1 {
				t.Fatalf("staging=%+v error=%v writes=%d", result, err, tracked.writes)
			}
		})
	}
}

type answered string

func (a answered) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(a))), Request: req}, nil
}

func TestTheFirmwareComesBeforeTheOtherSoftwareInTheOrderOfTheService(t *testing.T) {
	t.Parallel()

	offered, err := offeredUpdates(t.Context(), &http.Client{Transport: answered(`{"updates":[{"partNumber":"a"},{"partNumber":"b","isPrimaryFirmware":true},{"partNumber":"c"},{"partNumber":"d","isPrimaryFirmware":true}]}`)}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var parts []string
	for _, u := range offered {
		parts = append(parts, u.PartNumber)
	}

	if want := []string{"b", "d", "a", "c"}; !slices.Equal(parts, want) {
		t.Errorf("order = %q, want %q", parts, want)
	}
}

func TestFindUpdateRetainsLastDuplicateAndMissingLocationError(t *testing.T) {
	t.Parallel()

	list := []SoftwareUpdate{{PartNumber: "part", DownloadURL: "one", InstallPath: "Garmin", FileName: "one"}, {PartNumber: "part", ProductName: "last"}}
	if _, err := findUpdate(list, "part"); err == nil || err.Error() != "last: Garmin did not provide a download or install location" {
		t.Fatalf("last duplicate selection error=%v", err)
	}

	if _, err := findUpdate(list, "missing"); err == nil {
		t.Fatal("missing part was accepted")
	}
}

func TestAppRegistryFailureIsReturned(t *testing.T) {
	t.Parallel()

	want := errors.New("registry unavailable")

	installed := func(context.Context, *watchsession.Session) ([]apps.App, error) { return nil, want }

	_, err := New(nil, nil, updateWatch(t, updateDirectory(t)), installed).CheckApps.Run(t.Context())
	if !errors.Is(err, want) {
		t.Fatalf("registry error=%v", err)
	}
}

func TestCheckAppsMatchesRegistryIDsWithoutCase(t *testing.T) {
	t.Parallel()

	installed := []apps.App{
		{ID: testdump.StoreAppID, FileName: "FIRST", Version: 23},
		{ID: strings.ToUpper(testdump.StoreAppID), FileName: "SECOND", Version: 24},
	}

	registry := func(context.Context, *watchsession.Session) ([]apps.App, error) { return installed, nil }

	out, err := New(nil, ciqstore.New(testdump.UpdateTransport(""), t.TempDir()), updateWatch(t, updateDirectory(t)), registry).CheckApps.Run(t.Context())
	if err != nil || len(out) != 1 || out[0].App.FileName != "FIRST" || out[0].LatestVersion != 24 || !out[0].UpdateAvailable {
		t.Fatalf("checked=%+v error=%v", out, err)
	}
}

func TestUpdateFileOnWatchAndRemoval(t *testing.T) {
	t.Parallel()

	watch := updateWatch(t, updateDirectory(t))
	actions := New(testdump.UpdateTransport(""), nil, watch, nil)

	if _, err := actions.RemoveUpdateFile.Run(t.Context(), testdump.UpdatePart); err == nil || !strings.Contains(err.Error(), "not on the watch") {
		t.Fatalf("missing file: %v", err)
	}

	if _, err := actions.InstallSoftware.Run(t.Context(), testdump.UpdatePart); err != nil {
		t.Fatal(err)
	}

	offered, err := actions.CheckSoftware.Run(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, u := range offered {
		if u.OnWatch != (u.PartNumber == testdump.UpdatePart) {
			t.Fatalf("%s on watch = %v", u.PartNumber, u.OnWatch)
		}
	}

	r, err := actions.RemoveUpdateFile.Run(t.Context(), testdump.UpdatePart)
	if err != nil || r.Path != "Garmin/RemoteSW/GUPDATE.GCD" || r.Bytes != int64(len(testdump.UpdatePayload)) {
		t.Fatalf("removed = %+v, %v", r, err)
	}

	stat := func(ctx context.Context, sess *watchsession.Session) (device.Entry, error) {
		return sess.Stat(ctx, r.Path)
	}
	if _, err := watch.Use(t.Context(), stat); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("file still there: %v", err)
	}
}

func TestRemovableRefusesProtectedFiles(t *testing.T) {
	t.Parallel()

	for _, p := range []string{"Garmin/GUPDATE.GCD", "Garmin/SID/x.bin", "Garmin/GPS/GPS.bin", "Garmin/RemoteSW/a.sid"} {
		if removable(p) == nil {
			t.Errorf("%s is removable", p)
		}
	}

	if err := removable("Garmin/RemoteSW/GUPDATE.GCD"); err != nil {
		t.Fatal(err)
	}
}

// offered are the actions on watch while garmin answers for the update service and the
// store.
func offered(t *testing.T, garmin http.RoundTripper, watch *watchsession.Manager) Actions {
	t.Helper()

	return New(garmin, ciqstore.New(garmin, t.TempDir()), watch, nil)
}

func TestAProtectedFileIsNotRemoved(t *testing.T) {
	t.Parallel()

	dev := updateDirectory(t)
	watch := updateWatch(t, dev)
	actions := offered(t, testdump.UpdateTransport("protected"), watch)
	file := "Garmin/GPS/GUPDATE.GCD"

	if err := errors.Join(dev.Mkdir(t.Context(), "Garmin/GPS"), dev.Write(t.Context(), file, []byte("kept"))); err != nil {
		t.Fatal(err)
	}

	for name, remove := range map[string]func(context.Context, string) (*RemovedUpdateFile, error){"Run": actions.RemoveUpdateFile.Run, "Preview": actions.RemoveUpdateFile.Preview} {
		if _, err := remove(t.Context(), testdump.UpdatePart); refusal.KindOf(err) != refusal.Unsupported || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if kept, err := dev.Read(t.Context(), file); err != nil || string(kept) != "kept" {
		t.Fatalf("the file holds %q, %v", kept, err)
	}
}

// borrowingStore answers only when the watch is free, and counts the requests that
// wait for an answer together.
type borrowingStore struct {
	watch *watchsession.Manager
	next  http.RoundTripper
	apps  chan struct{} // one for every app request
	want  int           // app requests that must come before the first answer
}

func (s borrowingStore) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), testdump.Patience)
	defer cancel()

	free := func(ctx context.Context, sess *watchsession.Session) (device.Entry, error) {
		return sess.Stat(ctx, "GARMIN")
	}
	if _, err := s.watch.Use(ctx, free); err != nil {
		return nil, fmt.Errorf("the watch is held during %s: %w", req.URL, err)
	}

	if req.URL.Host == "apps.garmin.com" {
		s.apps <- struct{}{}

		for len(s.apps) < s.want {
			select {
			case <-ctx.Done():
				return nil, errors.New("the store is asked about one app after another")
			case <-time.After(time.Millisecond):
			}
		}
	}

	return s.next.RoundTrip(req)
}

func TestTheWatchIsFreeWhileGarminAnswers(t *testing.T) {
	t.Parallel()

	watch := updateWatch(t, updateDirectory(t))
	transport := borrowingStore{watch: watch, next: testdump.UpdateTransport("app"), apps: make(chan struct{}, 9), want: storeRequests}
	actions := New(transport, ciqstore.New(transport, t.TempDir()), watch, apps.ReadRegistryAction{}.Run)

	if offered, err := actions.CheckSoftware.Run(t.Context(), 0); err != nil || len(offered) != 2 {
		t.Fatalf("software = %+v, %v", offered, err)
	}

	if staged, err := actions.InstallSoftware.Run(t.Context(), testdump.UpdatePart); err != nil || staged.Bytes != len(testdump.UpdatePayload) {
		t.Fatalf("install = %+v, %v", staged, err)
	}

	checked, err := actions.CheckApps.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, u := range checked {
		got = append(got, fmt.Sprintf("%s %d %s", u.App.FileName, u.LatestVersion, u.Error))
	}

	if want := []string{"Toystore 24 ", "Tracker 24 ", "ROUTE001 24 ", "FACE0001 0 store answered 409 Conflict: fixture app unavailable", "AUDIO001 24 "}; !slices.Equal(got, want) {
		t.Fatalf("apps = %q, want %q", got, want)
	}
}

// exchange has another watch connected before the first request is answered.
type exchange struct {
	watch *watchsession.Manager
	next  http.RoundTripper
	once  *sync.Once
}

func (e exchange) RoundTrip(req *http.Request) (*http.Response, error) {
	var err error

	e.once.Do(func() {
		e.watch.Drop()
		_, err = e.watch.Connect(context.WithoutCancel(req.Context()))
	})

	if err != nil {
		return nil, err
	}

	return e.next.RoundTrip(req)
}

// lostWatch is unplugged as soon as it has told about a file.
type lostWatch struct {
	device.Device
	unplug func()
}

func (d lostWatch) Stat(ctx context.Context, path string) (device.Entry, error) {
	defer d.unplug()

	return d.Device.Stat(ctx, path)
}

// Of a language, the version that is installed lies where Garmin wants the new one.
func TestOnlyTheOfferedFileCountsAsWaiting(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, mode, file, content string
		waits                     bool
		refused                   refusal.Kind
	}{
		{name: "the offered file", file: "GUPDATE.GCD", content: testdump.UpdatePayload, waits: true},
		{name: "an older version", file: "GUPDATE.GCD", content: "older", refused: refusal.Unsupported},
		{name: "the installed version", mode: "installed", file: "GUPDATE.GCD", content: testdump.UpdatePayload, refused: refusal.Unsupported},
		{name: "another file", file: "OTHER.GCD", content: testdump.UpdatePayload, refused: refusal.Missing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dev := updateDirectory(t)
			if err := errors.Join(dev.Mkdir(t.Context(), "Garmin/RemoteSW"), dev.Write(t.Context(), "Garmin/RemoteSW/"+tt.file, []byte(tt.content))); err != nil {
				t.Fatal(err)
			}

			watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })

			t.Cleanup(func() { _ = watch.Close(context.WithoutCancel(t.Context())) })

			actions := offered(t, testdump.UpdateTransport(tt.mode), watch)

			offered, err := actions.CheckSoftware.Run(t.Context(), 0)
			if err != nil {
				t.Fatal(err)
			}

			waiting := map[string]bool{}
			for _, u := range offered {
				waiting[u.PartNumber] = u.OnWatch
			}

			if _, err := actions.RemoveUpdateFile.Preview(t.Context(), testdump.UpdatePart); waiting[testdump.UpdatePart] != tt.waits || refusal.KindOf(err) != tt.refused {
				t.Fatalf("waiting = %v, removal: %v", waiting, err)
			}
		})
	}
}

func TestAnOfferIsNotUsedOnAnotherWatch(t *testing.T) {
	t.Parallel()

	check := func(a Actions) error { _, err := a.CheckSoftware.Run(t.Context(), 0); return err }
	preview := func(a Actions) error {
		_, err := a.RemoveUpdateFile.Preview(t.Context(), testdump.UpdatePart)
		return err
	}
	remove := func(a Actions) error { _, err := a.RemoveUpdateFile.Run(t.Context(), testdump.UpdatePart); return err }
	install := func(a Actions) error {
		_, err := a.InstallSoftware.Run(t.Context(), testdump.UpdatePart)
		return err
	}

	const file = "Garmin/RemoteSW/GUPDATE.GCD"

	for _, tt := range []struct {
		name    string
		act     func(Actions) error
		between bool // the watch is gone between its two steps, not while Garmin answers
	}{{name: "check", act: check}, {name: "preview", act: preview}, {name: "remove", act: remove}, {name: "remove the found file", act: remove, between: true}, {name: "install", act: install}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			garmin := testdump.UpdateTransport("")
			second := &updateDevice{Device: updateDirectory(t)}

			var watch *watchsession.Manager

			first := lostWatch{Device: updateDirectory(t), unplug: func() { watch.Drop() }}
			for _, dev := range []device.Device{first, second.Device} {
				t.Cleanup(func() { _ = dev.Close() }) // a watch that was never lent

				if err := errors.Join(dev.Mkdir(t.Context(), "Garmin/RemoteSW"), dev.Write(t.Context(), file, []byte(testdump.UpdatePayload))); err != nil {
					t.Fatal(err)
				}
			}

			watches := []device.Device{first, second}
			watch = watchsession.NewManager(func(context.Context) (device.Device, error) {
				next := watches[0]
				watches = watches[1:]

				return next, nil
			})

			t.Cleanup(func() { _ = watch.Close(context.WithoutCancel(t.Context())) })

			if !tt.between {
				garmin = exchange{watch: watch, next: garmin, once: new(sync.Once)}
			}

			if err := tt.act(offered(t, garmin, watch)); !errors.Is(err, watchsession.ErrSessionChanged) {
				t.Errorf("error = %v", err)
			}

			if _, err := second.Stat(t.Context(), file); err != nil || second.writes != 0 {
				t.Errorf("the other watch was changed: %v, %d writes", err, second.writes)
			}
		})
	}
}
