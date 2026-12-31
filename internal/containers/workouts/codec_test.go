package workouts

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

func sampleSpec() *WorkoutSpec {
	var w WorkoutSpec

	_ = json.Unmarshal([]byte(`{"name":"4x400 test","sport":"running","steps":[
	  {"type":"warmup","duration":"10:00"},
	  {"repeat":4,"steps":[{"type":"interval","distance":"400m","target":"pace 4:30-4:45"},{"type":"recovery","duration":"90s","target":"hr zone 2"}]},
	  {"type":"cooldown","duration":"5m","target":"hr 110-130"}]}`), &w)

	return &w
}

// asMaps, asMap, asFloat and asIntT read a value out of the rendered JSON
// document, failing the test instead of panicking on a wrong type.
func asMaps(t *testing.T, v any) []map[string]any {
	t.Helper()

	m, ok := v.([]map[string]any)
	if !ok {
		t.Fatalf("expected []map[string]any, got %T", v)
	}

	return m
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()

	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", v)
	}

	return m
}

func asFloat(t *testing.T, v any) float64 {
	t.Helper()

	f, ok := v.(float64)
	if !ok {
		t.Fatalf("expected float64, got %T", v)
	}

	return f
}

func asIntT(t *testing.T, v any) int {
	t.Helper()

	i, ok := v.(int)
	if !ok {
		t.Fatalf("expected int, got %T", v)
	}

	return i
}

func TestWorkoutConnectJSON(t *testing.T) {
	t.Parallel()

	doc, _, err := sampleSpec().ConnectJSON()
	if err != nil {
		t.Fatal(err)
	}

	segs := asMaps(t, doc["workoutSegments"])
	steps := asMaps(t, segs[0]["workoutSteps"])

	if len(steps) != 3 || steps[1]["type"] != "RepeatGroupDTO" || steps[1]["numberOfIterations"] != 4 {
		t.Fatalf("unexpected steps: %+v", steps)
	}

	inner := asMaps(t, steps[1]["workoutSteps"])
	if asFloat(t, inner[0]["endConditionValue"]) != 400 || asMap(t, inner[0]["targetType"])["workoutTargetTypeKey"] != "pace.zone" {
		t.Fatalf("interval step wrong: %+v", inner[0])
	}

	lo, hi := asFloat(t, inner[0]["targetValueOne"]), asFloat(t, inner[0]["targetValueTwo"])
	if lo > hi || lo < 3.4 || hi > 3.8 { // 4:45 → 3.51 m/s, 4:30 → 3.70 m/s
		t.Fatalf("pace range wrong: %v-%v", lo, hi)
	}

	if asFloat(t, steps[2]["targetValueOne"]) != 110 || asFloat(t, steps[2]["endConditionValue"]) != 300 {
		t.Fatalf("cooldown wrong: %+v", steps[2])
	}

	if asIntT(t, doc["estimatedDurationInSecs"]) <= 0 {
		t.Fatal("no estimate")
	}
}

func TestWorkoutFITRoundTrip(t *testing.T) {
	t.Parallel()

	data, err := sampleSpec().FIT(1234567890, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	if n := len(f.MessagesByNum(27)); n != 5 { // warmup, interval, recovery, repeat, cooldown
		t.Fatalf("expected 5 workout steps, got %d", n)
	}

	p := fit.MustProfile()

	wk := p.DescribeMessage(f.MessagesByNum(26)[0])
	if fieldStr(&wk, "wktName") != "4x400 test" || int(fieldNum(&wk, "numValidSteps")) != 5 {
		t.Fatalf("workout header wrong: %+v", wk.Fields)
	}

	rep := p.DescribeMessage(f.MessagesByNum(27)[3])
	if int(fieldNum(&rep, "durationValue")) != 1 || int(fieldNum(&rep, "targetValue")) != 4 {
		t.Fatalf("repeat step wrong: %+v", rep.Fields)
	}
}

func TestFitName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "short ascii", input: "4x400 test", expected: "4x400 test"},
		{name: "long ascii is cut to 15 bytes", input: "a very long workout name", expected: "a very long wor"},
		{name: "multibyte cut on a character boundary", input: "ääääääääää", expected: "äääääää"},
		{name: "four-byte character is not split", input: "abcdefghijklm😀", expected: "abcdefghijklm"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := fitName(tt.input); got != tt.expected {
				t.Fatalf("fitName(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseHelpers(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]float64{"10:00": 600, "1:30:00": 5400, "90s": 90, "10m": 600, "1h5m": 3900, "12": 720, "1h30": 5400, "5m30": 330, "1h5m30": 3930} {
		if got, err := parseDurationSec(in); err != nil || got != want {
			t.Fatalf("%s -> %v %v, want %v", in, got, err, want)
		}
	}

	for in, want := range map[string]float64{"400m": 400, "2km": 2000, "2.5k": 2500, "1mi": 1609.344, "100yd": 91.44} {
		if got, err := parseDistanceM(in); err != nil || got != want {
			t.Fatalf("%s -> %v %v, want %v", in, got, err, want)
		}
	}
}

func TestParseTarget(t *testing.T) {
	t.Parallel()

	if tg, err := parseTarget("speed 10-12"); err != nil || tg.kind != targetSpeed || tg.low < 2.7 || tg.hi > 3.4 {
		t.Fatalf("speed target: %+v %v", tg, err)
	}

	for _, spec := range []string{"hr zone 3", "zone 3", "Heart rate zone 3", "heartrate zone 3", "heart  zone 3"} {
		if tg, err := parseTarget(spec); err != nil || tg.kind != targetHRZone || tg.zone != 3 {
			t.Errorf("%s: %+v %v", spec, tg, err)
		}
	}

	for _, spec := range []string{"hr 140-160", "hr 160-140", "Heart rate 140-160", "heartrate 140-160", "heart 140-160", "bpm 140-160"} {
		if tg, err := parseTarget(spec); err != nil || tg != (target{kind: targetHR, low: 140, hi: 160}) {
			t.Errorf("%s: %+v %v", spec, tg, err)
		}
	}

	for _, spec := range []string{"pace 5:00-4:00", "pace 4:00-5:00"} {
		if tg, err := parseTarget(spec); err != nil || tg != (target{kind: targetPace, low: 1000.0 / 300, hi: 1000.0 / 240}) {
			t.Errorf("%s: %+v %v", spec, tg, err)
		}
	}
}

func TestAWorkoutIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()

	of := func(st StepSpec) WorkoutSpec { return WorkoutSpec{Name: "x", Steps: []StepSpec{st}} }

	for want, spec := range map[string]WorkoutSpec{
		"workout needs a name": {Name: " "},
		`unknown sport "chess"; use running, cycling, other, swimming, strength, cardio, yoga, pilates, hiit, mobility, walking, hiking`: {Name: "x", Sport: "Chess"},
		"workout needs steps":        {Name: "x"},
		"a repeat group needs steps": of(StepSpec{Repeat: 2}),
		"a step with steps is a repeat group; give it repeat, 1 for once":                         of(StepSpec{Steps: []StepSpec{{Duration: "1m"}}}),
		"a running workout has no stroke, drill, equipment or sendOff":                            of(StepSpec{Repeat: 2, Equipment: "fins", Steps: []StepSpec{{Lap: true}}}),
		`unknown step type "sprint"; use warmup, cooldown, interval, recovery, rest, other, main`: of(StepSpec{Type: "Sprint"}),
		`bad duration ""; write it as 10:00, 90s, 10m or 1h30`:                                    of(StepSpec{Duration: " "}),
		`bad duration "10 minutes"; write it as 10:00, 90s, 10m or 1h30`:                          of(StepSpec{Duration: "10 minutes"}),
		`bad duration "1:x"; write it as 10:00, 90s, 10m or 1h30`:                                 of(StepSpec{Duration: "1:x"}),
		`bad distance "far"; write it as 400m, 2km, 1mi or 100yd`:                                 of(StepSpec{Distance: "far"}),
		"a target cannot be negative":                                                             of(StepSpec{Target: "hr -5-10"}),
		`step "interval": give one of duration, distance, calories, reps, lap or sendOff`:         of(StepSpec{Duration: "1m", Lap: true}),
		`target "hr 160" needs a range without a unit; write ` + targetForms:                      of(StepSpec{Target: "hr 160"}),
		`target "speed 10-12 km/h" needs a range without a unit; write ` + targetForms:            of(StepSpec{Target: "speed 10-12 km/h"}),
		`target "power 200-250W" needs plain numbers without a unit; write ` + targetForms:        of(StepSpec{Target: "power 200-250W"}),
		`unknown target "mood 1-2"; write ` + targetForms:                                         of(StepSpec{Target: "mood 1-2"}),
		`bad heart-rate zone in "hr zone 6"`:                                                      of(StepSpec{Target: "hr zone 6"}),
		`bad heart-rate zone in "zone x"`:                                                         of(StepSpec{Target: "zone x"}),
		`bad heart-rate zone in "hr zone"`:                                                        of(StepSpec{Target: "hr zone"}),
		`bad pace in "pace x-4:45" (use min:sec per km, or per 100 m for swimming)`:               of(StepSpec{Target: "pace x-4:45"}),
		"target upper bound must be finite and fit an unsigned 32-bit slot":                       of(StepSpec{Target: "hr 100-5000000000"}),
		`step "interval": calories must be between 1 and 100000`:                                  of(StepSpec{Calories: -5}),
		`step "interval": reps must be between 1 and 10000`:                                       of(StepSpec{Reps: -8}),
		`step "interval": weightKg must be between 0 and 650`:                                     of(StepSpec{WeightKg: -1}),
	} {
		if _, err := spec.parse(); err == nil || err.Error() != want {
			t.Errorf("refused with %v, want %s", err, want)
		}
	}
}

// Reader and writer use the same row, so a wrong number in one would go unnoticed.
func TestSportsAndStepTypesHaveTheNumbersOfConnectAndFIT(t *testing.T) {
	t.Parallel()

	for i, want := range []sportKind{
		{sportRunning, 1, sportRunning, 1, 0},
		{sportCycling, 2, sportCycling, 2, 0},
		{kindOther, 3, kindOther, 0, 0},
		{sportSwimming, 4, sportSwimming, 5, 0},
		{strength, 5, "strength_training", 10, 20},
		{cardio, 6, "cardio_training", 10, 26},
		{yoga, 7, yoga, 10, 43},
		{pilates, 8, pilates, 4, 44},
		{sportHIIT, 9, sportHIIT, 62, 0},
		{mobility, 11, mobility, 86, 0},
		{"walking", 0, "", 11, 0},
		{"hiking", 0, "", 17, 0},
	} {
		if got := sportKinds[i]; got != want {
			t.Errorf("sport %+v, want %+v", got, want)
		}
	}

	if want := []stepKind{{warmup, 1, 2}, {"cooldown", 2, 3}, {stepInterval, 3, 5}, {"recovery", 4, 4}, {stepRest, 5, 1}, {kindOther, 7, 6}, {"main", 8, 0}}; !slices.Equal(stepKinds, want) {
		t.Errorf("step types %+v, want %+v", stepKinds, want)
	}
}

// The preview shows what was read, so that a misunderstanding is seen before the
// workout is saved.
func TestThePreviewShowsWhatWasRead(t *testing.T) {
	t.Parallel()

	got, err := CreateAction{}.Preview(WorkoutSpec{Name: "x", Sport: "Running", Steps: []StepSpec{
		{Duration: "45"},
		{Repeat: 2, Type: "junk", Name: "Main set", Duration: "soon", Target: "junk", Steps: []StepSpec{{Distance: "0.25mi", Target: "bpm 140-160"}, {Type: "Rest", Name: "Knees out\nChest up"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	want := &Preview{EstimatedSec: 3589, Name: "x", Sport: sportRunning, Steps: []StepSpec{
		{Type: stepInterval, Duration: "45:00"},
		{Repeat: 2, Steps: []StepSpec{{Type: stepInterval, Distance: "402.336m", Target: "bpm 140-160"}, {Type: stepRest, Name: "Knees out Chest up", Lap: true}}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v\nwant %+v", got, want)
	}
}

func TestASpecHasNoOtherFields(t *testing.T) {
	t.Parallel()

	var w WorkoutSpec
	if err := json.Unmarshal([]byte(`{"name":"x","sport":"strength","steps":[{"repeat":2,"steps":[{"reps":5,"weight":20}]}]}`), &w); err == nil || err.Error() != `json: unknown field "weight"` {
		t.Fatalf("spec = %+v, %v", w, err)
	}
}

func TestConnectEstimatesADistanceAtItsTarget(t *testing.T) {
	t.Parallel()

	const tenK = "10km"

	for name, tc := range map[string]struct {
		sport string
		step  StepSpec
		want  int
	}{
		"swim at a pace":         {sportSwimming, StepSpec{Distance: "1500m", Target: "pace 2:00-2:10"}, 1872},
		"run at a pace":          {sportRunning, StepSpec{Distance: tenK, Target: "pace 4:00-4:10"}, 2448},
		"ride at a speed":        {sportCycling, StepSpec{Distance: tenK, Target: "speed 20-40"}, 1200},
		"run at a heart rate":    {sportRunning, StepSpec{Distance: tenK, Target: "hr 140-160"}, 3600},
		"run without a target":   {sportRunning, StepSpec{Distance: tenK}, 3600},
		"ride without a target":  {sportCycling, StepSpec{Distance: "50km"}, 7200},
		"swim without a target":  {sportSwimming, StepSpec{Distance: "100m"}, 120},
		"run at an empty target": {sportRunning, StepSpec{Distance: tenK, Target: "speed 0-0"}, 3600},
	} {
		doc, _, err := (&WorkoutSpec{Name: "x", Sport: tc.sport, Steps: []StepSpec{tc.step}}).ConnectJSON()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}

		if got := doc["estimatedDurationInSecs"]; got != tc.want {
			t.Errorf("%s: %v s, want %d", name, got, tc.want)
		}
	}
}

func TestWorkoutRejectsCalorieOverflow(t *testing.T) {
	t.Parallel()

	w := &WorkoutSpec{Name: "x", Steps: []StepSpec{{Calories: maxStepCalories + 1}}}
	if _, err := w.parse(); err == nil {
		t.Fatal("expected an error for calories above the limit")
	}
}

const (
	fitPose  = "pose" // the FIT name of the yoga pose category
	restNote = "Rest" // a step name used as a note
)

func exerciseSpec() *WorkoutSpec {
	return &WorkoutSpec{Name: "flow", Sport: yoga, Steps: []StepSpec{
		{Exercise: "pose/downward facing dog", Duration: "30s"},
		{Repeat: 2, Steps: []StepSpec{{Exercise: "hip raise/clams", Duration: "20s"}, {Type: restStep, Duration: "10s"}}},
		{Exercise: dogID, Duration: "30s"},
		{Name: "breathe", Duration: "1m"},
	}}
}

func TestWorkoutNamesExercisesByID(t *testing.T) {
	t.Parallel()

	w := exerciseSpec()
	if _, err := w.parse(); err != nil {
		t.Fatal(err)
	}

	if w.Steps[0].Exercise != dogID || w.Steps[1].Steps[0].Exercise != "HIP_RAISE/CLAMS" {
		t.Fatalf("exercises not normalised: %+v", w.Steps)
	}
}

func TestWorkoutRejectsExercises(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		step StepSpec
		want string
	}{
		{name: "unknown", step: StepSpec{Exercise: "POSE/FLYING_DOG", Lap: true}, want: "unknown exercise"},
		{name: "name without a category", step: StepSpec{Exercise: "deadlift", Lap: true}, want: "needs its category"},
		{name: "on a repeat group", step: StepSpec{Exercise: "POSE/CAT", Repeat: 2, Steps: []StepSpec{{Lap: true}}}, want: "repeat group cannot name an exercise"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := &WorkoutSpec{Name: "x", Sport: yoga, Steps: []StepSpec{tt.step}}
			if _, err := w.parse(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parse() = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestWorkoutLimitsExercisesToGymSports(t *testing.T) {
	t.Parallel()

	for _, sport := range []string{strength, cardio, sportHIIT, yoga, pilates, mobility} {
		w := &WorkoutSpec{Name: "x", Sport: sport, Steps: []StepSpec{{Exercise: dogID, Lap: true}}}
		if _, err := w.parse(); err != nil {
			t.Errorf("%s: %v", sport, err)
		}
	}

	for _, sport := range []string{sportRunning, "cycling", "swimming", "walking", "hiking", kindOther, ""} {
		w := &WorkoutSpec{Name: "x", Sport: sport, Steps: []StepSpec{{Repeat: 2, Steps: []StepSpec{{Exercise: dogID, Lap: true}}}}}
		if _, err := w.parse(); err == nil || !strings.Contains(err.Error(), "cannot name exercises; use strength, cardio, hiit, yoga, pilates, mobility") {
			t.Errorf("%q: parse() = %v, want the sport refused", sport, err)
		}
	}
}

func TestWorkoutExercises(t *testing.T) {
	t.Parallel()

	w := exerciseSpec()
	if _, err := w.parse(); err != nil {
		t.Fatal(err)
	}

	got := w.Exercises()
	if len(got) != 2 || got[0].ID != dogID || got[0].Title != "Downward Facing Dog Pose" || got[1].ID != "HIP_RAISE/CLAMS" {
		t.Fatalf("Exercises() = %+v", got)
	}

	if none := sampleSpec().Exercises(); len(none) != 0 {
		t.Fatalf("a workout without exercises lists %v", none)
	}
}

func TestWorkoutConnectJSONNamesExercises(t *testing.T) {
	t.Parallel()

	doc, _, err := exerciseSpec().ConnectJSON()
	if err != nil {
		t.Fatal(err)
	}

	steps := asMaps(t, asMaps(t, doc["workoutSegments"])[0]["workoutSteps"])
	inner := asMaps(t, steps[1]["workoutSteps"])

	for _, tt := range []struct {
		step           map[string]any
		category, name any
	}{
		{step: steps[0], category: "POSE", name: "DOWNWARD_FACING_DOG"},
		{step: inner[0], category: "HIP_RAISE", name: "CLAMS"},
		{step: inner[1]},
		{step: steps[2], category: "POSE", name: "DOWNWARD_FACING_DOG"},
		{step: steps[3]},
	} {
		if tt.step["category"] != tt.category || tt.step["exerciseName"] != tt.name {
			t.Errorf("step %v: category=%v exerciseName=%v, want %v %v", tt.step["stepOrder"], tt.step["category"], tt.step["exerciseName"], tt.category, tt.name)
		}
	}
}

func TestWorkoutFITNamesExercises(t *testing.T) {
	t.Parallel()

	data, err := exerciseSpec().FIT(1234567890, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	p := fit.MustProfile()
	steps := f.MessagesByNum(27)

	for i, want := range []struct {
		category string
		name     float64
	}{
		{category: fitPose, name: 21},
		{category: "hipRaise", name: 44},
		{}, // rest
		{}, // repeat
		{category: fitPose, name: 21},
		{}, // breathe
	} {
		m := p.DescribeMessage(steps[i])

		got := fieldStr(&m, "exerciseCategory")
		if got != want.category {
			t.Errorf("step %d exerciseCategory = %q, want %q", i, got, want.category)
		}

		if want.category != "" && fieldNum(&m, "exerciseName") != want.name {
			t.Errorf("step %d exerciseName = %v, want %v", i, fieldNum(&m, "exerciseName"), want.name)
		}
	}

	titles := f.MessagesByNum(264)
	if len(titles) != 2 { // the pose is named twice and titled once
		t.Fatalf("got %d exercise titles, want 2", len(titles))
	}

	for i, want := range []struct{ category, title string }{
		{category: fitPose, title: "Downward Facing Dog Pose"},
		{category: "hipRaise", title: "Clams"},
	} {
		m := p.DescribeMessage(titles[i])
		if fieldStr(&m, "exerciseCategory") != want.category || fieldStr(&m, "wktStepName") != want.title || fieldNum(&m, "messageIndex") != float64(i) {
			t.Errorf("exercise title %d = %+v, want %s %q", i, m.Fields, want.category, want.title)
		}
	}
}

func TestWorkoutFITStoresStepNamesAsNotes(t *testing.T) {
	t.Parallel()

	long := "A step name longer than fifteen bytes"
	w := &WorkoutSpec{Name: "x", Sport: yoga, Steps: []StepSpec{
		{Name: long, Exercise: dogID, Duration: "30s"},
		{Repeat: 2, Steps: []StepSpec{{Duration: "20s"}, {Type: "rest", Name: restNote, Duration: "10s"}}},
	}}

	data, err := w.FIT(1, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	p := fit.MustProfile()

	for i, want := range []string{long, "", restNote, ""} { // named, unnamed, named rest, repeat
		m := p.DescribeMessage(f.MessagesByNum(27)[i])
		if got := fieldStr(&m, "notes"); got != want {
			t.Errorf("step %d notes = %q, want %q", i, got, want)
		}
	}

	if m := p.DescribeMessage(f.MessagesByNum(27)[0]); fieldStr(&m, "wktStepName") != "A step name lon" || fieldStr(&m, "exerciseCategory") != fitPose {
		t.Errorf("step 0 = %+v", m.Fields)
	}

	memos := f.MessagesByNum(145)
	if len(memos) != 2 {
		t.Fatalf("got %d memo_glob messages, want 2", len(memos))
	}

	for i, want := range []struct {
		parent float64
		text   string
	}{{parent: 0, text: long}, {parent: 2, text: restNote}} {
		m := p.DescribeMessage(memos[i])

		if memoText(t, &m) != want.text || fieldNum(&m, "parentIndex") != want.parent || fieldStr(&m, "mesgNum") != "workoutStep" || fieldNum(&m, "fieldNum") != 8 {
			t.Errorf("memo %d = %+v, want %q for step %v", i, m.Fields, want.text, want.parent)
		}
	}
}

// memoText reads the text a memo_glob message carries in its data bytes.
func memoText(t *testing.T, m *fit.NamedMessage) string {
	t.Helper()

	field, ok := m.FieldByName("data")
	if !ok {
		t.Fatal("memo_glob has no data")
	}

	raw, _ := field.Value.([]any)
	text := []byte{}

	for _, b := range raw {
		if b != nil {
			text = append(text, byte(fitNumber(b)))
		}
	}

	return string(text)
}

// A note follows its step, sized to its own text, and a step without a name
// keeps the layout it had before notes existed, as in Garmin Connect's files.
func TestWorkoutFITLaysNotesOutPerStep(t *testing.T) {
	t.Parallel()

	longest := strings.Repeat("a", 252) + "é" // 254 bytes
	w := &WorkoutSpec{Name: "x", Sport: yoga, Steps: []StepSpec{{Name: longest, Lap: true}, {Lap: true}, {Name: "\x00 Rest\t\x00 ", Type: "rest", Lap: true}}}

	data, err := w.FIT(1, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	want := []noteRecord{{num: 27, notes: 255}, {num: 145, bytes: 255}, {num: 27}, {num: 27, notes: 5}, {num: 145, bytes: 5}}
	if got := noteRecords(f); !slices.Equal(got, want) {
		t.Fatalf("records = %+v, want %+v", got, want)
	}

	if w.Steps[2].Name != restNote {
		t.Fatalf("name not cleaned: %q", w.Steps[2].Name)
	}
}

func TestWorkoutRefusesALongStepName(t *testing.T) {
	t.Parallel()

	wide := strings.Repeat("a", 253) + "é" // 255 bytes: one over the limit

	w := &WorkoutSpec{Name: "x", Sport: yoga, Steps: []StepSpec{{Name: wide, Lap: true}}}
	if _, err := w.parse(); err == nil || !strings.Contains(err.Error(), "longer than 254 bytes") {
		t.Fatalf("parse() = %v, want the long name refused", err)
	}
}

// noteRecord is a workout_step or memo_glob record with the size of its
// notes field or of its memo data.
type noteRecord struct {
	num          uint16
	notes, bytes int
}

// noteRecords lists the step and memo records of a file in file order.
func noteRecords(f *fit.File) []noteRecord {
	var out []noteRecord

	for _, r := range f.Records {
		if r.Kind != fit.RecData || r.Msg.Def.GlobalNum != 27 && r.Msg.Def.GlobalNum != 145 {
			continue
		}

		rec := noteRecord{num: r.Msg.Def.GlobalNum}

		for _, fd := range r.Msg.Def.Fields {
			switch {
			case rec.num == 27 && fd.Num == 8:
				rec.notes = int(fd.Size)
			case rec.num == 145 && fd.Num == 4:
				rec.bytes = int(fd.Size)
			}
		}

		out = append(out, rec)
	}

	return out
}

func TestWorkoutConnectJSONSport(t *testing.T) {
	t.Parallel()

	// Garmin Connect's sport ids, read from workouts it stores.
	for sport, want := range map[string][2]any{mobility: {11, mobility}, yoga: {7, yoga}, pilates: {8, pilates}} {
		w := &WorkoutSpec{Name: "x", Sport: sport, Steps: []StepSpec{{Lap: true}}}

		doc, _, err := w.ConnectJSON()
		if err != nil {
			t.Fatal(err)
		}

		got := asMap(t, doc["sportType"])
		if got["sportTypeId"] != want[0] || got["sportTypeKey"] != want[1] {
			t.Errorf("%s: sportType = %v, want %v", sport, got, want)
		}
	}
}

func TestWorkoutFITWithoutNamesKeepsTheBaseStepLayout(t *testing.T) {
	t.Parallel()

	data, err := sampleSpec().FIT(1, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	if n := len(f.MessagesByNum(145)); n != 0 {
		t.Fatalf("%d memo_glob messages in a workout without step names", n)
	}

	if got, want := len(f.MessagesByNum(27)[0].Fields), len(fitStepDefs); got != want {
		t.Fatalf("step has %d fields, want the base %d", got, want)
	}
}

func TestWorkoutFITSport(t *testing.T) {
	t.Parallel()

	// The pairs Garmin Connect writes into its own workout files.
	for _, tt := range []struct{ sport, fitSport, fitSubSport string }{
		{sport: sportRunning, fitSport: "running", fitSubSport: "generic"},
		{sport: yoga, fitSport: "training", fitSubSport: yoga},
		{sport: pilates, fitSport: "fitnessEquipment", fitSubSport: pilates},
		{sport: strength, fitSport: "training", fitSubSport: "strengthTraining"},
		{sport: cardio, fitSport: "training", fitSubSport: "cardioTraining"},
		{sport: sportHIIT, fitSport: "hiit", fitSubSport: "generic"},
		{sport: mobility, fitSport: mobility, fitSubSport: "generic"},
	} {
		t.Run(tt.sport, func(t *testing.T) {
			t.Parallel()

			w := &WorkoutSpec{Name: "x", Sport: tt.sport, Steps: []StepSpec{{Lap: true}}}

			data, err := w.FIT(1, time.Unix(1700000000, 0))
			if err != nil {
				t.Fatal(err)
			}

			f, err := fit.Decode(data)
			if err != nil {
				t.Fatal(err)
			}

			m := fit.MustProfile().DescribeMessage(f.MessagesByNum(26)[0])
			if got, gotSub := fieldStr(&m, "sport"), fieldStr(&m, "subSport"); got != tt.fitSport || gotSub != tt.fitSubSport {
				t.Fatalf("sport = %s/%s, want %s/%s", got, gotSub, tt.fitSport, tt.fitSubSport)
			}
		})
	}
}

func fieldStr(m *fit.NamedMessage, name string) string {
	f, ok := m.FieldByName(name)
	if !ok || f.Value == nil {
		return ""
	}

	return fmt.Sprint(f.Value)
}

func fieldNum(m *fit.NamedMessage, name string) float64 {
	f, ok := m.FieldByName(name)
	if !ok {
		return math.NaN()
	}

	return fitNumber(f.Value)
}

// fitNumber reads a field of any of the number types FIT has; NaN is no number.
func fitNumber(v any) float64 {
	n, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	if err != nil {
		return math.NaN()
	}

	return n
}
