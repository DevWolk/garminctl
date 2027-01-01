package workouts

import (
	"encoding/json"
	"maps"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const (
	restStep     = stepRest
	thirtySec    = "30s"
	hundredM     = "100m"
	anyStroke    = "any"
	freestyle    = "freestyle"
	fins         = "fins"
	kick         = "kick"
	butterfly    = "butterfly"
	backstroke   = "backstroke"
	breaststroke = "breaststroke"
	twoMinutes   = "2:00"
	fiftyM       = "50m"
	pool25       = "25m"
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
			{Type: stepInterval, Distance: hundredM, Target: "pace 1:40-2:00"},
			{Type: restStep, Duration: "20s"},
		}},
	}}
}

func TestSwimConnectJSON(t *testing.T) {
	t.Parallel()

	doc, _, err := swimSpec(pool25).connectJSON()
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

	yards, _, err := swimSpec("25yd").connectJSON()
	if err != nil {
		t.Fatal(err)
	}

	if u := asMap(t, yards["poolLengthUnit"]); u["unitId"] != 230 || yards["poolLength"] != 25.0 {
		t.Fatalf("yard pool = %v %v", yards["poolLength"], u)
	}
}

func TestSwimFIT(t *testing.T) {
	t.Parallel()

	for pool, want := range map[string][2]float64{pool25: {25, 0}, "25yd": {22.86, 1}} {
		data, err := swimSpec(pool).fit(1, time.Unix(1700000000, 0))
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

	doc, _, err := spec.connectJSON()
	if err != nil {
		t.Fatal(err)
	}

	if hi := firstSwimStep(t, doc)["targetValueTwo"]; hi != 1000.0/1200 {
		t.Fatalf("per-km swim pace = %v", hi)
	}

	if _, ok := doc["poolLength"]; ok {
		t.Fatal("a swim without a pool length got one")
	}

	run := &WorkoutSpec{Name: "r", Sport: sportRunning, Steps: []StepSpec{{Distance: hundredM, Target: "pace 0:20-0:25 /100m"}}}
	if _, err := run.fit(1, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
}

func TestSwimPoolRefused(t *testing.T) {
	t.Parallel()

	for _, w := range []*WorkoutSpec{
		swimSpec("5m"),
		swimSpec("200m"),
		swimSpec("25 laps"),
		{Name: "run", Sport: sportRunning, PoolLength: pool25, Steps: []StepSpec{{Duration: "1:00"}}},
	} {
		if _, err := w.parse(); err == nil {
			t.Errorf("pool %q in a %s workout accepted", w.PoolLength, w.Sport)
		}
	}
}

// TestSwimFITMatchesConnect checks the step fields against the file Garmin
// Connect builds for the same workout.
func TestSwimFITMatchesConnect(t *testing.T) {
	t.Parallel()

	w := &WorkoutSpec{Name: "Pool", Sport: sportSwimming, PoolLength: pool25, Steps: []StepSpec{
		{Type: warmup, Distance: hundredM},
		{Repeat: 4, Steps: []StepSpec{{Type: stepInterval, Distance: fiftyM, Target: "pace 2:00-2:15"}, {Type: restStep, Duration: thirtySec}}},
		{Type: "cooldown", Distance: hundredM},
	}}

	data, err := w.fit(1, time.Unix(1700000000, 0))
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

// detailedSwim has every swim-only part of a step at least once.
func detailedSwim() *WorkoutSpec {
	return &WorkoutSpec{Name: "Details", Sport: sportSwimming, PoolLength: pool25, Steps: []StepSpec{
		{Type: warmup, Distance: hundredM, Stroke: anyStroke},
		{Repeat: 2, Steps: []StepSpec{
			{Type: stepInterval, Distance: hundredM, Stroke: freestyle, Target: "pace 1:40-2:00"},
			{Type: stepRest, SendOff: "2:30"},
		}},
		{Type: stepInterval, Distance: fiftyM, Stroke: butterfly, Drill: kick, Equipment: fins},
		{Type: stepInterval, Distance: fiftyM, Stroke: "reverse medley by round"},
		{Type: stepInterval, Distance: fiftyM, Drill: "pull", Equipment: "pull buoy"},
	}}
}

func TestSwimDetailsInConnect(t *testing.T) {
	t.Parallel()

	doc, _, err := detailedSwim().connectJSON()
	if err != nil {
		t.Fatal(err)
	}

	steps := asMaps(t, asMaps(t, doc["workoutSegments"])[0]["workoutSteps"])
	group := asMaps(t, steps[1]["workoutSteps"])

	got := []any{
		steps[0]["strokeType"], group[0]["strokeType"], group[1]["endCondition"], group[1]["endConditionValue"], group[1]["strokeType"],
		steps[2]["strokeType"], steps[2]["drillType"], steps[2]["equipmentType"], steps[3]["strokeType"],
		steps[4]["strokeType"], steps[4]["drillType"], steps[4]["equipmentType"],
	}

	stroke := func(id int, key string) any { return map[string]any{"strokeTypeId": id, "strokeTypeKey": key} }
	drill := func(id int, key string) any { return map[string]any{"drillTypeId": id, "drillTypeKey": key} }
	equipment := func(id int, key string) any { return map[string]any{"equipmentTypeId": id, "equipmentTypeKey": key} }

	want := []any{
		stroke(1, "any_stroke"), stroke(6, "free"),
		map[string]any{"conditionTypeId": 9, "conditionTypeKey": "fixed.repetition"},
		150.0, nil,
		stroke(5, "fly"), drill(1, kick), equipment(1, fins), stroke(10, "reverse_individual_medley_by_round"),
		nil, drill(2, "pull"), equipment(4, "pull_buoy"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("steps = %v\nwant    %v", got, want)
	}

	// 2 minutes for each 100 m, and two rounds of 2:30 from start to start.
	if est := doc["estimatedDurationInSecs"]; est != 120+300+3*60 {
		t.Fatalf("estimated duration = %v", est)
	}
}

// The expected values are those of the file Garmin Connect builds for the same
// steps.
func TestSwimDetailsInFITMatchConnect(t *testing.T) {
	t.Parallel()

	const pace, zone = "pace 1:40-2:00", "hr zone 3"

	stroke, speed, heartRate, rest := uint64(fitTargetSwimStroke), uint64(fitTargetSpeed), uint64(1), uint64(fitTargetOpen)

	type fields struct{ target, value, intensity, equipment, drill, secondTarget, secondValue any }

	cases := []struct {
		step StepSpec
		want fields
	}{
		{StepSpec{}, fields{stroke, uint64(0), uint64(0), nil, nil, stroke, uint64(0)}},
		{StepSpec{Target: pace}, fields{speed, uint64(0), uint64(0), nil, nil, stroke, uint64(0)}},
		{StepSpec{Target: pace, Stroke: anyStroke}, fields{speed, uint64(255), uint64(0), nil, nil, stroke, uint64(0)}},
		{StepSpec{Target: pace, Stroke: butterfly}, fields{speed, uint64(3), uint64(0), nil, nil, stroke, uint64(0)}},
		{StepSpec{Target: pace, Stroke: "medley", Equipment: "paddles"}, fields{speed, uint64(6), uint64(0), uint64(3), nil, stroke, uint64(0)}},
		{StepSpec{Target: pace, Stroke: backstroke, Drill: kick, Equipment: "kickboard"}, fields{speed, uint64(1), uint64(0), uint64(2), uint64(0), stroke, uint64(0)}},
		{StepSpec{Target: pace, Drill: "pull"}, fields{speed, uint64(0), uint64(0), nil, uint64(1), stroke, uint64(0)}},
		{StepSpec{Stroke: breaststroke, Drill: wordDrill, Equipment: "snorkel"}, fields{stroke, uint64(2), uint64(0), uint64(5), uint64(2), stroke, uint64(0)}},
		{StepSpec{Drill: wordDrill}, fields{stroke, uint64(0), uint64(0), nil, uint64(2), stroke, uint64(0)}},
		{StepSpec{Stroke: anyStroke, Drill: kick}, fields{stroke, uint64(255), uint64(0), nil, uint64(0), stroke, uint64(0)}},
		{StepSpec{Stroke: "reverse medley by round"}, fields{stroke, uint64(8), uint64(0), nil, nil, stroke, uint64(0)}},
		{StepSpec{Target: zone, Equipment: fins}, fields{heartRate, uint64(3), uint64(0), uint64(1), nil, stroke, uint64(0)}},
		{StepSpec{Target: zone, Stroke: butterfly}, fields{heartRate, uint64(3), uint64(0), nil, nil, stroke, uint64(0)}},
		{StepSpec{Type: stepRest, SendOff: "2:30"}, fields{rest, nil, uint64(fitIntensityRest), nil, nil, rest, nil}},
		{StepSpec{Type: "recovery", Stroke: freestyle}, fields{stroke, uint64(0), uint64(4), nil, nil, stroke, uint64(0)}},
		{StepSpec{Type: kindOther, Stroke: butterfly}, fields{stroke, uint64(3), uint64(0), nil, nil, stroke, uint64(0)}},
	}

	w := &WorkoutSpec{Name: "x", Sport: sportSwimming, PoolLength: pool25}

	var got, want []fields

	for _, c := range cases {
		w.Steps = append(w.Steps, c.step)
		want = append(want, c.want)
	}

	data, err := w.fit(1, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range f.MessagesByNum(27) {
		got = append(got, fields{s.Value(3), s.Value(4), s.Value(7), s.Value(9), s.Value(30), s.Value(19), s.Value(20)})
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("steps = %v\nwant    %v", got, want)
	}

	if sendOff := f.MessagesByNum(27)[13]; sendOff.Value(1) != uint64(28) || sendOff.Value(2) != uint64(150000) {
		t.Fatalf("send-off = type %v, %v ms", sendOff.Value(1), sendOff.Value(2))
	}
}

// Every stroke, drill and piece of equipment survives the way to Garmin Connect
// and back, and is written with Connect's or its own word.
func TestSwimWordsRoundTrip(t *testing.T) {
	t.Parallel()

	spec := detailedSwim()
	for _, c := range swimStrokes {
		spec.Steps = append(spec.Steps, StepSpec{Type: stepInterval, Lap: true, Stroke: strings.ToUpper(c.connectKey)})
	}

	for _, c := range swimEquipment {
		spec.Steps = append(spec.Steps, StepSpec{Type: stepInterval, Lap: true, Equipment: strings.ReplaceAll(c.name, " ", "-")})
	}

	doc, _, err := spec.connectJSON()
	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}

	var raw rawWorkout
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}

	got := raw.record()
	if _, err := got.parse(); err != nil {
		t.Fatalf("an update would refuse what was read: %v", err)
	}

	if len(got.LeftOut) != 0 || !reflect.DeepEqual(got.Steps, spec.Steps) {
		t.Fatalf("left out = %q\nsteps = %+v\nwant    %+v", got.LeftOut, got.Steps, spec.Steps)
	}
}

func TestSwimDetailsRefused(t *testing.T) {
	t.Parallel()

	swim := func(st StepSpec) *WorkoutSpec {
		return &WorkoutSpec{Name: "x", Sport: sportSwimming, PoolLength: pool25, Steps: []StepSpec{st}}
	}
	run := swim(StepSpec{Lap: true, Equipment: fins})
	run.Sport, run.PoolLength = sportRunning, ""

	for want, w := range map[string]*WorkoutSpec{
		"a running workout has no": run,
		"unknown stroke":           swim(StepSpec{Lap: true, Stroke: "doggy paddle"}),
		"unknown drill":            swim(StepSpec{Lap: true, Drill: fins}),
		"unknown equipment":        swim(StepSpec{Lap: true, Equipment: kick}),
		"only a rest step":         swim(StepSpec{SendOff: twoMinutes}),
		"a rest step has no":       swim(StepSpec{Type: stepRest, SendOff: twoMinutes, Stroke: anyStroke}),
		"give one of":              swim(StepSpec{Type: stepRest, SendOff: twoMinutes, Duration: "0:30"}),
		"bad duration":             swim(StepSpec{Type: stepRest, SendOff: "soon"}),
		"cannot begin with":        swim(StepSpec{Repeat: 2, Steps: []StepSpec{{Type: stepRest, SendOff: twoMinutes}, {Lap: true}}}),
		"a repeat group cannot":    swim(StepSpec{Repeat: 2, Stroke: anyStroke, Steps: []StepSpec{{Lap: true}}}),
	} {
		if _, err := w.parse(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want %q", err, want)
		}
	}

	open := detailedSwim()
	open.PoolLength = ""

	if _, err := open.fit(1, time.Unix(0, 0)); err == nil || !strings.Contains(err.Error(), "needs poolLength") {
		t.Errorf("strokes without a pool in a watch file: %v", err)
	}

	if _, _, err := open.connectJSON(); err != nil {
		t.Errorf("strokes without a pool in Garmin Connect: %v", err)
	}
}

// The numbers are Garmin Connect's own, from /workout-service/workout/types.
func TestSwimCodesMatchConnect(t *testing.T) {
	t.Parallel()

	ids := func(codes []swimCode) map[int]string {
		out := map[int]string{}
		for _, c := range codes {
			out[c.connectID] = c.connectKey
		}

		return out
	}

	got := []map[int]string{ids(swimStrokes), ids(swimDrills), ids(swimEquipment)}
	want := []map[int]string{
		{
			1: "any_stroke", 2: backstroke, 3: breaststroke, 4: wordDrill, 5: "fly", 6: "free", 7: "individual_medley", 8: "mixed",
			9: "individual_medley_by_round", 10: "reverse_individual_medley_by_round",
		},
		{1: kick, 2: "pull", 3: wordDrill},
		{1: fins, 2: "kickboard", 3: "paddles", 4: "pull_buoy", 5: "snorkel"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("codes = %v\nwant    %v", got, want)
	}
}

// A send-off counts from the start of the step before it, which after a group is
// in the last round.
func TestSwimEstimateWithSendOff(t *testing.T) {
	t.Parallel()

	lap, rest := StepSpec{Distance: hundredM}, StepSpec{Type: stepRest, SendOff: "3:00"} // 2 and 3 minutes

	for want, steps := range map[int][]StepSpec{
		180:         {lap, rest},
		3*120 + 180: {{Repeat: 4, Steps: []StepSpec{lap}}, rest},
		4 * 180:     {{Repeat: 4, Steps: []StepSpec{lap, rest}}},
	} {
		doc, _, err := (&WorkoutSpec{Name: "x", Sport: sportSwimming, Steps: steps}).connectJSON()
		if err != nil {
			t.Fatal(err)
		}

		if got := doc["estimatedDurationInSecs"]; got != want {
			t.Errorf("%+v: %v s, want %d", steps, got, want)
		}
	}
}

func TestSwimCodesMatchTheFITProfile(t *testing.T) {
	t.Parallel()

	profileNames := func(typeName string, codes []swimCode) map[string]string {
		names := map[string]string{}
		for _, c := range codes {
			names[c.name], _ = fit.MustProfile().EnumName(typeName, int64(c.fit))
		}

		return names
	}

	strokes := map[string]string{
		anyStroke: "", freestyle: freestyle, backstroke: backstroke, breaststroke: breaststroke, butterfly: butterfly,
		wordDrill: wordDrill, "mixed": "mixed", "medley": "im", "medley by round": "imByRound", "reverse medley by round": "rimo",
	}
	if got := profileNames("swimStroke", swimStrokes); !maps.Equal(got, strokes) {
		t.Errorf("strokes = %v, want %v", got, strokes)
	}

	equipment := map[string]string{fins: "swimFins", "kickboard": "swimKickboard", "paddles": "swimPaddles", "pull buoy": "swimPullBuoy", "snorkel": "swimSnorkel"}
	if got := profileNames("workoutEquipment", swimEquipment); !maps.Equal(got, equipment) {
		t.Errorf("equipment = %v, want %v", got, equipment)
	}
}
