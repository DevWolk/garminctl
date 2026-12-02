package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	watchhttp "github.com/DevWolk/garminctl/internal/containers/watch/ui/http"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// TestFilePutRefusesWatchMaintainedFile checks that the shared file route
// cannot overwrite GarminDevice.xml: the request is refused before the device
// sees it, the file and the cached description stay, and the watch is not
// reopened.
func TestFilePutRefusesWatchMaintainedFile(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	opens, writes := 0, 0
	manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
		opens++

		d, err := device.NewDirFS(root)

		return countingWriteDevice{Device: d, writes: &writes}, err
	})
	t.Cleanup(manager.Drop)

	lease, err := manager.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	epoch := lease.Epoch()

	original, readErr := lease.Session().DeviceXML(lease.Context())
	if err := errors.Join(readErr, lease.Release()); err != nil {
		t.Fatal(err)
	}

	xmlPath := filepath.Join(root, "GARMIN", "GarminDevice.xml")

	xml, err := os.ReadFile(xmlPath) //nolint:gosec // fixed fixture path under testdump
	if err != nil {
		t.Fatal(err)
	}

	modified := bytes.Replace(xml,
		[]byte("<Description>"+original.Description+"</Description>"),
		[]byte("<Description>changed</Description>"), 1)
	if bytes.Equal(xml, modified) {
		t.Fatal("fixture description was not replaced")
	}

	mux := http.NewServeMux()
	(&watchhttp.Handler{Manager: manager}).RegisterRoutes(mux)

	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/file?path=GARMIN/GarminDevice.xml", bytes.NewReader(modified))
	mux.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("protected write status=%d body=%s", w.Code, w.Body)
	}

	after, err := os.ReadFile(xmlPath) //nolint:gosec // fixed fixture path under testdump
	if err != nil {
		t.Fatal(err)
	}

	if writes != 0 || !bytes.Equal(after, xml) {
		t.Fatalf("protected file reached the device: writes=%d", writes)
	}

	lease, err = manager.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	nextEpoch := lease.Epoch()

	current, readErr := lease.Session().DeviceXML(lease.Context())
	if err := errors.Join(readErr, lease.Release()); err != nil {
		t.Fatal(err)
	}

	if nextEpoch != epoch || opens != 1 || current.Description != original.Description {
		t.Fatalf("refused write changed the session: opens=%d description=%q", opens, current.Description)
	}
}

type countingWriteDevice struct {
	device.Device

	writes *int
}

func (d countingWriteDevice) Write(ctx context.Context, path string, data []byte) error {
	*d.writes++

	return d.Device.Write(ctx, path, data)
}
