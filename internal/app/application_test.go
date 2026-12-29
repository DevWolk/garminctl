package app_test

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/containers/application"
)

type releaseRoundTrip func(*http.Request) (*http.Response, error)

func (f releaseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// readActions builds the actions that read versions and releases.
func readActions(config app.ApplicationReadConfig) (application.Actions, error) {
	ports, err := app.ApplicationReadPorts(config)

	return application.New(ports), err
}

func TestApplicationReleaseCheckReadsTheProjectFeed(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		prerelease bool
		want       string
		history    int
	}{
		{name: "stable", want: "v1.2.0", history: 1},
		{name: "prerelease", prerelease: true, want: "v2.0.0-beta.1", history: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			client := &http.Client{Transport: releaseRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++

				if r.URL.Host != "api.github.com" || r.URL.Path != "/repos/DevWolk/garminctl/releases" {
					t.Errorf("unexpected URL %s", r.URL)
				}

				body := `[{"tag_name":"v9.0.0","draft":true},{"tag_name":"v2.0.0-beta.1","prerelease":true},{"tag_name":"v1.2.0","name":"Stable","body":"<b>text</b>","published_at":"2026-11-07T12:00:00Z"}]`

				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})}

			actions, err := readActions(app.ApplicationReadConfig{Inventory: app.ApplicationInventoryConfig{DesktopVersion: "v1.0.0"}, ReleaseClient: client, HistoryDirectory: filepath.Join(t.TempDir(), "history")})
			if err != nil {
				t.Fatal(err)
			}

			if calls != 0 {
				t.Fatal("composition performed a request before Run")
			}

			result, err := actions.CheckReleaseHistory.Run(t.Context(), tc.prerelease)
			if err != nil {
				t.Fatal(err)
			}

			if calls != 1 || len(result.History) != tc.history || result.Available == nil || result.Available.Tag != tc.want {
				t.Fatalf("result=%+v calls=%d", result, calls)
			}

			stable := result.History[len(result.History)-1]
			if stable.Name != "Stable" || stable.Notes != "<b>text</b>" ||
				!stable.PublishedAt.Equal(time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)) {
				t.Fatalf("lost metadata: %+v", stable)
			}
		})
	}
}

func TestApplicationReleaseCheckPreservesErrors(t *testing.T) {
	t.Parallel()

	sentinel := errors.New("offline")
	client := &http.Client{Transport: releaseRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, sentinel
	})}

	actions, err := readActions(app.ApplicationReadConfig{Inventory: app.ApplicationInventoryConfig{DesktopVersion: "v1.0.0"}, ReleaseClient: client, HistoryDirectory: filepath.Join(t.TempDir(), "history")})
	if err != nil {
		t.Fatal(err)
	}

	result, err := actions.CheckReleaseHistory.Run(t.Context(), false)
	if result != nil || !errors.Is(err, sentinel) {
		t.Fatalf("result=%+v error=%v", result, err)
	}
}
