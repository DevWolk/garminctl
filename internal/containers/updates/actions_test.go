package updates

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/device"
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

func TestInstallValidatesBeforeDeviceMutation(t *testing.T) { //nolint:paralleltest // replaces the store client for the fixture
	for _, mode := range []string{"checksum", "size", "software", ""} { //nolint:paralleltest // cases replace the process store client
		t.Run("mode="+mode, func(t *testing.T) {
			config := Config{URL: DefaultURL, Client: testdump.UpdateEnvironment(t, mode)}

			dev, err := device.NewDirFS(testdump.UpdateRoot(t))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = dev.Close() })

			tracked := &updateDevice{Device: dev}
			sess := watchsession.New(tracked)

			var invalidation uint64

			result, err := New(config, nil, func(*watchsession.Session) func(uint64) { return func(gen uint64) { invalidation = gen } }).InstallSoftware.Run(t.Context(), sess, testdump.UpdatePart)

			generation, _ := sess.CacheGeneration()
			if mode != "" {
				if err == nil || tracked.writes != 0 || tracked.mkdirs != 0 || generation != 0 || invalidation != 0 {
					t.Fatalf("verification failure mutated device: err=%v writes=%d mkdirs=%d generation=%d", err, tracked.writes, tracked.mkdirs, generation)
				}

				return
			}

			if err != nil || result.Path != "Garmin/RemoteSW/GUPDATE.GCD" || !result.Restart || tracked.writes != 1 || invalidation != generation || invalidation == 0 {
				t.Fatalf("staging=%+v error=%v writes=%d invalidation=%d generation=%d", result, err, tracked.writes, invalidation, generation)
			}
		})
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

	_, err := CheckAppsAction{func(context.Context, *watchsession.Session) ([]apps.App, error) { return nil, want }}.Run(t.Context(), nil)
	if !errors.Is(err, want) {
		t.Fatalf("registry error=%v", err)
	}
}

func TestCheckAppsMatchesRegistryIDsWithoutCase(t *testing.T) { //nolint:paralleltest // replaces the process store client
	testdump.UpdateEnvironment(t, "")

	installed := []apps.App{
		{ID: testdump.StoreAppID, FileName: "FIRST", Version: 23},
		{ID: strings.ToUpper(testdump.StoreAppID), FileName: "SECOND", Version: 24},
	}

	out, err := CheckAppsAction{func(context.Context, *watchsession.Session) ([]apps.App, error) { return installed, nil }}.Run(t.Context(), nil)
	if err != nil || len(out) != 1 || out[0].App.FileName != "FIRST" || out[0].LatestVersion != 24 || !out[0].UpdateAvailable {
		t.Fatalf("checked=%+v error=%v", out, err)
	}
}

func TestUpdateFileOnWatchAndRemoval(t *testing.T) { //nolint:paralleltest // replaces the store client for the fixture
	config := Config{URL: DefaultURL, Client: testdump.UpdateEnvironment(t, "")}

	dev, err := device.NewDirFS(testdump.UpdateRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	sess := watchsession.New(dev)

	if _, err := (RemoveUpdateFileAction{config}).Run(t.Context(), sess, testdump.UpdatePart); err == nil || !strings.Contains(err.Error(), "not on the watch") {
		t.Fatalf("missing file: %v", err)
	}

	if _, err := New(config, nil, func(*watchsession.Session) func(uint64) { return func(uint64) {} }).InstallSoftware.Run(t.Context(), sess, testdump.UpdatePart); err != nil {
		t.Fatal(err)
	}

	offered, err := CheckSoftwareAction{config}.Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	for _, u := range offered {
		if u.OnWatch != (u.PartNumber == testdump.UpdatePart) {
			t.Fatalf("%s on watch = %v", u.PartNumber, u.OnWatch)
		}
	}

	r, err := (RemoveUpdateFileAction{config}).Run(t.Context(), sess, testdump.UpdatePart)
	if err != nil || r.Path != "Garmin/RemoteSW/GUPDATE.GCD" || r.Bytes != int64(len(testdump.UpdatePayload)) {
		t.Fatalf("removed = %+v, %v", r, err)
	}

	if _, err := sess.Stat(t.Context(), r.Path); !errors.Is(err, device.ErrNotFound) {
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
