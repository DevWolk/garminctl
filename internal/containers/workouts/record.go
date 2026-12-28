package workouts

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"
)

// WorkoutRecord is a Garmin Connect workout in the words of WorkoutSpec, so
// its steps can be edited and sent back. Connect's own record repeats ids,
// units and empty fields for every step.
type WorkoutRecord struct {
	ID int64 `json:"id"`
	WorkoutSpec
	EstimatedSec int    `json:"estimatedSec,omitempty"`
	Provider     string `json:"provider,omitempty"` // who made a library workout
	Updated      string `json:"updated,omitempty"`  // YYYY-MM-DD
	// LeftOut names what Connect stores and a spec cannot say; an update
	// from this record would drop it.
	LeftOut []string `json:"leftOut,omitempty"`
}

type rawWorkout struct {
	ID          int64   `json:"workoutId"`
	Name        string  `json:"workoutName"`
	Description string  `json:"description"`
	Duration    float64 `json:"estimatedDurationInSecs"`
	Provider    string  `json:"workoutProvider"`
	Updated     string  `json:"updatedDate"`
	PoolLength  float64 `json:"poolLength"`
	Sport       struct {
		Key string `json:"sportTypeKey"`
	} `json:"sportType"`
	PoolUnit struct {
		Key string `json:"unitKey"`
	} `json:"poolLengthUnit"`
	Segments []struct {
		Steps []rawStep `json:"workoutSteps"`
	} `json:"workoutSegments"`
}

type rawStep struct {
	Order      int       `json:"stepOrder"`
	Note       string    `json:"description"`
	Iterations int       `json:"numberOfIterations"`
	Steps      []rawStep `json:"workoutSteps"`
	EndValue   float64   `json:"endConditionValue"`
	Category   string    `json:"category"`
	Exercise   string    `json:"exerciseName"`
	WeightG    float64   `json:"weightValue"` // -1 for none
	Low        float64   `json:"targetValueOne"`
	High       float64   `json:"targetValueTwo"`
	Zone       int       `json:"zoneNumber"`
	Type       struct {
		Key string `json:"stepTypeKey"`
	} `json:"stepType"`
	End struct {
		Key string `json:"conditionTypeKey"`
	} `json:"endCondition"`
	Target struct {
		Key string `json:"workoutTargetTypeKey"`
	} `json:"targetType"`
	SecondaryTarget struct {
		Key string `json:"workoutTargetTypeKey"`
	} `json:"secondaryTargetType"`
	Stroke struct {
		Key string `json:"strokeTypeKey"`
	} `json:"strokeType"`
	Equipment struct {
		Key string `json:"equipmentTypeKey"`
	} `json:"equipmentType"`
}

func readWorkout(ctx context.Context, client Account, id int64) (*rawWorkout, error) {
	var raw rawWorkout
	if err := client.GetJSON(ctx, fmt.Sprintf("/workout-service/workout/%d", id), &raw); err != nil {
		return nil, fmt.Errorf("read workout %d from Garmin Connect: %w", id, err)
	}

	if raw.ID == 0 {
		return nil, fmt.Errorf("no workout %d in Garmin Connect", id)
	}

	return &raw, nil
}

func (r *rawWorkout) record() *WorkoutRecord {
	out := &WorkoutRecord{
		ID: r.ID, EstimatedSec: int(math.Round(r.Duration)), Provider: r.Provider, Updated: day(r.Updated),
		WorkoutSpec: WorkoutSpec{Name: r.Name, Sport: specSport(r.Sport.Key), Description: r.Description, Steps: []StepSpec{}},
	}

	if r.PoolLength > 0 {
		out.PoolLength = plain(r.PoolLength) + "m"
		if r.PoolUnit.Key == connectYard["unitKey"] {
			out.PoolLength = plain(r.PoolLength) + "yd"
		}
	}

	if len(r.Segments) > 1 {
		out.LeftOut = append(out.LeftOut, fmt.Sprintf("the workout has %d segments; their steps are joined here", len(r.Segments)))
	}

	for _, s := range r.Segments {
		out.Steps = append(out.Steps, out.steps(s.Steps)...)
	}

	return out
}

// steps converts Connect's steps and notes what a spec cannot say.
func (w *WorkoutRecord) steps(raw []rawStep) []StepSpec {
	out := make([]StepSpec, 0, len(raw))

	for _, r := range raw {
		if r.Iterations > 0 {
			out = append(out, StepSpec{Repeat: r.Iterations, Steps: w.steps(r.Steps)})
			continue
		}

		st := StepSpec{Type: r.Type.Key, Name: r.Note, WeightKg: max(r.WeightG, 0) / 1000}

		if r.Category != "" && r.Exercise != "" {
			st.Exercise = r.Category + "/" + r.Exercise
		}

		left := []struct{ what, value string }{
			{"end", r.end(&st)}, {"target", r.target(&st, w.Sport)}, {"secondary target", r.SecondaryTarget.Key},
			{"stroke", r.Stroke.Key}, {"equipment", r.Equipment.Key},
		}
		if st.Exercise == "" {
			left = append(left, struct{ what, value string }{"exercise category", r.Category})
		}

		for _, l := range left {
			if l.value != "" && l.value != connectNoTarget {
				w.LeftOut = append(w.LeftOut, fmt.Sprintf("step %d: %s %s", r.Order, l.what, l.value))
			}
		}

		out = append(out, st)
	}

	return out
}

const connectNoTarget = "no.target"

// end sets how the step ends, or returns an end condition a spec does not have.
func (r *rawStep) end(st *StepSpec) string {
	switch r.End.Key {
	case "time":
		st.Duration = clock(r.EndValue)
	case "distance":
		st.Distance = plain(r.EndValue) + "m"
	case "calories":
		st.Calories = int(r.EndValue)
	case "reps":
		st.Reps = int(r.EndValue)
	case "lap.button":
		st.Lap = true
	default:
		return r.End.Key + " " + plain(r.EndValue)
	}

	return ""
}

// target sets the step's target, or returns one a spec does not have. Connect
// keeps speeds and paces in metres per second.
func (r *rawStep) target(st *StepSpec, sport string) string {
	low, high := min(r.Low, r.High), max(r.Low, r.High)

	switch {
	case r.Target.Key == "heart.rate.zone" && r.Zone > 0:
		st.Target = fmt.Sprintf("hr zone %d", r.Zone)
	case low <= 0:
		if r.Zone > 0 {
			return fmt.Sprintf("%s %d", r.Target.Key, r.Zone)
		}

		return r.Target.Key
	case r.Target.Key == "heart.rate.zone":
		st.Target = "hr " + span(low, high)
	case r.Target.Key == "power.zone":
		st.Target = "power " + span(low, high)
	case r.Target.Key == targetCadence:
		st.Target = "cadence " + span(low, high)
	case r.Target.Key == "speed.zone":
		st.Target = "speed " + span(math.Round(low*360)/100, math.Round(high*360)/100)
	case r.Target.Key == "pace.zone":
		per := paceKm
		if sport == sportSwimming {
			per = pace100m
		}

		st.Target = "pace " + clock(math.Round(per/high)) + "-" + clock(math.Round(per/low))
	default:
		return r.Target.Key + " " + span(low, high)
	}

	return ""
}

// specSport turns Connect's sport key into the one a spec uses; a sport a
// spec does not have keeps Connect's name.
func specSport(key string) string {
	for sport, ids := range sportIDs {
		if ids[1] == key {
			return sport
		}
	}

	return key
}

// clock writes seconds as parseDurationSec reads them: 1:30, 1:05:00, 37.5s.
func clock(sec float64) string {
	if sec != math.Trunc(sec) {
		return plain(sec) + "s"
	}

	d := time.Duration(sec) * time.Second
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(sec)%60

	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}

	return fmt.Sprintf("%d:%02d", m, s)
}

func plain(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func span(low, high float64) string { return plain(low) + "-" + plain(high) }
