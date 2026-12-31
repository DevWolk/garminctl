package testdump

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UpdatePayload is synthetic data written only to a temporary directory watch.
const UpdatePayload = "synthetic firmware"

// UpdatePart is the primary firmware item in the synthetic manifest.
const UpdatePart = "006-FIXTURE-FW"

// UpdateTransport serves the update service and the store. Modes software, app and
// checksum fail one independent step; protected offers the firmware for a folder of
// files that are never deleted, installed as installed.
func UpdateTransport(mode string) http.RoundTripper { return updateTransport{mode: mode} }

// UpdateRoot adds the existing binary software-inventory fixture to a dump.
func UpdateRoot(tb testing.TB) string {
	tb.Helper()
	root := Root(tb)

	data, err := os.ReadFile(filepath.Join(repositoryRoot(tb), "internal", "ship", "fit", "testdata", "device.fit"))
	if err != nil {
		tb.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Device.fit"), data, 0o600); err != nil {
		tb.Fatal(err)
	}

	return root
}

type updateTransport struct{ mode string }

func (f updateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string

	status := http.StatusOK

	switch {
	case req.URL.String() == "https://omt.garmin.com/api/device-software/v1/updates" && req.Method == http.MethodPost:
		var input map[string]string
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil || !strings.Contains(input["GarminDeviceXml"], "<Device") {
			return nil, fmt.Errorf("invalid fixture XML request: %w", err)
		}

		body = updateManifest(f.mode)

		if f.mode == "software" {
			status = http.StatusServiceUnavailable
		}
	case req.URL.String() == "https://fixture.invalid/firmware" && req.Method == http.MethodGet:
		body = UpdatePayload

		switch f.mode {
		case "checksum":
			body = strings.Repeat("x", len(UpdatePayload))
		case "size":
			body += "x"
		}
	case req.URL.Host == "apps.garmin.com" && strings.HasPrefix(req.URL.Path, "/api/appsLibraryExternalServices/api/asw/apps/") && req.Method == http.MethodGet:
		body = `{"latestInternalVersion":24,"latestExternalVersion":"2.4","appLocalizations":[{"locale":"en-US","name":"Fixture app"}]}`
		if f.mode == "app" && strings.HasSuffix(req.URL.Path, StoreAppID) {
			status, body = http.StatusConflict, `{"message":"fixture app unavailable"}`
		}
	default:
		return nil, fmt.Errorf("unexpected update fixture request: %s %s", req.Method, req.URL)
	}

	return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// updateManifest offers data that is installed and firmware that is not, unless the mode
// is "installed".
func updateManifest(mode string) string {
	folder := `\\Garmin\\RemoteSW\\`
	if mode == "protected" {
		folder = `\\Garmin\\GPS\\`
	}

	sum := md5.Sum([]byte(UpdatePayload))

	return fmt.Sprintf(`{"updates":[{"partNumber":"006-FIXTURE-DATA","productName":"Fixture data","version":"1.00","dataType":"Database","installation":{"isProductInstalled":true}},{"partNumber":"%s","productName":"Fixture firmware","version":"200","displayVersion":"2.00","isPrimaryFirmware":true,"dataType":"Firmware","severity":"Recommended","releaseNotes":[{"changeLog":["  Fixture change  "]}],"releaseDate":"2000-01-02","eulaUrl":"https://fixture.invalid/eula","deliverable":{"downloadUrl":"https://fixture.invalid/firmware","md5":"%s","sizeInBytes":%d},"installation":{"path":"%s","fileName":"GUPDATE.GCD","isRestartRequired":false,"isProductInstalled":%t}}]}`, UpdatePart, strings.ToUpper(hex.EncodeToString(sum[:])), len(UpdatePayload), folder, mode == "installed")
}
