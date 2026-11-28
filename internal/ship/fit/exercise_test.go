package fit

import "testing"

// pose is the yoga category of the table below.
const pose = "POSE"

func TestProfile_Exercise(t *testing.T) {
	t.Parallel()

	p := MustProfile()

	for _, tt := range []struct {
		name, category, exercise string
		cat, num                 uint16
		ok                       bool
	}{
		{name: "yoga pose", category: pose, exercise: "DOWNWARD_FACING_DOG", cat: 36, num: 21, ok: true},
		{name: "built-in workout pose", category: pose, exercise: "EASY_SEATED", cat: 36, num: 23, ok: true},
		{name: "Pilates move", category: "MOVE", exercise: "PRAYER_MUDRA", cat: 35, num: 35, ok: true},
		{name: "two-word category", category: "WARM_UP", exercise: "NECK_TILTS", cat: 31, num: 1, ok: true},
		{name: "leading digit", category: "PLANK", exercise: "_45_DEGREE_PLANK", cat: 19, num: 0, ok: true},
		{name: "leading digit after a two-word category", category: "CALF_RAISE", exercise: "_3_WAY_CALF_RAISE", cat: 1, num: 0, ok: true},
		{name: "trailing digit", category: "CORE", exercise: "ROWING_1", cat: 5, num: 63, ok: true},
		{name: "one-letter word", category: "CORE", exercise: "HANGING_L_SIT", cat: 5, num: 75, ok: true},
		{name: "two numbers in a row", category: "WARM_UP", exercise: "STRETCH_90_90", cat: 31, num: 34, ok: true},
		{name: "doubled underscores", category: pose, exercise: "__TREE", cat: 36, num: 78, ok: true},
		{name: "unknown exercise", category: pose, exercise: "FLYING_DOG"},
		{name: "unknown category", category: "LEVITATION", exercise: "CAT"},
		{name: "category without exercise names", category: "CARDIO_SENSORS", exercise: "CAT"},
		{name: "empty", category: "", exercise: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cat, num, ok := p.Exercise(tt.category, tt.exercise)
			if ok != tt.ok || cat != tt.cat || num != tt.num {
				t.Fatalf("Exercise(%q, %q) = %d, %d, %v; want %d, %d, %v", tt.category, tt.exercise, cat, num, ok, tt.cat, tt.num, tt.ok)
			}
		})
	}
}
