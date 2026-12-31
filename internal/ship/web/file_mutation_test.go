package web

import (
	"bytes"
	"context"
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

	epoch, original := describedWatch(t, manager)

	xmlPath := filepath.Join(root, "GARMIN", "GarminDevice.xml")

	xml, err := os.ReadFile(xmlPath)
	if err != nil {
		t.Fatal(err)
	}

	modified := bytes.Replace(xml,
		[]byte("<Description>"+original+"</Description>"),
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

	after, err := os.ReadFile(xmlPath)
	if err != nil {
		t.Fatal(err)
	}

	if writes != 0 || !bytes.Equal(after, xml) {
		t.Fatalf("protected file reached the device: writes=%d", writes)
	}

	nextEpoch, current := describedWatch(t, manager)
	if nextEpoch != epoch || opens != 1 || current != original {
		t.Fatalf("refused write changed the session: opens=%d description=%q", opens, current)
	}
}

// describedWatch returns the connection and what the watch says it is.
func describedWatch(t *testing.T, manager *watchsession.Manager) (epoch watchsession.ConnectionEpoch, description string) {
	t.Helper()

	description, err := manager.Use(t.Context(), func(ctx context.Context, sess *watchsession.Session) (string, error) {
		epoch = sess.Epoch()

		dx, err := sess.DeviceXML(ctx)
		if err != nil {
			return "", err
		}

		return dx.Description, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return epoch, description
}

type countingWriteDevice struct {
	device.Device

	writes *int
}

func (d countingWriteDevice) Write(ctx context.Context, path string, data []byte) error {
	*d.writes++

	return d.Device.Write(ctx, path, data)
}
