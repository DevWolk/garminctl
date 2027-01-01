package workouts

import (
	"maps"
	"math"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// weightUnitKilogram is the unit Connect tags a step's weight with; the value
// itself is in grams.
var weightUnitKilogram = map[string]any{"unitId": 8, "unitKey": "kilogram", "factor": 1000.0}

// endCondition and targetType build the small enum objects of Connect's
// workout JSON.
func endCondition(id int, key string) map[string]any {
	return map[string]any{"conditionTypeId": id, "conditionTypeKey": key}
}

func targetType(id int, key string) map[string]any {
	return map[string]any{"workoutTargetTypeId": id, "workoutTargetTypeKey": key}
}

// connectSteps numbers the steps of a workout and estimates its duration
// while rendering Connect's JSON.
type connectSteps struct {
	sport        string
	order        int
	estimatedSec float64 // seconds
	began        float64 // est when the step before the current one began
}

func (b *connectSteps) convert(steps []step) []map[string]any {
	var out []map[string]any

	for _, st := range steps {
		b.order++

		if st.Repeat > 0 {
			out = append(out, b.repeat(st))
			continue
		}

		out = append(out, b.step(st))
	}

	return out
}

func (b *connectSteps) repeat(st step) map[string]any {
	ec := endCondition(7, "iterations")
	ec["displayable"] = false

	g := map[string]any{
		"type": "RepeatGroupDTO", "stepOrder": b.order, "stepType": map[string]any{"stepTypeId": 6, "stepTypeKey": "repeat"},
		"numberOfIterations": st.Repeat, "smartRepeat": false,
		"endCondition": ec, "endConditionValue": float64(st.Repeat),
	}

	before := b.estimatedSec
	g["workoutSteps"] = b.convert(st.steps)
	others := (b.estimatedSec - before) * float64(st.Repeat-1) // the rounds after the first
	b.estimatedSec += others
	b.began += others

	return g
}

func (b *connectSteps) step(st step) map[string]any {
	e := map[string]any{"type": "ExecutableStepDTO", "stepOrder": b.order, "stepType": map[string]any{"stepTypeId": st.kind.connectID, "stepTypeKey": st.kind.name}}
	if st.Name != "" {
		e["description"] = st.Name
	}

	if st.exercise != nil {
		e["category"], e["exerciseName"] = st.exercise.category, st.exercise.name
	}

	if st.WeightKg > 0 {
		e["weightValue"], e["weightUnit"] = st.WeightKg*1000, maps.Clone(weightUnitKilogram)
	}

	connectSwim(e, st)

	before := b.estimatedSec
	b.end(e, st)
	b.began = before

	connectTarget(e, st.target)

	return e
}

// end sets the step's end condition and adds its estimated seconds.
func (b *connectSteps) end(e map[string]any, st step) {
	e["endCondition"] = endCondition(st.end.connectID, st.end.connectKey)
	if st.end.connectKey != endLap {
		e["endConditionValue"] = st.end.value
	}

	switch st.end.connectKey {
	case "time":
		b.estimatedSec += st.end.value
	case "distance":
		b.estimatedSec += travelSeconds(st.end.value, b.sport, st.target)
	case "calories":
		b.estimatedSec += st.end.value * 6
	case "reps":
		b.estimatedSec += st.end.value * 3
	case endSendOff:
		b.estimatedSec = max(b.estimatedSec, b.began+st.end.value)
	case endLap:
		b.estimatedSec += 300
	}
}

// Speeds assumed for a distance step without a pace or speed target, in km/h.
// They feed only the estimated time that Garmin Connect shows for a workout.
const (
	usualSpeed    = 10.0
	usualCycling  = 25.0
	usualSwimming = 3.0 // 2:00 per 100 m
)

// travelSeconds estimates how long m metres take: at the middle of the step's
// pace or speed target, else at a usual speed of the sport.
func travelSeconds(m float64, sport string, t target) float64 {
	if (t.kind == targetPace || t.kind == targetSpeed) && t.hi > 0 {
		return m / ((t.low + t.hi) / 2)
	}

	kmh := usualSpeed

	switch sport {
	case sportCycling:
		kmh = usualCycling
	case sportSwimming:
		kmh = usualSwimming
	}

	return m * 3.6 / kmh
}

// connectTarget sets the step's target in Connect's form.
func connectTarget(e map[string]any, t target) {
	kind, ok := targetKinds[t.kind]

	switch {
	case !ok:
		e["targetType"] = targetType(1, connectNoTarget)
		return
	case t.zone > 0:
		e["zoneNumber"] = t.zone
	default:
		e["targetValueOne"], e["targetValueTwo"] = t.low, t.hi
	}

	e["targetType"] = targetType(kind.connectID, kind.connectKey)
}

// connectJSON renders the spec in Garmin Connect's workout format and estimates how
// long the workout takes.
func (w *WorkoutSpec) connectJSON() (doc map[string]any, seconds int, err error) {
	parsed, err := w.parse()
	if err != nil {
		return nil, 0, refusal.Invalidf("%w", err)
	}

	kind, _ := findSport(w.Sport)
	if kind.connectID == 0 {
		return nil, 0, refusal.Unsupportedf("Garmin Connect has no %s workouts; save it only to the watch (local), or use sport other", w.Sport)
	}

	sport := map[string]any{"sportTypeId": kind.connectID, "sportTypeKey": kind.connectKey}
	b := &connectSteps{sport: w.Sport}

	steps := b.convert(parsed)
	if math.IsNaN(b.estimatedSec) || b.estimatedSec < 0 || b.estimatedSec >= float64(math.MaxInt) {
		return nil, 0, refusal.Invalidf("estimated workout duration is outside the host integer range")
	}

	seconds = int(b.estimatedSec)

	doc = map[string]any{
		"workoutName": w.Name, "sportType": sport, "estimatedDurationInSecs": seconds,
		"workoutSegments": []map[string]any{{"segmentOrder": 1, "sportType": sport, "workoutSteps": steps}},
	}
	if w.Description != "" {
		doc["description"] = w.Description
	}

	if p, ok := w.pool(); ok {
		doc["poolLength"], doc["poolLengthUnit"] = p.length, maps.Clone(p.connectUnit)
	}

	return doc, seconds, nil
}
