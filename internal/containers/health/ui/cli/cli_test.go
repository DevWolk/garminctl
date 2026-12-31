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
				CacheDir:    t.TempDir(),
			}
			jobs := health.NewActivityCoordinator(t.Context(), manager, fit.MustProfile(), t.TempDir())

			var out bytes.Buffer

			c := &Commands{
				Out: clix.NewPrinter(&out), JSON: true, Manager: manager,
				Actions: health.New(fit.MustProfile(), jobs, func() health.AccountAccess { return access }, true, ""),
			}
			if err := clix.Dispatch(t.Context(), "garminctl", Table(), c, append([]string{"health"}, tt.args...), clix.NewPrinter(io.Discard)); err != nil {
				t.Fatal(err)
			}

			var rows []health.DailyHealth
			if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}

			if len(rows) != tt.rows || (rows[0].Calories == nil) != tt.history {
				t.Fatalf("%d rows, the first %+v", len(rows), rows[0])
			}
		})
	}
}

func TestHealthTextMarksUnavailableFieldsAndErrors(t *testing.T) {
	t.Parallel()

	partial := health.DailyHealth{Date: "2026-01-02", Steps: new(10), StepGoal: new(20), RestingHR: new(50), AvgStress: new(7), BodyBatteryLow: new(1), BodyBatteryHigh: new(90)}
	failed := health.DailyHealth{Date: "2026-01-03", Error: "sleep: synthetic failure"}

	for _, tt := range []struct {
		name string
		got  string
		want string
	}{
		{name: "daily partial", got: dailyLine(partial), want: "2026-01-02     10    20   50      7   1-90        -     -"},
		{name: "daily error", got: dailyLine(failed), want: "2026-01-03      -     -    -      -       -       -     -  sleep: synthetic failure"},
		{name: "history partial", got: historyLine(partial), want: "2026-01-02 steps     10  rhr  50  stress   7  bb   1- 90  sleep -"},
		{name: "history error", got: historyLine(failed), want: "2026-01-03 steps      -  rhr   -  stress   -  bb -  sleep -  sleep: synthetic failure"},
		{name: "water", got: water(&health.Hydration{ML: new(750.0), GoalML: 2000}), want: "750 ml, goal 2000 ml"},
		{name: "no water", got: water(&health.Hydration{GoalML: 2000}), want: "nothing logged, goal 2000 ml"},
		{name: "no goal", got: water(&health.Hydration{ML: new(750.0)}), want: "750 ml, goal -"},
		{name: "similar activity", got: similarLine(health.Similar{File: "a.fit", Timer: 1800, Distance: 5000, AvgHR: 150, Score: 0.9}), want: "0.90  a.fit                        -                   5.00 km    30:00  HR 150"},
		{name: "similar activity without a distance", got: similarLine(health.Similar{File: "b.fit", Score: 0.8}), want: "0.80  b.fit                        -                         -        -  HR   -"},
		{name: "day average", got: measured(94.4, "%"), want: "94%"},
		{name: "day without the average", got: measured(0, "%"), want: "-"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

// A rest has no repetitions, a plank no weight, and Connect may not know the age.
func TestMissingValuesOfConnectPrintADash(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	c := &Commands{Out: clix.NewPrinter(&out)}
	c.printDetail(&health.ConnectActivityDetail{
		ID: 1, Start: "2026-01-02 12:00:00", Type: "strength_training", Name: "Gym", DurationSec: 1800,
		Feel: "strong",
		Sets: []health.ExerciseSet{
			{Type: "ACTIVE", Exercise: "CURL", Reps: 8, WeightKg: 12.5, DurationSec: 40},
			{Type: "ACTIVE", Exercise: "PLANK", DurationSec: 60},
			{Type: "REST"},
		},
	})
	c.printExtras(&health.Extras{FitnessAge: 35})
	c.Out.Println(gearLine(health.Gear{ID: "g1", Name: "Shoes", Type: "SHOES", Status: "active", StatsMissing: true}))

	want := `1 2026-01-02 12:00:00 strength_training Gym: - in 30:00, -, HR - avg / - max
effort -, feel strong
  ACTIVE CURL                               8 x  12.5 kg  0:40
  ACTIVE PLANK                              - x        -  1:00
  REST                                      - x        -  -
fitness age 35 (chronological -)
g1                                   Shoes                    SHOES      active          -
`
	if got := out.String(); got != want {
		t.Errorf("output:\n%s\nwant:\n%s", got, want)
	}
}
