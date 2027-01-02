package cli

import (
	"bytes"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

func TestASimilarActivityIsOneLine(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, got, want string }{
		{name: "similar activity", got: similarLine(activities.Similar{File: "a.fit", TimerSec: 1800, DistanceM: 5000, AvgHR: 150, Score: 0.9}), want: "0.90  a.fit                        -                   5.00 km    30:00  HR 150"},
		{name: "similar activity without a distance", got: similarLine(activities.Similar{File: "b.fit", Score: 0.8}), want: "0.80  b.fit                        -                         -        -  HR   -"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

// A rest has no repetitions, a plank no weight.
func TestMissingValuesOfConnectPrintADash(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	c := &Commands{Out: clix.NewPrinter(&out)}
	c.printDetail(&activities.ConnectActivityDetail{
		ID: 1, Start: "2026-01-02 12:00:00", Type: "strength_training", Name: "Gym", DurationSec: 1800,
		Feel: "strong",
		Sets: []activities.ExerciseSet{
			{Type: "ACTIVE", Exercise: "CURL", Reps: 8, WeightKg: 12.5, DurationSec: 40},
			{Type: "ACTIVE", Exercise: "PLANK", DurationSec: 60},
			{Type: "REST"},
		},
	})
	c.Out.Println(gearLine(activities.Gear{ID: "g1", Name: "Shoes", Type: "SHOES", Status: "active", StatsMissing: true}))

	want := `1 2026-01-02 12:00:00 strength_training Gym: - in 30:00, -, HR - avg / - max
effort -, feel strong
  ACTIVE CURL                               8 x  12.5 kg  0:40
  ACTIVE PLANK                              - x        -  1:00
  REST                                      - x        -  -
g1                                   Shoes                    SHOES      active          -
`
	if got := out.String(); got != want {
		t.Errorf("output:\n%s\nwant:\n%s", got, want)
	}
}
