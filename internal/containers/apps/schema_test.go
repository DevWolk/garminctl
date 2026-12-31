package apps

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

type storeTransport func(*http.Request) (*http.Response, error)

func (f storeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func storeAnswer(req *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader([]byte(body))), Request: req}
}

// storeHTTP replaces the store and gives the test an empty cache folder.
func storeHTTP(t *testing.T, fetch storeTransport) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("LOCALAPPDATA", root)

	before := ciqstore.HTTPClient
	ciqstore.HTTPClient = &http.Client{Transport: fetch}

	t.Cleanup(func() { ciqstore.HTTPClient = before })
}

// The form of a version is read from the store once. Only when the installed
// version has none is the store asked for the latest.
func TestSettingsFormRequests(t *testing.T) { //nolint:paralleltest // replaces the shared store client and cache environment
	const form, record = "form", "record"

	for _, tt := range []struct { //nolint:paralleltest // cases replace the shared store client and cache environment
		name          string
		answer        func(*http.Request, string) (*http.Response, error)
		first, second []string
		failed        bool
	}{
		{
			name: "installed version",
			answer: func(req *http.Request, _ string) (*http.Response, error) {
				return storeAnswer(req, http.StatusOK, `<input type="text" name="Title">`), nil
			},
			first: []string{form + " 23"},
		},
		{
			name: "only the latest version",
			answer: func(req *http.Request, what string) (*http.Response, error) {
				switch what {
				case record:
					return storeAnswer(req, http.StatusOK, `{"latestInternalVersion":24}`), nil
				case form + " 24":
					return storeAnswer(req, http.StatusOK, `<input type="text" name="Title">`), nil
				}

				return storeAnswer(req, http.StatusNotFound, ""), nil
			},
			first:  []string{form + " 23", record, form + " 24"},
			second: []string{form + " 23", record},
		},
		{
			name: "no form",
			answer: func(req *http.Request, what string) (*http.Response, error) {
				if what == record {
					return storeAnswer(req, http.StatusOK, `{"latestInternalVersion":23}`), nil
				}

				return storeAnswer(req, http.StatusNotFound, ""), nil
			},
			first:  []string{form + " 23", record},
			second: []string{form + " 23", record},
			failed: true,
		},
		{
			name:   "store down",
			answer: func(*http.Request, string) (*http.Response, error) { return nil, errors.New("offline") },
			first:  []string{form + " 23", record},
			second: []string{form + " 23", record},
			failed: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var asked []string

			storeHTTP(t, func(req *http.Request) (*http.Response, error) {
				what := record
				if _, version, ok := strings.Cut(req.URL.Path, "/versions/"); ok {
					what = form + " " + path.Dir(path.Dir(path.Dir(version)))
				}

				asked = append(asked, what)

				return tt.answer(req, what)
			})

			dev, _ := testdump.Apps(t)
			sess := appTestSession(t, dev)

			as, err := New().ApplySettings.Run(t.Context(), sess, testdump.AppRef, map[string]any{"Title": "New"})
			if err != nil || (as.SchemaError != "") != tt.failed {
				t.Fatalf("settings=%+v error=%v", as, err)
			}

			if !slices.Equal(asked, tt.first) {
				t.Errorf("a change asked the store for %q, want %q", asked, tt.first)
			}

			asked = nil

			if _, err := New().ReadSettings.Run(t.Context(), sess, testdump.AppRef); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(asked, tt.second) {
				t.Errorf("the next read asked the store for %q, want %q", asked, tt.second)
			}
		})
	}
}

// The page then shows the settings of the app without its labels, for reading only.
func TestOnlyTheStoreSaysThatAnAppHasNoSettingsPage(t *testing.T) { //nolint:paralleltest // replaces the shared store client and cache environment
	const down = http.StatusBadGateway

	for _, tt := range []struct { //nolint:paralleltest // replaces the shared store client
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
			storeHTTP(t, func(req *http.Request) (*http.Response, error) {
				status := tt.record

				switch {
				case strings.Contains(req.URL.Path, "/versions/23/"):
					status = tt.installed
				case strings.Contains(req.URL.Path, "/versions/"):
					status = tt.latest
				}

				return storeAnswer(req, status, fmt.Sprintf(`{"latestInternalVersion":%d}`, tt.latestVersion)), nil
			})

			dev, root := testdump.Apps(t)

			if tt.withoutXML {
				if err := os.Remove(filepath.Join(root, "GARMIN", "GarminDevice.xml")); err != nil {
					t.Fatal(err)
				}
			}

			as, err := New().ReadSettings.Run(t.Context(), appTestSession(t, dev), testdump.AppRef)
			if err != nil || as.SchemaError == "" || as.SchemaMissing != tt.missing {
				t.Fatalf("missing=%t schema error=%q error=%v", as.SchemaMissing, as.SchemaError, err)
			}
		})
	}
}
