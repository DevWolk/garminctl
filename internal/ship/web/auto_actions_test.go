package web

import (
	"context"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func TestAutoActionsNotifySyncAndUpdates(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		sync    []string
		ok      bool
		updates []string
		want    string
	}{
		{
			name: "sync and update", sync: []string{"2 file(s) uploaded to Garmin Connect", "1 sync error(s)"}, ok: true, updates: []string{"Fixture 1.00"},
			want: "Fixture watch: 2 file(s) uploaded to Garmin Connect; 1 sync error(s); update available: Fixture 1.00",
		},
		{name: "no sync to run", ok: true, updates: []string{"Fixture 1.00", "Maps 2.00"}, want: "Fixture watch: update available: Fixture 1.00, Maps 2.00"},
		{name: "nothing new", ok: true, want: "Fixture watch: synced, nothing new"},
		{name: "cancelled sync"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
			t.Cleanup(manager.Drop)

			epoch, err := manager.Connect(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			var notified []string

			s := &Server{manager: manager, notify: func(_ context.Context, _, text string) { notified = append(notified, text) }}

			s.features.AutoSync = func(_ context.Context, got watchsession.ConnectionEpoch) ([]string, bool) {
				if got != epoch {
					t.Errorf("sync epoch=%d, want %d", got, epoch)
				}

				return tt.sync, tt.ok
			}
			s.features.SoftwareUpdates = func(context.Context, watchsession.ConnectionEpoch) ([]string, error) { return tt.updates, nil }

			s.autoActions(t.Context(), epoch, "Fixture watch")

			if tt.want == "" && len(notified) != 0 || tt.want != "" && (len(notified) != 1 || notified[0] != tt.want) {
				t.Fatalf("notifications=%q, want %q", notified, tt.want)
			}
		})
	}
}

func TestFailedUpdateCheckLeavesNoNote(t *testing.T) {
	t.Parallel()

	s := &Server{features: Features{SoftwareUpdates: func(context.Context, watchsession.ConnectionEpoch) ([]string, error) {
		return []string{"ignored"}, errors.New("synthetic")
	}}}

	if notes := s.updateNotes(t.Context(), 1); notes != nil {
		t.Fatalf("failed update check produced notes %q", notes)
	}
}
