package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func TestAPlugInIsToldAsItWent(t *testing.T) {
	t.Parallel()

	const synced = "synced"

	signedOut := []string{"nothing synced, you are signed out of Garmin Connect"}
	unreachable := fmt.Errorf("update service: %w", &url.Error{Op: http.MethodPost, URL: "https://omt.garmin.com/api/device-software/v1/updates", Err: errors.New("no such host")})

	for _, tt := range []struct {
		name     string
		sync     []string
		failed   bool
		updates  []string
		checkErr error
		kind     string
		want     string
	}{
		{
			name: "sync and update", sync: []string{"2 file(s) uploaded to Garmin Connect", "1 sync error(s)"}, updates: []string{"Fixture 1.00"},
			kind: synced, want: "Fixture watch: 2 file(s) uploaded to Garmin Connect; 1 sync error(s); update available: Fixture 1.00",
		},
		{name: "only updates", updates: []string{"Fixture 1.00", "Maps 2.00"}, kind: synced, want: "Fixture watch: update available: Fixture 1.00, Maps 2.00"},
		{name: "nothing new", kind: synced, want: "Fixture watch: synced, nothing new"},
		{name: "signed out", sync: signedOut, kind: synced, want: "Fixture watch: nothing synced, you are signed out of Garmin Connect"},
		{
			name: "signed out, no update check", sync: signedOut, checkErr: unreachable,
			kind: synced, want: "Fixture watch: nothing synced, you are signed out of Garmin Connect; update check failed: no such host",
		},
		{name: "no update check", checkErr: unreachable, kind: synced, want: "Fixture watch: synced; update check failed: no such host"},
		{name: "update service down", checkErr: errors.New("update service answered 503 Service Unavailable"), kind: synced, want: "Fixture watch: synced; update check failed: update service answered 503 Service Unavailable"},
		{
			name: "unplugged during the check", sync: []string{"2 file(s) uploaded to Garmin Connect"}, checkErr: fmt.Errorf("%w: %w", device.ErrDisconnected, watchsession.ErrSessionChanged),
			kind: synced, want: "Fixture watch: 2 file(s) uploaded to Garmin Connect; update check failed: watch disconnected",
		},
		{name: "failed sync", sync: []string{"sync failed: boom"}, failed: true, updates: []string{"Fixture 1.00"}, kind: "error", want: "Fixture watch: sync failed: boom; update available: Fixture 1.00"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var notified []string

			const epoch = 7

			s := &Server{notify: func(_ context.Context, _, text string) { notified = append(notified, text) }}

			s.features.AutoSync = func(_ context.Context, got watchsession.ConnectionEpoch) ([]string, bool) {
				if got != epoch {
					t.Errorf("sync epoch=%d, want %d", got, epoch)
				}

				return tt.sync, tt.failed
			}
			s.features.SoftwareUpdates = func(_ context.Context, got watchsession.ConnectionEpoch) ([]string, error) {
				if got != epoch {
					t.Errorf("checked epoch=%d, want %d", got, epoch)
				}

				return tt.updates, tt.checkErr
			}

			s.autoActions(t.Context(), epoch, "Fixture watch")

			if want := []string{tt.want}; !slices.Equal(notified, want) {
				t.Fatalf("notifications=%q, want %q", notified, want)
			}

			if event := s.auto.Events[0]; len(s.auto.Events) != 1 || event.Kind != tt.kind || event.Text != tt.want {
				t.Fatalf("events=%+v, want one of the kind %s", s.auto.Events, tt.kind)
			}
		})
	}
}

// The end of the server cuts the sync or the update check short, which is no news.
func TestTheEndOfTheServerIsNotTold(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())

	s := &Server{notify: func(_ context.Context, _, text string) { t.Errorf("notified %q", text) }}
	s.features.AutoSync = func(context.Context, watchsession.ConnectionEpoch) ([]string, bool) { return nil, false }
	s.features.SoftwareUpdates = func(ctx context.Context, _ watchsession.ConnectionEpoch) ([]string, error) {
		cancel()

		return nil, ctx.Err()
	}

	s.autoActions(ctx, 7, "Fixture watch")

	if len(s.auto.Events) != 0 {
		t.Errorf("events=%+v", s.auto.Events)
	}
}
