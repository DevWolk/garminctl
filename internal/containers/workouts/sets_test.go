package workouts

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const benchPress = "BENCH_PRESS/BARBELL_BENCH_PRESS"

func specFrom(t *testing.T, doc string) *WorkoutSpec {
	t.Helper()

	var w WorkoutSpec
	if err := json.Unmarshal([]byte(doc), &w); err != nil {
		t.Fatal(err)
	}

	return &w
}

// nestedSpec repeats a block twice; the block holds a group of three.
func nestedSpec(t *testing.T) *WorkoutSpec {
	t.Helper()

	return specFrom(t, `{"name":"Nested","sport":"running","steps":[
	  {"repeat":2,"steps":[{"duration":"1m"},{"repeat":3,"steps":[{"distance":"200m"},{"type":"recovery","duration":"30s"}]}]},
	  {"type":"cooldown","duration":"5m"}]}`)
}

func TestWorkoutFITFlattensNestedRepeats(t *testing.T) {
	t.Parallel()

	data, err := nestedSpec(t).fit(1234567890, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	p := fit.MustProfile()
	steps := f.MessagesByNum(27)

	// 0 run, 1 200m, 2 recovery, 3 repeat from 1 ×3, 4 repeat from 0 ×2, 5 cooldown.
	if len(steps) != 6 {
		t.Fatalf("got %d workout steps, want 6", len(steps))
	}

	for _, want := range []struct{ index, from, times int }{{index: 3, from: 1, times: 3}, {index: 4, from: 0, times: 2}} {
		m := p.DescribeMessage(steps[want.index])
		if fieldStr(&m, "durationType") != "repeatUntilStepsCmplt" || int(fieldNum(&m, "durationValue")) != want.from || int(fieldNum(&m, "targetValue")) != want.times {
			t.Errorf("step %d = %+v, want repeat from %d ×%d", want.index, m.Fields, want.from, want.times)
		}
	}
}

func TestWorkoutConnectJSONNestsRepeats(t *testing.T) {
	t.Parallel()

	doc, _, err := nestedSpec(t).connectJSON()
	if err != nil {
		t.Fatal(err)
	}

	steps := asMaps(t, asMaps(t, doc["workoutSegments"])[0]["workoutSteps"])
	inner := asMaps(t, steps[0]["workoutSteps"])

	if steps[0]["type"] != "RepeatGroupDTO" || steps[0]["numberOfIterations"] != 2 || len(inner) != 2 {
		t.Fatalf("outer group = %+v", steps[0])
	}

	if inner[1]["type"] != "RepeatGroupDTO" || inner[1]["numberOfIterations"] != 3 || len(asMaps(t, inner[1]["workoutSteps"])) != 2 {
		t.Fatalf("inner group = %+v", inner[1])
	}
}

func setsSpec(t *testing.T) *WorkoutSpec {
	t.Helper()

	return specFrom(t, `{"name":"Bench","sport":"strength","steps":[
	  {"repeat":3,"steps":[{"exercise":"`+benchPress+`","reps":8,"weightKg":62.5},{"type":"rest","duration":"90s"}]}]}`)
}

func TestWorkoutConnectJSONCountsRepsAndWeight(t *testing.T) {
	t.Parallel()

	doc, _, err := setsSpec(t).connectJSON()
	if err != nil {
		t.Fatal(err)
	}

	set := asMaps(t, asMaps(t, asMaps(t, doc["workoutSegments"])[0]["workoutSteps"])[0]["workoutSteps"])[0]

	end := asMap(t, set["endCondition"])
	if end["conditionTypeId"] != 10 || end["conditionTypeKey"] != "reps" || asFloat(t, set["endConditionValue"]) != 8 {
		t.Fatalf("set end = %+v value %v", end, set["endConditionValue"])
	}

	unit := asMap(t, set["weightUnit"])
	if asFloat(t, set["weightValue"]) != 62500 || unit["unitId"] != 8 || unit["unitKey"] != "kilogram" {
		t.Fatalf("set weight = %v %+v", set["weightValue"], unit)
	}

	// The shared unit must not be the map later steps change.
	unit["unitId"] = 0

	if weightUnitKilogram["unitId"] != 8 {
		t.Fatal("a rendered step shares the weight unit table")
	}
}

func TestWorkoutFITCountsRepsAndWeight(t *testing.T) {
	t.Parallel()

	data, err := setsSpec(t).fit(1234567890, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	p := fit.MustProfile()
	set := p.DescribeMessage(f.MessagesByNum(27)[0])

	if fieldStr(&set, "durationType") != "reps" || fieldNum(&set, "durationValue") != 8 {
		t.Errorf("set duration = %s %v, want reps 8", fieldStr(&set, "durationType"), fieldNum(&set, "durationValue"))
	}

	if fieldNum(&set, "exerciseWeight") != 62.5 || fieldStr(&set, "weightDisplayUnit") != "kilogram" {
		t.Errorf("set weight = %v %s, want 62.5 kilogram", fieldNum(&set, "exerciseWeight"), fieldStr(&set, "weightDisplayUnit"))
	}

	rest := p.DescribeMessage(f.MessagesByNum(27)[1])
	if v := fieldNum(&rest, "exerciseWeight"); !math.IsNaN(v) {
		t.Errorf("rest step carries weight %v, want no value", v)
	}
}

func TestWorkoutRefusesBadSets(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, doc, want string }{
		{name: "too deep", doc: `{"name":"x","sport":"running","steps":[{"repeat":2,"steps":[{"repeat":2,"steps":[{"repeat":2,"steps":[{"repeat":2,"steps":[{"duration":"1m"}]}]}]}]}]}`, want: "nest at most 3"},
		{name: "reps in a run", doc: `{"name":"x","sport":"running","steps":[{"reps":10}]}`, want: "cannot count reps"},
		{name: "weight in a ride", doc: `{"name":"x","sport":"cycling","steps":[{"duration":"1m","weightKg":5}]}`, want: "cannot count reps or set weights"},
		{name: "group with reps", doc: `{"name":"x","sport":"strength","steps":[{"repeat":2,"reps":5,"steps":[{"reps":5}]}]}`, want: "repeat group cannot have reps"},
		{name: "reps and time", doc: `{"name":"x","sport":"strength","steps":[{"reps":5,"duration":"1m"}]}`, want: "one of duration, distance, calories, reps, lap or sendOff"},
		{name: "heavy", doc: `{"name":"x","sport":"strength","steps":[{"reps":5,"weightKg":700}]}`, want: "weightKg must be between"},
		{name: "many reps", doc: `{"name":"x","sport":"strength","steps":[{"reps":10001}]}`, want: "reps must be between"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := specFrom(t, tc.doc).parse(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("parse() = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestWorkoutWalkingStaysOffConnect(t *testing.T) {
	t.Parallel()

	for _, sport := range []string{"walking", "hiking"} {
		w := specFrom(t, `{"name":"x","sport":"`+sport+`","steps":[{"duration":"30m"}]}`)

		if _, _, err := w.connectJSON(); err == nil || !strings.Contains(err.Error(), "save it only to the watch") {
			t.Errorf("%s ConnectJSON() = %v, want it refused", sport, err)
		}

		if _, err := w.fit(1234567890, time.Unix(1700000000, 0)); err != nil {
			t.Errorf("%s FIT() = %v", sport, err)
		}
	}
}
