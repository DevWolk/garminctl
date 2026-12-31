package workouts

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// connectWorkout has the shape Garmin Connect answers with: ids, units and
// empty fields around the few values that matter.
func connectWorkout(sport, extra string, steps ...string) string {
	return fmt.Sprintf(`{"workoutId":42,"ownerId":1,"workoutName":"Fixture","description":"About","updatedDate":"2026-07-22T20:20:32.0",`+
		`"sportType":{"sportTypeId":1,"sportTypeKey":%q},"subSportType":"GENERIC","estimatedDurationInSecs":2400.4,"workoutProvider":"MSN",`+
		`"author":{"userProfilePk":1,"displayName":"owner"},%s"workoutSegments":[{"segmentOrder":1,"workoutSteps":[%s]}]}`, sport, extra, strings.Join(steps, ","))
}

func connectStep(order int, kind, end string, value float64, more string) string {
	return fmt.Sprintf(`{"type":"ExecutableStepDTO","stepId":10531709907,"stepOrder":%d,"stepType":{"stepTypeId":3,"stepTypeKey":%q,"displayOrder":3},`+
		`"childStepId":null,"endCondition":{"conditionTypeId":2,"conditionTypeKey":%q},"endConditionValue":%g,`+
		`"targetType":null,"targetValueOne":null,"zoneNumber":null,"strokeType":{"strokeTypeId":0,"strokeTypeKey":null},`+
		`"equipmentType":{"equipmentTypeId":0,"equipmentTypeKey":null},"weightValue":null,"weightUnit":{"unitId":8}%s}`, order, kind, end, value, more)
}

func getRecord(t *testing.T, doc string) *WorkoutRecord {
	t.Helper()

	got, err := (GetAction{newFakeAccount(map[string]string{"GET /workout-service/workout/42": doc})}).Run(t.Context(), 42)
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func TestGetReturnsTheWorkoutAsASpec(t *testing.T) {
	t.Parallel()

	got := getRecord(t, connectWorkout("strength_training", "",
		connectStep(1, "warmup", "time", 330, `,"description":"Easy"`),
		`{"type":"RepeatGroupDTO","stepOrder":2,"stepType":{"stepTypeId":6,"stepTypeKey":"repeat"},"numberOfIterations":3,"endCondition":{"conditionTypeKey":"iterations"},"endConditionValue":3.0,"workoutSteps":[`+
			connectStep(3, stepInterval, "reps", 10, `,"category":"SQUAT","exerciseName":"GOBLET_SQUAT","weightValue":16000.0`)+","+
			connectStep(4, "rest", "lap.button", 0, `,"weightValue":-1.0`)+`]}`,
		connectStep(5, "cooldown", "time", 3725, ""),
	))

	want := &WorkoutRecord{
		ID: 42, EstimatedSec: 2400, Provider: "MSN", Updated: "2026-07-22",
		Name: "Fixture", Sport: strength, Description: "About", Steps: []StepSpec{
			{Type: "warmup", Name: "Easy", Duration: "5:30"},
			{Repeat: 3, Steps: []StepSpec{
				{Type: stepInterval, Reps: 10, WeightKg: 16, Exercise: "SQUAT/GOBLET_SQUAT"},
				{Type: restStep, Lap: true},
			}},
			{Type: "cooldown", Duration: "1:02:05"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("record = %+v\nwant %+v", got, want)
	}
}

// TestGetReadsBackWhatCreateWrites sends each target and end condition the way
// CreateAction does and wants the same words back.
func TestGetReadsBackWhatCreateWrites(t *testing.T) {
	t.Parallel()

	for _, spec := range []WorkoutSpec{
		{Name: "Run", Sport: sportRunning, Steps: []StepSpec{
			{Type: stepInterval, Distance: "400m", Target: "pace 4:30-4:45"},
			{Type: stepInterval, Duration: "37.5s", Target: "speed 10-12.5"},
			{Type: stepInterval, Calories: 50, Target: "hr 140-160"},
			{Type: "recovery", Duration: "1:30", Target: "hr zone 2"},
			{Type: stepInterval, Distance: "1609.344m", Target: "cadence 170-180"},
			{Type: "main", Lap: true, Target: "power 200-250"},
		}},
		{Name: "Swim", Sport: sportSwimming, PoolLength: "25yd", Steps: []StepSpec{{Type: stepInterval, Distance: hundredM, Target: "pace 2:10-2:15"}}},
		{Name: "Gym", Sport: "cardio", Steps: []StepSpec{{Repeat: 2, Steps: []StepSpec{{Repeat: 3, Steps: []StepSpec{{Type: stepInterval, Reps: 8, WeightKg: 12.5}}}}}}},
	} {
		t.Run(spec.Name, func(t *testing.T) {
			t.Parallel()

			sent := spec
			sent.Steps = slices.Clone(spec.Steps)

			doc, err := sent.ConnectJSON()
			if err != nil {
				t.Fatal(err)
			}

			doc["workoutId"] = 42

			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}

			got := getRecord(t, string(data))
			if !reflect.DeepEqual(got.WorkoutSpec, spec) || got.LeftOut != nil {
				t.Fatalf("spec = %+v, left out %q\nwant %+v", got.WorkoutSpec, got.LeftOut, spec)
			}
		})
	}
}

// TestGetRoundsAndOrdersTargets reads values a spec writes differently: a pace
// per mile, a speed with decimals, bounds in either order.
func TestGetRoundsAndOrdersTargets(t *testing.T) {
	t.Parallel()

	target := func(key string, one, two float64) string {
		return strings.Replace(connectStep(1, stepInterval, "distance", 1000, ""), `"targetType":null,"targetValueOne":null`,
			fmt.Sprintf(`"targetType":{"workoutTargetTypeKey":%q},"targetValueOne":%g,"targetValueTwo":%g`, key, one, two), 1)
	}

	const cycling = "cycling"

	for _, test := range []struct{ sport, step, want string }{
		{sportRunning, target("pace.zone", 3.7253, 3.8317), "pace 4:21-4:28"},
		{sportSwimming, target("pace.zone", 0.8, 0.75), "pace 2:05-2:13"},
		{cycling, target("speed.zone", 8.3333, 7.7777), "speed 28-30"},
		{cycling, target("cadence", 95, 85), "cadence 85-95"},
		{cycling, target("power.zone", 0, 100), "power 0-100"},
	} {
		got := getRecord(t, connectWorkout(test.sport, "", test.step))
		if got.Steps[0].Target != test.want || got.LeftOut != nil {
			t.Errorf("%s: target %q, left out %q, want %q", test.sport, got.Steps[0].Target, got.LeftOut, test.want)
		}
	}
}

func TestGetReadsPoolsAndNotes(t *testing.T) {
	t.Parallel()

	for unit, want := range map[string]string{"meter": "20m", "yard": "20yd"} {
		got := getRecord(t, connectWorkout("swimming", `"poolLength":20.0,"poolLengthUnit":{"unitKey":"`+unit+`"},`, connectStep(1, "rest", "fixed.rest", 20, `,"description":"Shake\n out "`)))

		if step := got.Steps[0]; got.PoolLength != want || step.Name != "Shake out" || step.Duration != "0:20" || !slices.Equal(got.LeftOut, []string{"step 1: end fixed.rest"}) {
			t.Errorf("record = %+v", got)
		}
	}
}

func TestGetNamesWhatAnUpdateWouldDrop(t *testing.T) {
	t.Parallel()

	target := `"targetType":null,"targetValueOne":null`
	percent := `"targetType":{"workoutTargetTypeKey":"power.zone"},"targetValueTwo":95,"targetValueUnit":{"unitKey":"percent"},"targetValueOne":85`
	untargeted := `"targetType":{"workoutTargetTypeKey":"no.target"},"targetValueTwo":2,"targetValueOne":1`

	got := getRecord(t, strings.Replace(connectWorkout("cycling", "",
		`{"type":"RepeatGroupDTO","stepOrder":1,"numberOfIterations":null,"skipLastRestStep":true,"smartRepeat":true,"description":"Until\nthe bell","endCondition":{"conditionTypeKey":"time"},"endConditionValue":600,"workoutSteps":[`+
			strings.Replace(connectStep(2, stepInterval, "time", 60, ""), target, percent, 1)+`]}`,
		strings.Replace(connectStep(3, stepInterval, "heart.rate", 150, `,"endConditionCompare":"gt","secondaryTargetType":{"workoutTargetTypeKey":"cadence"},"secondaryTargetValueOne":80,"secondaryTargetValueTwo":90`), target, untargeted, 1),
	), `"subSportType":"GENERIC"`, `"subSportType":"INDOOR_CYCLING"`, 1))

	wantSteps := []StepSpec{{Repeat: 1, Steps: []StepSpec{{Type: stepInterval, Duration: "1:00"}}}, {Type: stepInterval}}
	wantLeft := []string{
		"sub-sport INDOOR_CYCLING", "step 1: repeats until time 600", "step 1: skips the last rest", "step 1: smart repeat", `step 1: note "Until the bell"`, "step 2: target power.zone 85-95 percent",
		"step 3: end heart.rate gt 150", "step 3: secondary target cadence 80-90",
	}

	if !reflect.DeepEqual(got.Steps, wantSteps) || !slices.Equal(got.LeftOut, wantLeft) {
		t.Fatalf("steps %+v\nleft out %q\nwant %q", got.Steps, got.LeftOut, wantLeft)
	}
}

func TestGetNamesWhatASpecCannotSay(t *testing.T) {
	t.Parallel()

	got := getRecord(t, connectWorkout("multi_sport", "",
		connectStep(1, "rest", "fixed.rest", 30, `,"strokeType":{"strokeTypeKey":"free"},"equipmentType":{"equipmentTypeKey":"fins"}`),
		connectStep(2, stepInterval, "heart.rate", 150, `,"category":"CARDIO","exerciseName":null`),
		strings.Replace(connectStep(3, stepInterval, "time", 60, `,"secondaryTargetType":{"workoutTargetTypeKey":"cadence"}`), `"targetType":null,"targetValueOne":null,"zoneNumber":null`, `"targetType":{"workoutTargetTypeKey":"power.zone"},"targetValueOne":null,"zoneNumber":3`, 1),
	))

	want := []string{
		"step 1: end fixed.rest", "step 1: stroke free", "step 1: equipment fins",
		"step 2: end heart.rate 150", "step 2: exercise category CARDIO",
		"step 3: target power.zone 3", "step 3: secondary target cadence",
	}
	if got.Sport != "multi_sport" || !slices.Equal(got.LeftOut, want) {
		t.Fatalf("sport %q left out %q\nwant %q", got.Sport, got.LeftOut, want)
	}
}

// Connect's editor keeps a swim pace as the second target, and may give a rest
// a stroke, which a spec cannot say.
func TestGetSwimSteps(t *testing.T) {
	t.Parallel()

	const pace = `,"secondaryTargetType":{"workoutTargetTypeKey":"pace.zone"},"secondaryTargetValueOne":1,"secondaryTargetValueTwo":0.8,"secondaryZoneNumber":null`

	got := getRecord(t, connectWorkout("swimming", `"poolLength":25.0,"poolLengthUnit":{"unitKey":"meter"},`,
		connectStep(1, stepInterval, "distance", 100, pace+`,"drillType":{"drillTypeKey":"kick"}`),
		connectStep(2, "rest", "fixed.repetition", 150, `,"strokeType":{"strokeTypeKey":"any_stroke"}`),
		connectStep(3, stepInterval, "distance", 50, `,"strokeType":{"strokeTypeKey":"sidestroke"}`),
		connectStep(4, stepInterval, "distance", 50, pace+`,"secondaryTargetValueUnit":{"unitKey":"percent"}`),
		strings.Replace(connectStep(5, stepInterval, "distance", 50, pace), `"targetType":null,"targetValueOne":null,"zoneNumber":null`, `"targetType":{"workoutTargetTypeKey":"heart.rate.zone"},"targetValueOne":null,"zoneNumber":3`, 1),
	))

	wantSteps := []StepSpec{
		{Type: stepInterval, Distance: hundredM, Target: "pace 1:40-2:05", Drill: kick},
		{Type: stepRest, SendOff: "2:30"},
		{Type: stepInterval, Distance: fiftyM},
		{Type: stepInterval, Distance: fiftyM},
		{Type: stepInterval, Distance: fiftyM, Target: "hr zone 3"},
	}
	wantLeft := []string{
		"step 2: stroke any_stroke", "step 3: stroke sidestroke",
		"step 4: secondary target pace.zone 1-0.8 percent", "step 5: secondary target pace.zone 1-0.8",
	}

	if !reflect.DeepEqual(got.Steps, wantSteps) || !slices.Equal(got.LeftOut, wantLeft) {
		t.Fatalf("steps %+v\nleft out %q\nwant %+v\n%q", got.Steps, got.LeftOut, wantSteps, wantLeft)
	}
}

func TestGetJoinsSegments(t *testing.T) {
	t.Parallel()

	one := `{"workoutSteps":[` + connectStep(1, stepInterval, "time", 60, "") + `]}`

	got := getRecord(t, `{"workoutId":42,"workoutName":"Two","sportType":{"sportTypeKey":"running"},"workoutSegments":[`+one+","+one+`]}`)
	if len(got.Steps) != 2 || len(got.LeftOut) != 1 || !strings.Contains(got.LeftOut[0], "2 segments") {
		t.Fatalf("record = %+v", got)
	}
}

func TestGetAndDeletePreviewRefuseAnEmptyAnswer(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{"GET /workout-service/workout/42": `null`})

	if got, err := (GetAction{acct}).Run(t.Context(), 42); err == nil {
		t.Fatalf("get = %+v, want an error", got)
	}

	if got, err := (DeleteAction{acct}).Preview(t.Context(), 42); err == nil {
		t.Fatalf("preview = %+v, want an error", got)
	}
}

func TestDeletePreviewNamesTheWorkout(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{"GET /workout-service/workout/42": connectWorkout("cardio_training", "")})

	got, err := (DeleteAction{acct}).Preview(t.Context(), 42)
	if err != nil {
		t.Fatal(err)
	}

	if want := (CloudWorkout{ID: 42, Name: "Fixture", Sport: "cardio_training", Duration: 2400, Updated: "2026-07-22"}); *got != want {
		t.Fatalf("preview = %+v, want %+v", *got, want)
	}
}

// emptyAccount is a Connect that has nothing of what it is asked for.
type emptyAccount struct{ *fakeAccount }

func (emptyAccount) GetJSON(context.Context, string, any) error {
	return refusal.Missingf("Garmin answered HTTP 404")
}

func (emptyAccount) SendJSON(context.Context, string, string, any, any) error {
	return refusal.Missingf("Garmin answered HTTP 404")
}

func TestAWorkoutThatConnectDoesNotHaveIsMissing(t *testing.T) {
	t.Parallel()

	acct := emptyAccount{newFakeAccount(nil)}
	_, read := (GetAction{acct}).Run(t.Context(), 7)

	for name, err := range map[string]error{"get": read, "delete": DeleteAction{acct}.Run(t.Context(), 7)} {
		if refusal.KindOf(err) != refusal.Missing || err.Error() != "no workout 7 in Garmin Connect" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
