package workouts

import (
	"math"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const (
	restStep  = "rest"
	thirtySec = "30s"
	hundredM  = "100m"
)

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

// TestSwimFITMatchesConnect checks the step fields against the file Garmin
// Connect builds for the same workout.
func TestSwimFITMatchesConnect(t *testing.T) {
	t.Parallel()

	w := &WorkoutSpec{Name: "Pool", Sport: sportSwimming, PoolLength: "25m", Steps: []StepSpec{
		{Type: "warmup", Distance: hundredM},
		{Repeat: 4, Steps: []StepSpec{{Type: stepInterval, Distance: "50m", Target: "pace 2:00-2:15"}, {Type: restStep, Duration: thirtySec}}},
		{Type: "cooldown", Distance: hundredM},
	}}

	data, err := w.FIT(1, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	if got := f.MessagesByNum(26)[0].Value(5); got != uint64(fitCapabilitiesTCX) {
		t.Errorf("capabilities = %v, want tcx", got)
	}

	// none marks a field the step must leave invalid; nil skips the check.
	const none = "none"

	// target type, target value, custom low, custom high, intensity, secondary target type
	want := [][6]any{
		{uint64(fitTargetSwimStroke), uint64(0), nil, nil, uint64(2), uint64(fitTargetSwimStroke)},
		{uint64(0), uint64(0), uint64(741), uint64(833), uint64(fitIntensityActive), uint64(fitTargetSwimStroke)},
		{uint64(fitTargetOpen), nil, nil, nil, uint64(fitIntensityRest), uint64(fitTargetOpen)},
		{uint64(fitTargetOpen), uint64(4), nil, nil, none, none},
		{uint64(fitTargetSwimStroke), uint64(0), nil, nil, uint64(3), uint64(fitTargetSwimStroke)},
	}

	steps := f.MessagesByNum(27)
	for i, w := range want {
		s := steps[i]
		got := [6]any{s.Value(3), s.Value(4), s.Value(5), s.Value(6), s.Value(7), s.Value(19)}

		for j := range w {
			if w[j] == none && got[j] != nil || w[j] != nil && w[j] != none && got[j] != w[j] {
				t.Errorf("step %d field %d = %v, want %v", i, j, got[j], w[j])
			}
		}
	}
}
