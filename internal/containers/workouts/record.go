package workouts

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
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
	ListUpdated string  `json:"updateDate"` // the same in the list of workouts
	PoolLength  float64 `json:"poolLength"`
	SubSport    string  `json:"subSportType"` // GENERIC for none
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
	SkipRest   bool      `json:"skipLastRestStep"`
	Smart      bool      `json:"smartRepeat"`
	SecondLow  float64   `json:"secondaryTargetValueOne"`
	SecondHigh float64   `json:"secondaryTargetValueTwo"`
	SecondZone int       `json:"secondaryZoneNumber"`
	Compare    string    `json:"endConditionCompare"`
	SecondUnit struct {
		Key string `json:"unitKey"`
	} `json:"secondaryTargetValueUnit"`
	Unit struct {
		Key string `json:"unitKey"`
	} `json:"targetValueUnit"` // null in the unit of the target, or percent
	Type struct {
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
	Drill struct {
		Key string `json:"drillTypeKey"`
	} `json:"drillType"`
	Equipment struct {
		Key string `json:"equipmentTypeKey"`
	} `json:"equipmentType"`
}

func readWorkout(ctx context.Context, client Account, id int64) (*rawWorkout, error) {
	var raw rawWorkout

	err := client.GetJSON(ctx, fmt.Sprintf("/workout-service/workout/%d", id), &raw)
	if refusal.KindOf(err) == refusal.Missing || err == nil && raw.ID == 0 {
		return nil, refusal.Missingf("no workout %d in Garmin Connect", id)
	}

	if err != nil {
		return nil, fmt.Errorf("read workout %d from Garmin Connect: %w", id, err)
	}

	return &raw, nil
}

func (r *rawWorkout) summary() *CloudWorkout {
	return &CloudWorkout{ID: r.ID, Name: r.Name, Sport: specSport(r.Sport.Key), EstimatedSec: int(math.Round(r.Duration)), Updated: gc.Day(cmp.Or(r.Updated, r.ListUpdated))}
}

func (r *rawWorkout) record() *WorkoutRecord {
	out := &WorkoutRecord{
		ID: r.ID, EstimatedSec: int(math.Round(r.Duration)), Provider: r.Provider, Updated: gc.Day(r.Updated),
		Name: r.Name, Sport: specSport(r.Sport.Key), Description: r.Description, Steps: []StepSpec{},
	}

	if r.PoolLength > 0 {
		out.PoolLength = plain(r.PoolLength) + "m"
		if r.PoolUnit.Key == connectYard["unitKey"] {
			out.PoolLength = plain(r.PoolLength) + "yd"
		}
	}

	if r.SubSport != "" && r.SubSport != "GENERIC" {
		out.LeftOut = append(out.LeftOut, "sub-sport "+r.SubSport)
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
		if r.Iterations > 0 || len(r.Steps) > 0 {
			out = append(out, w.group(r))
			continue
		}

		// A spec has no line breaks in a note; Connect's own editor writes them.
		st := StepSpec{Type: r.Type.Key, Name: strings.Join(strings.Fields(r.Note), " "), WeightKg: max(r.WeightG, 0) / 1000}

		if r.Category != "" && r.Exercise != "" {
			st.Exercise = r.Category + "/" + r.Exercise
		}

		swimRest := w.Sport == sportSwimming && r.Type.Key == stepRest
		if w.Sport == sportSwimming && !swimRest {
			r.swim(&st)
		}

		left := []struct{ what, value string }{
			{"end", r.end(&st, swimRest)},
			{"target", r.target(&st, w.Sport)},
			{"secondary target", strings.TrimSpace(targetText(r.SecondaryTarget.Key, r.SecondZone, r.SecondLow, r.SecondHigh) + " " + r.SecondUnit.Key)},
			{"stroke", r.Stroke.Key},
			{wordDrill, r.Drill.Key},
			{"equipment", r.Equipment.Key},
		}
		if st.Exercise == "" {
			left = append(left, struct{ what, value string }{"exercise category", r.Category})
		}

		for _, l := range left {
			if l.value != "" {
				w.leave(r, l.what+" "+l.value)
			}
		}

		out = append(out, st)
	}

	return out
}

// group converts a repeat group. One that repeats until a time or a button,
// not a number of times, comes back as a single round.
func (w *WorkoutRecord) group(r rawStep) StepSpec {
	if r.Iterations == 0 {
		w.leave(r, fmt.Sprintf("repeats until %s %s", r.End.Key, plain(r.EndValue)))
	}

	if r.SkipRest {
		w.leave(r, "skips the last rest")
	}

	if r.Smart {
		w.leave(r, "smart repeat")
	}

	if note := strings.Join(strings.Fields(r.Note), " "); note != "" {
		w.leave(r, "note "+strconv.Quote(note))
	}

	return StepSpec{Repeat: max(r.Iterations, 1), Steps: w.steps(r.Steps)}
}

func (w *WorkoutRecord) leave(r rawStep, what string) {
	w.LeftOut = append(w.LeftOut, fmt.Sprintf("step %d: %s", r.Order, what))
}

const (
	connectNoTarget  = "no.target"
	connectHeartRate = "heart.rate.zone"
	connectPace      = "pace.zone"
)

// targetText names a target in Connect's words.
func targetText(key string, zone int, low, high float64) string {
	switch {
	case key == "" || key == connectNoTarget:
		return ""
	case zone > 0:
		return fmt.Sprintf("%s %d", key, zone)
	case low == 0 && high == 0:
		return key
	}

	return key + " " + span(low, high)
}

// swim moves what a swim step has into the spec and clears it here: the
// stroke, the drill, the equipment, and a pace, which Connect's own editor keeps
// as the second target of a step without a first one.
func (r *rawStep) swim(st *StepSpec) {
	for _, part := range []struct {
		key, word *string
		codes     []swimCode
	}{{&r.Stroke.Key, &st.Stroke, swimStrokes}, {&r.Drill.Key, &st.Drill, swimDrills}, {&r.Equipment.Key, &st.Equipment, swimEquipment}} {
		if c, ok := findSwimCode(part.codes, *part.key); ok {
			*part.word, *part.key = c.name, ""
		}
	}

	if r.SecondaryTarget.Key == connectPace && r.SecondUnit.Key == "" && (r.Target.Key == "" || r.Target.Key == connectNoTarget) {
		r.Target.Key, r.Zone, r.Low, r.High = r.SecondaryTarget.Key, r.SecondZone, r.SecondLow, r.SecondHigh
		r.SecondaryTarget.Key, r.SecondZone, r.SecondLow, r.SecondHigh = "", 0, 0, 0
	}
}

// end sets how the step ends, or returns an end condition a spec does not have.
func (r *rawStep) end(st *StepSpec, swimRest bool) string {
	kind, ok := findEnd(r.End.Key)

	switch {
	case r.End.Key == "":
		return ""
	case r.End.Key == "fixed.rest": // a rest the lap button cannot end
		st.Duration = clock(r.EndValue)
		return r.End.Key
	case !ok || r.End.Key == endSendOff && !swimRest:
		return strings.TrimSpace(r.End.Key+" "+r.Compare) + " " + plain(r.EndValue)
	}

	kind.write(st, r.EndValue)

	return ""
}

// target sets the step's target, or returns one a spec does not have. Connect
// keeps speeds and paces in metres per second.
func (r *rawStep) target(st *StepSpec, sport string) string {
	low, high := min(r.Low, r.High), max(r.Low, r.High)

	switch {
	case r.Unit.Key != "": // a percentage of the athlete's own value
		return targetText(r.Target.Key, r.Zone, low, high) + " " + r.Unit.Key
	case r.Target.Key == connectHeartRate && r.Zone > 0:
		st.Target = fmt.Sprintf("hr zone %d", r.Zone)
	case r.Target.Key == connectNoTarget || high <= 0 || low < 0 || low == 0 && r.Target.Key == connectPace: // no pace for standing still
		return targetText(r.Target.Key, r.Zone, low, high)
	case r.Target.Key == connectHeartRate:
		st.Target = "hr " + span(low, high)
	case r.Target.Key == "power.zone":
		st.Target = "power " + span(low, high)
	case r.Target.Key == targetCadence:
		st.Target = "cadence " + span(low, high)
	case r.Target.Key == "speed.zone":
		st.Target = "speed " + span(math.Round(low*360)/100, math.Round(high*360)/100)
	case r.Target.Key == connectPace:
		per := paceKm
		if sport == sportSwimming {
			per = pace100m
		}

		st.Target = "pace " + clock(math.Round(per/high)) + "-" + clock(math.Round(per/low))
	default:
		return targetText(r.Target.Key, r.Zone, low, high)
	}

	return ""
}

// specSport turns Connect's sport key into the one a spec uses; a sport a
// spec does not have keeps Connect's name.
func specSport(key string) string {
	if s, ok := find(sportKinds, func(s sportKind) bool { return s.connectID != 0 && s.connectKey == key }); ok {
		return s.name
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
