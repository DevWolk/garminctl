package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Long ranges come from Garmin's history data, which lacks some of the fields.
func TestHealthTakesLongRangesFromTheHistory(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		args    []string
		rows    int
		history bool
	}{
		{name: "default", rows: 14},
		{name: "longest range of daily summaries", args: []string{"-days", "14"}, rows: 14},
		{name: "one day more", args: []string{"-days", "15"}, rows: 15, history: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := testdump.HealthRoot(t)
			manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			t.Cleanup(func() {
				if err := manager.Close(context.WithoutCancel(t.Context())); err != nil {
					t.Error(err)
				}
			})

			access := health.AccountAccess{
				Client:      testdump.HealthClient(t, ""),
				DisplayName: func(context.Context) (string, error) { return "fixture-health", nil },
				DeviceXML:   func(context.Context) (*deviceinfo.DeviceXML, error) { return new(deviceinfo.DeviceXML), nil },
				CacheDir:    t.TempDir(),
			}
			jobs := health.NewActivityCoordinator(t.Context(), manager, fit.MustProfile())

			var out bytes.Buffer

			c := &Commands{
				Out: clix.NewPrinter(&out), JSON: true, Manager: manager,
				Actions: health.New(fit.MustProfile(), jobs, func(*watchsession.Session) health.AccountAccess { return access }, true, nil),
			}
			if err := clix.Dispatch(t.Context(), "garminctl", Table(), c, append([]string{"health"}, tt.args...), clix.NewPrinter(io.Discard)); err != nil {
				t.Fatal(err)
			}

			var rows []health.DailyHealth
			if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}

			if len(rows) != tt.rows || rows[0].Lacks("calories") != tt.history {
				t.Fatalf("%d rows, the first %+v", len(rows), rows[0])
			}
		})
	}
}

func TestHealthTextMarksUnavailableFieldsAndErrors(t *testing.T) {
	t.Parallel()

	partial := health.DailyHealth{Date: "2026-01-02", Steps: 10, StepGoal: 20, RestingHR: 50, AvgStress: 7, BodyBatteryLow: 1, BodyBatteryHigh: 90, Unavailable: []string{"calories", "sleepSec"}}
	failed := health.DailyHealth{Date: "2026-01-03", Error: "sleep: synthetic failure"}

	for _, tt := range []struct {
		name string
		got  string
		want string
	}{
		{name: "daily partial", got: dailyLine(partial), want: "2026-01-02     10    20   50      7   1-90        -     -"},
		{name: "daily error", got: dailyLine(failed), want: "2026-01-03 sleep: synthetic failure"},
		{name: "history partial", got: historyLine(partial), want: "2026-01-02 steps     10  rhr  50  stress   7  bb   1- 90  sleep -"},
		{name: "history error", got: historyLine(failed), want: "2026-01-03 sleep: synthetic failure"},
		{name: "day average", got: measured(94.4, "%"), want: "94%"},
		{name: "day without the average", got: measured(0, "%"), want: "-"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}
