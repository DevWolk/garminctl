package workouts

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// A workout becomes a file that can be read and a request to Garmin Connect, or it is
// refused with what is wrong with it.
func FuzzWorkoutSpec(f *testing.F) {
	for _, spec := range []string{
		`{"name":"A name that is too long for the file","sport":"running","steps":[{"type":"warmup","name":"Easy","duration":"10:00","target":"hr 120-140"},{"repeat":4,"steps":[{"distance":"400m","target":"pace 4:30-4:45"},{"type":"rest","duration":"90s"}]}]}`,
		`{"name":"b","sport":"strength","steps":[{"reps":10,"weightKg":20.5,"exercise":"SQUAT"},{"type":"rest","lap":true}]}`,
		`{"name":"c","sport":"swimming","poolLength":"25m","steps":[{"distance":"100m","stroke":"freestyle","equipment":"fins"},{"type":"rest","sendOff":"2:00"}]}`,
		`{"name":"d","sport":"cycling","steps":[{"calories":100,"target":"power 200-250"}]}`,
	} {
		f.Add([]byte(spec))
	}

	now := time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

	f.Fuzz(func(t *testing.T, data []byte) {
		var spec WorkoutSpec
		if json.Unmarshal(data, &spec) != nil {
			return
		}

		doc, _, err := spec.connectJSON()
		if err == nil {
			_, err = json.Marshal(doc)
		}

		if err != nil && refusal.KindOf(err) == 0 {
			t.Fatalf("the workout cannot be sent: %v", err)
		}

		file, err := spec.fit(1, now)
		if err == nil {
			_, err = fit.Decode(file)
		}

		if err != nil && refusal.KindOf(err) == 0 {
			t.Fatalf("the workout cannot be written: %v", err)
		}
	})
}
