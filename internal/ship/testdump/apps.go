package testdump

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/ciq"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/device"
)

// AppRef is the file name of the synthetic watch face in the OUT.BIN fixture.
const AppRef = "FACE0001"

// AppName is the registry name of the same synthetic watch face.
const AppName = "Fixture Face"

// Offline refuses every request.
type Offline struct{}

// RoundTrip answers with an error.
func (Offline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline app contract fixture")
}

// ByHost sends a request to the transport of its host.
type ByHost map[string]http.RoundTripper

// RoundTrip refuses a host that is not listed.
func (b ByHost) RoundTrip(req *http.Request) (*http.Response, error) {
	if next, ok := b[req.URL.Host]; ok {
		return next.RoundTrip(req)
	}

	return Offline{}.RoundTrip(req)
}

// AppForm puts the settings form of the synthetic watch face into the folder of the
// forms that were read before.
func AppForm(tb testing.TB, dir string) {
	tb.Helper()

	schema := ciqstore.Schema{
		AppID: StoreAppID, Version: 23, PartNumber: "006-B4426-00",
		Source: "fixture:app-schema", FetchedAt: "2000-01-02T03:04:05Z",
		Settings: []ciqstore.Setting{
			{Key: "Mode", Label: "Display mode", Type: "select", Options: []ciqstore.Option{{Value: "1", Label: "Day"}, {Value: "2", Label: "Night"}}},
			{Key: "Enabled", Label: "Enabled", Type: "toggle"},
			{Key: "Title", Label: "Title", Type: "text", MaxLength: 12},
			{Key: "Locked", Label: "Read only", Type: "number", ReadOnly: true},
		},
	}

	data, err := json.Marshal(schema)
	if err != nil {
		tb.Fatal(err)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		tb.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, schema.AppID+"-v23-"+schema.PartNumber+".json"), data, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// Apps adds synthetic settings and binary/sidecar files to the registry fixture.
// The ordered dictionary includes values unknown to the synthetic store schema.
func Apps(tb testing.TB) (device.Device, string) {
	tb.Helper()

	root := Root(tb)
	for _, dir := range []string{"GARMIN/Apps/SETTINGS", "GARMIN/Apps/MEDIA", "GARMIN/Apps/DATA"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o750); err != nil {
			tb.Fatal(err)
		}
	}

	settings, err := ciq.Encode(ciq.Dict{
		{Key: "Mode", Value: int32(1)},
		{Key: "Enabled", Value: true},
		{Key: "Title", Value: "Fixture"},
		{Key: "Locked", Value: int32(7)},
		{Key: "Unknown", Value: []any{int64(1 << 40), nil, float32(1.5)}},
	})
	if err != nil {
		tb.Fatal(err)
	}

	files := map[string][]byte{
		"GARMIN/Apps/SETTINGS/" + AppRef + ".SET": settings,
		"GARMIN/Apps/MEDIA/" + AppRef + ".PRG":    []byte("fixture app binary"),
		"GARMIN/Apps/DATA/" + AppRef + ".DAT":     []byte("fixture data"),
		"GARMIN/Apps/DATA/" + AppRef + ".IDX":     []byte("fixture index"),
		"GARMIN/Apps/DATA/" + AppRef + ".IMT":     []byte("fixture image"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), data, 0o600); err != nil {
			tb.Fatal(err)
		}
	}

	dev, err := device.NewDirFS(root)
	if err != nil {
		tb.Fatal(err)
	}

	tb.Cleanup(func() { _ = dev.Close() }) // Windows deletes no folder that is open

	return dev, root
}
