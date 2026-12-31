package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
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

			access := health.AccountAccess{
				Client:      testdump.HealthClient(t, ""),
				DisplayName: func(context.Context) (string, error) { return "fixture-health", nil },
				CacheDir:    t.TempDir(),
			}

			var out bytes.Buffer

			c := &Commands{
				Out: clix.NewPrinter(&out), JSON: true,
				Actions: health.New(func() health.AccountAccess { return access }),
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
		{name: "day average", got: clix.Measured(94.4, "%"), want: "94%"},
		{name: "day without the average", got: clix.Measured(0, "%"), want: "-"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

// Connect may not know the age.
func TestAnUnknownAgePrintsADash(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	(&Commands{Out: clix.NewPrinter(&out)}).printExtras(&health.Extras{FitnessAge: 35})

	if got, want := out.String(), "fitness age 35 (chronological -)\n"; got != want {
		t.Errorf("output %q, want %q", got, want)
	}
}
