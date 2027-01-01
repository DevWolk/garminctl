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
	"reflect"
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

// What a person or an assistant gives becomes the type that the settings file has.
func TestAValueTakesTheTypeOfTheSetting(t *testing.T) {
	t.Parallel()

	mode := ciqstore.Setting{Type: "select", Options: []ciqstore.Option{{Value: "0", Label: "Day"}, {Value: "1", Label: "Night"}}}
	number := ciqstore.Setting{Type: "number", Min: "-5", Max: "10.5"}

	for name, tt := range map[string]struct {
		setting         ciqstore.Setting
		existing, input any
		want            any // an error is its text
	}{
		"label":                       {mode, int32(0), "night", int32(1)},
		"value of an option":          {mode, int32(0), "1", int32(1)},
		"number of an option":         {mode, int32(0), 1.0, int32(1)},
		"number of no option":         {mode, int32(0), 2.0, errors.New("2 is not one of the allowed values")},
		"on":                          {ciqstore.Setting{Type: "toggle"}, false, "On", true},
		"true":                        {ciqstore.Setting{Type: "toggle"}, false, true, true},
		"no":                          {ciqstore.Setting{Type: "toggle"}, true, "no", false},
		"0":                           {ciqstore.Setting{Type: "toggle"}, true, 0.0, false},
		"a switch kept as a number":   {ciqstore.Setting{Type: "toggle"}, int32(0), "enabled", int32(1)},
		"no word for a switch":        {ciqstore.Setting{Type: "toggle"}, true, "maybe", errors.New(`expected on/off, got "maybe"`)},
		"lowest number":               {number, int32(0), -5.0, int32(-5)},
		"highest number":              {number, float32(0), "10.5", float32(10.5)},
		"too low":                     {number, int32(0), -6.0, errors.New("-6 is below the minimum -5")},
		"too high":                    {number, float32(0), "10.6", errors.New("10.6 is above the maximum 10.5")},
		"part of a whole number":      {number, int32(0), "2.5", errors.New("whole number expected")},
		"no number":                   {number, int32(0), "ten", errors.New(`number expected, got "ten"`)},
		"number without limits":       {ciqstore.Setting{Type: "number"}, int32(0), 1e6, int32(1_000_000)},
		"text":                        {ciqstore.Setting{Type: "text", MaxLength: 4}, "old", "Київ", "Київ"},
		"text that is too long":       {ciqstore.Setting{Type: "text", MaxLength: 3}, "old", "Київ", errors.New("longer than 3 characters")},
		"text without a limit":        {ciqstore.Setting{Type: "text"}, "old", 12.0, "12"},
		"a setting that only informs": {ciqstore.Setting{Type: "text", ReadOnly: true}, "old", "new", errors.New("read-only (informational)")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := convertWithSchema(&tt.setting, tt.existing, tt.input)
			if err != nil {
				got = errors.New(err.Error())
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%v (%T), want %v (%T)", got, got, tt.want, tt.want)
			}
		})
	}
}

// The form of a version is read from the store once. Only when the installed
// version has none is the store asked for the latest.
func TestSettingsFormRequests(t *testing.T) {
	t.Parallel()

	const form, record = "form", "record"

	for _, tt := range []struct {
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
			t.Parallel()

			var asked []string

			store := ciqstore.New(storeTransport(func(req *http.Request) (*http.Response, error) {
				what := record
				if _, version, ok := strings.Cut(req.URL.Path, "/versions/"); ok {
					what = form + " " + path.Dir(path.Dir(path.Dir(version)))
				}

				asked = append(asked, what)

				return tt.answer(req, what)
			}), t.TempDir())
			actions := New(store, backups(t))

			dev, _ := testdump.Apps(t)
			sess := appTestSession(t, dev)

			as, err := actions.ApplySettings.Run(t.Context(), sess, testdump.AppRef, map[string]any{"Title": "New"})
			if err != nil || (as.SchemaError != "") != tt.failed {
				t.Fatalf("settings=%+v error=%v", as, err)
			}

			if !slices.Equal(asked, tt.first) {
				t.Errorf("a change asked the store for %q, want %q", asked, tt.first)
			}

			asked = nil

			if _, err := actions.ReadSettings.Run(t.Context(), sess, testdump.AppRef); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(asked, tt.second) {
				t.Errorf("the next read asked the store for %q, want %q", asked, tt.second)
			}
		})
	}
}

// The page then shows the settings of the app without its labels, for reading only.
func TestOnlyTheStoreSaysThatAnAppHasNoSettingsPage(t *testing.T) {
	t.Parallel()

	const down = http.StatusBadGateway

	for _, tt := range []struct {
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
		{name: "latest version not named", installed: http.StatusNotFound, record: http.StatusOK, latestVersion: 0},
		{name: "latest form not answered", installed: http.StatusNotFound, record: http.StatusOK, latestVersion: 24, latest: down},
		{name: "store down", installed: down, record: down},
		{name: "unknown watch", withoutXML: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := ciqstore.New(storeTransport(func(req *http.Request) (*http.Response, error) {
				status := tt.record

				switch {
				case strings.Contains(req.URL.Path, "/versions/23/"):
					status = tt.installed
				case strings.Contains(req.URL.Path, "/versions/"):
					status = tt.latest
				}

				return storeAnswer(req, status, fmt.Sprintf(`{"latestInternalVersion":%d}`, tt.latestVersion)), nil
			}), t.TempDir())

			dev, root := testdump.Apps(t)

			if tt.withoutXML {
				if err := os.Remove(filepath.Join(root, "GARMIN", "GarminDevice.xml")); err != nil {
					t.Fatal(err)
				}
			}

			as, err := New(store, backups(t)).ReadSettings.Run(t.Context(), appTestSession(t, dev), testdump.AppRef)
			if err != nil || as.SchemaError == "" || as.SchemaMissing != tt.missing {
				t.Fatalf("missing=%t schema error=%q error=%v", as.SchemaMissing, as.SchemaError, err)
			}
		})
	}
}
