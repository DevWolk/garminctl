package workouts

import (
	"math"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const restStep = "rest"

// firstSwimStep is the first step inside the first group of a Connect doc.
func firstSwimStep(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()

	seg := asMaps(t, doc["workoutSegments"])[0]
	group := asMaps(t, seg["workoutSteps"])[0]

	return asMaps(t, group["workoutSteps"])[0]
}

func swimSpec(pool string) *WorkoutSpec {
	return &WorkoutSpec{Name: "Pool 4x100", Sport: sportSwimming, PoolLength: pool, Steps: []StepSpec{
		{Repeat: 4, Steps: []StepSpec{
			{Type: stepInterval, Distance: "100m", Target: "pace 1:40-2:00"},
			{Type: restStep, Duration: "20s"},
		}},
	}}
}

func TestSwimConnectJSON(t *testing.T) {
	t.Parallel()

	doc, err := swimSpec("25m").ConnectJSON()
	if err != nil {
		t.Fatal(err)
	}

	unit := asMap(t, doc["poolLengthUnit"])
	if doc["poolLength"] != 25.0 || unit["unitKey"] != "meter" || unit["unitId"] != 1 {
		t.Fatalf("pool = %v %v", doc["poolLength"], unit)
	}

	step := firstSwimStep(t, doc)

	// 1:40-2:00 per 100 m is 0.8333 to 1 m/s.
	if lo, ok := step["targetValueOne"].(float64); !ok || math.Abs(lo-100.0/120) > 1e-9 || step["targetValueTwo"] != 1.0 {
		t.Fatalf("swim pace = %v-%v m/s", step["targetValueOne"], step["targetValueTwo"])
	}

	yards, err := swimSpec("25yd").ConnectJSON()
	if err != nil {
		t.Fatal(err)
	}

	if u := asMap(t, yards["poolLengthUnit"]); u["unitId"] != 230 || yards["poolLength"] != 25.0 {
		t.Fatalf("yard pool = %v %v", yards["poolLength"], u)
	}
}

func TestSwimFIT(t *testing.T) {
	t.Parallel()

	for pool, want := range map[string][2]float64{"25m": {25, 0}, "25yd": {22.86, 1}} {
		data, err := swimSpec(pool).FIT(1, time.Unix(1700000000, 0))
		if err != nil {
			t.Fatal(err)
		}

		f, err := fit.Decode(data)
		if err != nil {
			t.Fatal(err)
		}

		wk := f.MessagesByNum(26)[0]
		if wk.Value(11) != uint64(fitLapSwimming) || wk.Value(14) != uint64(math.Round(want[0]*100)) || wk.Value(15) != uint64(want[1]) {
			t.Fatalf("%s: sub_sport=%v pool_length=%v unit=%v", pool, wk.Value(11), wk.Value(14), wk.Value(15))
		}

		step := f.MessagesByNum(27)[0]
		if step.Value(5) != uint64(833) || step.Value(6) != uint64(1000) {
			t.Fatalf("%s: speed %v-%v mm/s", pool, step.Value(5), step.Value(6))
		}
	}
}

func TestSwimPaceUnits(t *testing.T) {
	t.Parallel()

	// An explicit /km keeps a swim pace per kilometre; a run pace may name /100m.
	spec := swimSpec("")
	spec.Steps[0].Steps[0].Target = "pace 20:00-25:00 /km"

	doc, err := spec.ConnectJSON()
	if err != nil {
		t.Fatal(err)
	}

	if hi := firstSwimStep(t, doc)["targetValueTwo"]; hi != 1000.0/1200 {
		t.Fatalf("per-km swim pace = %v", hi)
	}

	if _, ok := doc["poolLength"]; ok {
		t.Fatal("a swim without a pool length got one")
	}

	run := &WorkoutSpec{Name: "r", Sport: sportRunning, Steps: []StepSpec{{Distance: "100m", Target: "pace 0:20-0:25 /100m"}}}
	if _, err := run.FIT(1, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
}

func TestSwimPoolRefused(t *testing.T) {
	t.Parallel()

	for _, w := range []*WorkoutSpec{
		swimSpec("5m"),
		swimSpec("200m"),
		swimSpec("25 laps"),
		{Name: "run", Sport: sportRunning, PoolLength: "25m", Steps: []StepSpec{{Duration: "1:00"}}},
	} {
		if err := w.Validate(); err == nil {
			t.Errorf("pool %q in a %s workout accepted", w.PoolLength, w.Sport)
		}
	}
}
