package workouts

import (
	"slices"
	"strings"
	"testing"
)

const (
	dogID    = "POSE/DOWNWARD_FACING_DOG"
	yoga     = sportYoga
	pilates  = sportPilates
	mobility = "mobility"
	strength = "strength"
	cardio   = "cardio"
	warmup   = "warmup"
)

func TestParseExercises(t *testing.T) {
	t.Parallel()

	c, err := loadExercises()
	if err != nil {
		t.Fatalf("embedded catalog: %v", err)
	}

	if want := []string{mobility, pilates, strength, yoga}; !slices.Equal(c.names, want) {
		t.Fatalf("catalogs = %v, want %v", c.names, want)
	}

	if len(c.all) < 1500 {
		t.Fatalf("only %d exercises", len(c.all))
	}

	if child := c.byID["POSE/CHILDS"]; !slices.Equal(child.Muscles, []string{"SHOULDERS"}) || !slices.Equal(child.SecondaryMuscles, []string{"LOWER_BACK", "HIPS"}) {
		t.Fatalf("child's pose muscles = %v, %v", child.Muscles, child.SecondaryMuscles)
	}

	dog := c.byID[dogID]
	if dog == nil || dog.fitCategory != 36 || dog.fitName != 21 || !slices.Equal(dog.Catalogs, []string{mobility, pilates, yoga}) {
		t.Fatalf("downward dog = %+v", dog)
	}

	if !slices.IsSortedFunc(c.all, func(a, b *Exercise) int { return strings.Compare(a.ID, b.ID) }) {
		t.Fatal("exercises are not sorted by id")
	}
}

func TestParseExercisesRejectsBadKnowledge(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, data, want string }{
		{name: "not JSON", data: `catalogs`, want: "invalid character"},
		{name: "no exercises", data: `{"catalogs":{}}`, want: "catalog is empty"},
		{name: "no FIT value", data: `{"catalogs":{"yoga":{"POSE":["FLYING_DOG"]}}}`, want: "no FIT value for POSE/FLYING_DOG"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := parseExercises([]byte(tt.data))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseExercises() = %+v, %v; want an error containing %q", c, err, tt.want)
			}
		})
	}
}

func TestFindExercises(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, catalog, muscle, query string
		want                         []string
	}{
		{name: "words in any order, id or title", catalog: yoga, query: "dog downward", want: []string{dogID, "POSE/ONE_LEGGED_DOWNWARD_FACING_POSE_OPEN_HIP_BENT_KNEE"}},
		{name: "catalog case", catalog: " Mobility ", query: "neck tilts", want: []string{"WARM_UP/NECK_TILTS"}},
		{name: "all catalogs", query: "clams", want: []string{"HIP_RAISE/CLAMS"}},
		{name: "catalog excludes", catalog: yoga, query: "neck tilts", want: []string{}},
		{name: "id spelling", query: "pose/thread_the_needle", want: []string{"POSE/THREAD_THE_NEEDLE"}},
		{name: "title words and apostrophe", catalog: yoga, query: "child's pose", want: []string{"POSE/CHILDS"}},
		{name: "short words are whole words", query: "v up", want: []string{"SIT_UP/BENT_KNEE_V_UP", "SIT_UP/MEDICINE_BALL_ALTERNATING_V_UP", "SIT_UP/MEDICINE_BALL_V_UP", "SIT_UP/V_UP", "SIT_UP/WEIGHTED_BENT_KNEE_V_UP", "SIT_UP/WEIGHTED_V_UP"}},
		{name: "repeated number", catalog: mobility, query: "90/90 stretch", want: []string{"WARM_UP/STRETCH_90_90"}},
		{name: "part of a word", catalog: yoga, query: "hamstr stretch", want: []string{"MOVE/HAMSTRING_STRETCH"}},
		{name: "no letter or digit", query: " ' / ", want: []string{}},
		{name: "primary muscle", catalog: yoga, muscle: " Lower  back ", query: "cat", want: []string{"CORE/CAT_COW", "POSE/CAT"}},
		{name: "muscle with a hyphen", catalog: yoga, muscle: "lower-back", query: "cat cow", want: []string{"CORE/CAT_COW"}},
		{name: "secondary muscle does not count", catalog: yoga, muscle: "hips", query: "childs", want: []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			found, err := (FindExercisesAction{}).Run(ExerciseQuery{Catalog: tt.catalog, Muscle: tt.muscle, Words: tt.query})
			if err != nil {
				t.Fatal(err)
			}

			ids := []string{}
			for _, e := range found {
				ids = append(ids, e.ID)
			}

			if !slices.Equal(ids, tt.want) {
				t.Fatalf("exercises(%q, %q, %q) = %v, want %v", tt.catalog, tt.muscle, tt.query, ids, tt.want)
			}
		})
	}
}

func TestFindExercisesListsCatalogs(t *testing.T) {
	t.Parallel()

	all, err := (FindExercisesAction{}).Run(ExerciseQuery{})
	if err != nil {
		t.Fatal(err)
	}

	yoga, err := (FindExercisesAction{}).Run(ExerciseQuery{Catalog: yoga})
	if err != nil {
		t.Fatal(err)
	}

	if len(yoga) < 150 || len(yoga) >= len(all) {
		t.Fatalf("yoga=%d all=%d", len(yoga), len(all))
	}

	if _, err := (FindExercisesAction{}).Run(ExerciseQuery{Catalog: sportRunning}); err == nil || !strings.Contains(err.Error(), "mobility, pilates, strength, yoga") {
		t.Fatalf("unknown catalog error = %v", err)
	}

	for _, muscle := range []string{"wings", "_", " "} {
		if _, err := (FindExercisesAction{}).Run(ExerciseQuery{Muscle: muscle}); err == nil || !strings.Contains(err.Error(), "unknown muscle") || !strings.Contains(err.Error(), "hips, lats, lower back, obliques") {
			t.Fatalf("muscle %q: error = %v", muscle, err)
		}
	}
}

func TestFindExercisesReturnsCopies(t *testing.T) {
	t.Parallel()

	found, err := (FindExercisesAction{}).Run(ExerciseQuery{Words: "thread needle"})
	if err != nil || len(found) != 1 {
		t.Fatalf("found=%v error=%v", found, err)
	}

	found[0].Catalogs[0], found[0].Muscles[0] = "changed", "changed"

	again, err := (FindExercisesAction{}).Run(ExerciseQuery{Words: "thread needle"})
	if err != nil || again[0].Catalogs[0] != mobility || again[0].Muscles[0] == "changed" {
		t.Fatalf("catalog or muscles changed through a result: %v, %v", again, err)
	}
}

func TestResolveExercise(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, ref, want string }{
		{name: "id", ref: dogID, want: dogID},
		{name: "words", ref: " pose / downward-facing dog ", want: dogID},
		{name: "apostrophe", ref: "pose/child's", want: "POSE/CHILDS"},
		{name: "name that starts with a digit", ref: "plank/45 degree plank", want: "PLANK/_45_DEGREE_PLANK"},
		{name: "two numbers", ref: "warm up/stretch 90 90", want: "WARM_UP/STRETCH_90_90"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			e, err := resolveExercise(tt.ref)
			if err != nil || e.ID != tt.want {
				t.Fatalf("resolveExercise(%q) = %v, %v; want %s", tt.ref, e, err, tt.want)
			}
		})
	}
}

func TestResolveExerciseExplainsFailures(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, ref, want string }{
		{name: "name in two categories", ref: "arm circles", want: `needs its category, as CATEGORY/NAME; did you mean: LATERAL_RAISE/ARM_CIRCLES (Arm Circles), WARM_UP/ARM_CIRCLES (Arm Circles)`},
		{name: "name unique only with equipment", ref: "deadlift", want: `needs its category, as CATEGORY/NAME; did you mean: BANDED_EXERCISES/DEADLIFT (Banded Deadlift), `},
		{name: "title words", ref: "child's pose", want: "did you mean: POSE/CHILDS (Child’s Pose)"},
		{name: "unknown name", ref: "POSE/FLYING_DOG", want: `unknown exercise "POSE/FLYING_DOG"; similar: POSE/DOWNWARD_FACING_DOG (Downward Facing Dog Pose), `},
		{name: "no similar id", ref: "zzz", want: `exercise "zzz" needs its category, as CATEGORY/NAME`},
		{name: "empty", ref: " ", want: `unknown exercise " "`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			e, err := resolveExercise(tt.ref)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("resolveExercise(%q) = %v, %v; want an error containing %q", tt.ref, e, err, tt.want)
			}
		})
	}
}

func TestAnyStepLooksInsideGroups(t *testing.T) {
	t.Parallel()

	inGroup := []StepSpec{{Lap: true}, {Repeat: 2, Steps: []StepSpec{{Lap: true}, {Exercise: "POSE/CAT", Lap: true}}}}
	if !anyStep(inGroup, StepSpec.namesExercise) || anyStep(sampleSpec().Steps, StepSpec.namesExercise) {
		t.Fatal("anyStep misread the steps")
	}
}
