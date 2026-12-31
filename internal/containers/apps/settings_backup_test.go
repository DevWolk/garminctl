package apps

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func TestSetAppSettingsBacksUpSettingsFile(t *testing.T) { //nolint:paralleltest // replaces the shared schema HTTP client and cache environment
	schemaCacheHTTP(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })

	cache := paths.Cache()
	d, out, _ := registryFixture(t)
	app := connectIQApp(t, out)

	original, err := os.ReadFile(filepath.Join("..", "..", "ship", "ciq", "testdata", testdump.AppRef+".SET"))
	if err != nil {
		t.Fatal(err)
	}

	settingsPath := path.Join(watchsession.PathAppSettings, app.FileName+".SET")
	if err := d.Mkdir(t.Context(), watchsession.PathAppSettings); err != nil {
		t.Fatal(err)
	}

	if err := d.Device.Write(t.Context(), settingsPath, original); err != nil {
		t.Fatal(err)
	}

	snapshots := func() []string {
		t.Helper()

		copies, err := filepath.Glob(filepath.Join(cache, app.FileName+".SET-*", app.FileName+".SET"))
		if err != nil {
			t.Fatal(err)
		}

		return copies
	}

	d.before = func() error {
		if len(snapshots()) != d.writes {
			return errors.New("settings written before publishing a distinct backup")
		}

		return nil
	}

	sess := watchsession.New(d)

	if _, err := withCache(new(SchemaCache)).ApplySettings.Run(t.Context(), sess, app.FileName, map[string]any{"refresh_minutes": 30}); err != nil {
		t.Fatal(err)
	}

	first := snapshots()
	if len(first) != 1 {
		t.Fatalf("snapshots after one write = %v", first)
	}

	assertRegistryBytes(t, first[0], original)
	assertRegistryBackupProtection(t, first[0])

	// A failed transfer still leaves the copy and names it.
	written, err := d.Read(t.Context(), settingsPath)
	if err != nil {
		t.Fatal(err)
	}

	d.fail = errors.New("synthetic device write failure")

	_, err = withCache(new(SchemaCache)).ApplySettings.Run(t.Context(), sess, app.FileName, map[string]any{"refresh_minutes": 30})
	if !errors.Is(err, d.fail) || !strings.Contains(err.Error(), cache) {
		t.Fatalf("write failure does not name the backup: %v", err)
	}

	second := snapshots()
	if len(second) != 2 {
		t.Fatalf("snapshots after a failed write = %v", second)
	}

	for _, snapshot := range second {
		if snapshot != first[0] {
			assertRegistryBytes(t, snapshot, written)
		}
	}
}

// connectIQApp returns a registry entry that owns a PRG file, as settings
// lookups require.
func connectIQApp(t *testing.T, out []byte) App {
	t.Helper()

	apps, err := ParseAppsConfig(out)
	if err != nil {
		t.Fatal(err)
	}

	for _, app := range apps {
		if app.FileName != "" {
			return app
		}
	}

	t.Fatal("fixture has no Connect IQ app")

	return App{}
}

func TestSetAppSettingsReadbackReusesLoadedSchema(t *testing.T) { //nolint:paralleltest // replaces the shared schema HTTP client and cache environment
	var requests atomic.Int32

	schemaCacheHTTP(t, func(req *http.Request) (*http.Response, error) {
		requests.Add(1)

		if !strings.Contains(req.URL.Path, "/appSettings2/") {
			return syncResponse(req, []byte(`{"latestInternalVersion":1}`)), nil
		}

		return schemaFormResponse(req, "value"), nil
	})

	d, out, _ := registryFixture(t)
	app := connectIQApp(t, out)

	original, err := os.ReadFile(filepath.Join("..", "..", "ship", "ciq", "testdata", testdump.AppRef+".SET"))
	if err != nil {
		t.Fatal(err)
	}

	if err := d.Mkdir(t.Context(), watchsession.PathAppSettings); err != nil {
		t.Fatal(err)
	}

	if err := d.Device.Write(t.Context(), path.Join(watchsession.PathAppSettings, app.FileName+".SET"), original); err != nil {
		t.Fatal(err)
	}

	var beforeWrite int32

	d.before = func() error { beforeWrite = requests.Load(); return nil }

	as, err := withCache(new(SchemaCache)).ApplySettings.Run(t.Context(), watchsession.New(d), app.FileName, map[string]any{"refresh_minutes": 30})
	if err != nil {
		t.Fatal(err)
	}

	if as.SchemaError != "" || beforeWrite == 0 {
		t.Fatalf("schema not loaded before the write: error=%q requests=%d", as.SchemaError, beforeWrite)
	}

	if after := requests.Load(); after != beforeWrite {
		t.Fatalf("readback fetched the schema again under the USB lease: %d requests before the write, %d after", beforeWrite, after)
	}
}

// The page then shows the settings of the app without its labels, for reading only.
func TestOnlyTheStoreSaysThatAnAppHasNoSettingsPage(t *testing.T) { //nolint:paralleltest // replaces the shared schema HTTP client and cache environment
	const down = http.StatusBadGateway

	for _, tt := range []struct { //nolint:paralleltest // replaces the shared schema HTTP client
		name                      string
		installed, record, latest int // what the store answers for each
		latestVersion             int
		withoutXML                bool
		missing                   bool
	}{
		{name: "for no version", installed: http.StatusNotFound, record: http.StatusOK, latestVersion: 24, latest: http.StatusNotFound, missing: true},
		{name: "for the only version", installed: http.StatusNotFound, record: http.StatusOK, latestVersion: 23, missing: true},
		{name: "an app it does not have", installed: http.StatusNotFound, record: http.StatusNotFound, missing: true},
		{name: "latest version unknown", installed: http.StatusNotFound, record: down},
		{name: "latest form not answered", installed: http.StatusNotFound, record: http.StatusOK, latestVersion: 24, latest: down},
		{name: "store down", installed: down, record: down},
		{name: "unknown watch", withoutXML: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schemaCacheHTTP(t, func(req *http.Request) (*http.Response, error) {
				status := tt.record

				switch {
				case strings.Contains(req.URL.Path, "/versions/23/"):
					status = tt.installed
				case strings.Contains(req.URL.Path, "/versions/"):
					status = tt.latest
				}

				resp := syncResponse(req, fmt.Appendf(nil, `{"latestInternalVersion":%d}`, tt.latestVersion))
				resp.StatusCode = status

				return resp, nil
			})

			dev, root := testdump.Apps(t)

			if tt.withoutXML {
				if err := os.Remove(filepath.Join(root, "GARMIN", "GarminDevice.xml")); err != nil {
					t.Fatal(err)
				}
			}

			as, err := withCache(new(SchemaCache)).ReadSettings.Run(t.Context(), watchsession.New(dev), testdump.AppRef)
			if err != nil || as.SchemaError == "" || as.SchemaMissing != tt.missing {
				t.Fatalf("missing=%t schema error=%q error=%v", as.SchemaMissing, as.SchemaError, err)
			}
		})
	}
}

func TestOneSettingLeavesTheSchemaInTheCacheWhole(t *testing.T) { //nolint:paralleltest // replaces the shared schema HTTP client and cache environment
	testdump.AppEnvironment(t)

	dev, _ := testdump.Apps(t)
	sess, schema := watchsession.New(dev), withCache(new(SchemaCache)).Schema

	one, err := schema.Run(t.Context(), sess, testdump.AppRef, "Mode")
	if err != nil || len(one.Settings) != 1 || one.Settings[0].Key != "Mode" {
		t.Fatalf("one setting: %+v, %v", one, err)
	}

	if all, err := schema.Run(t.Context(), sess, testdump.AppRef, ""); err != nil || len(all.Settings) < 2 {
		t.Fatalf("all settings afterwards: %+v, %v", all, err)
	}
}
