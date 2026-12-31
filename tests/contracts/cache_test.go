package contracts

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// Under another name, what earlier versions kept would be lost.
func TestWhatIsKeptLiesInTheCacheOfTheHost(t *testing.T) {
	t.Parallel()

	_, apps := testdump.Apps(t)

	for name, tt := range map[string]struct{ root, method, path, body, file string }{
		"activities":       {testdump.HealthRoot(t), http.MethodGet, "/api/health/activities?wait=1", "", "activities-*.json"},
		"satellite data":   {testdump.UpkeepRoot(t), http.MethodPost, satellitePath, "", "satellite/CPE.BIN"},
		"copy of the apps": {apps, http.MethodPut, "/api/apps/glance:Calendar/hidden", `{"hidden":true}`, "OUT.BIN-*/OUT.BIN"},
		"snapshot":         {testdump.Root(t), http.MethodPost, snapshotsPath, "", "settings/snapshots/*/snapshot.json"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			host := contractHost(t)
			host.Transport = testdump.SatelliteTransport{TB: t}
			ts := serveContractRoot(t, host, func(context.Context) (device.Device, error) { return device.NewDirFS(tt.root) })

			contractAnswer(t, ts, tt.method, tt.path, tt.body, http.StatusOK)

			if found, err := filepath.Glob(filepath.Join(host.Cache, filepath.FromSlash(tt.file))); err != nil || len(found) != 1 {
				t.Errorf("%s in the cache: %q, %v", tt.file, found, err)
			}
		})
	}
}
