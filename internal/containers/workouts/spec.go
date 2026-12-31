// Package workouts owns workout specifications, encoding and delivery scenarios.
package workouts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

// WorkoutSpec is the prompt-friendly description of a structured workout.
//
//	{"name":"4x400","sport":"running","steps":[
//	  {"type":"warmup","duration":"10:00"},
//	  {"repeat":4,"steps":[{"type":"interval","distance":"400m","target":"pace 4:30-4:45"},{"type":"recovery","duration":"1:30"}]},
//	  {"type":"cooldown","duration":"5:00"}]}
type WorkoutSpec struct {
	Name        string     `json:"name"`
	Sport       string     `json:"sport"` // running, cycling, swimming, walking, hiking, strength, cardio, hiit, yoga, pilates, mobility, other
	Description string     `json:"description,omitempty"`
	PoolLength  string     `json:"poolLength,omitempty"` // swimming only: "25m", "50m", "25yd"
	Steps       []StepSpec `json:"steps"`
}

// StepSpec is one step or a repeat group.
type StepSpec struct {
	Type      string     `json:"type,omitempty"`     // warmup, cooldown, interval, recovery, rest, main, other
	Name      string     `json:"name,omitempty"`     // a note the watch shows with the step, at most 254 bytes
	Duration  string     `json:"duration,omitempty"` // "10:00", "90s", "10m", "1h30"
	Distance  string     `json:"distance,omitempty"` // "400m", "2km", "1mi"
	Calories  int        `json:"calories,omitempty"`
	Reps      int        `json:"reps,omitempty"`      // end after this many repetitions; gym sports only
	Lap       bool       `json:"lap,omitempty"`       // end with the lap button
	WeightKg  float64    `json:"weightKg,omitempty"`  // the weight to lift, in kilograms; gym sports only
	Target    string     `json:"target,omitempty"`    // "hr 140-160", "hr zone 3", "pace 4:30-4:45" (min/km; min/100m for swimming), "speed 10-12" (km/h), "cadence 170-180", "power 200-250"
	SendOff   string     `json:"sendOff,omitempty"`   // swimming: ends a rest this long after the step before it began, "2:00"
	Stroke    string     `json:"stroke,omitempty"`    // swimming: a name from swimStrokes, "freestyle"
	Drill     string     `json:"drill,omitempty"`     // swimming: "kick", "pull" or "drill"
	Equipment string     `json:"equipment,omitempty"` // swimming: a name from swimEquipment, "fins"
	Exercise  string     `json:"exercise,omitempty"`  // CATEGORY/NAME from FindExercisesAction; the watch titles the step with it
	Repeat    int        `json:"repeat,omitempty"`    // >0: a repeat group of Steps; groups nest up to MaxRepeatDepth
	Steps     []StepSpec `json:"steps,omitempty"`
}

// UnmarshalJSON refuses a field that a spec does not have: a misspelled one would be
// lost without a word.
func (w *WorkoutSpec) UnmarshalJSON(data []byte) error {
	type spec WorkoutSpec

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	return dec.Decode((*spec)(w))
}

// Target kinds as parseTarget names them.
const (
	targetNone    = "none"
	targetHR      = "hr"
	targetHRZone  = "hrzone"
	targetPace    = "pace"
	targetSpeed   = "speed"
	targetCadence = "cadence"
	targetPower   = "power"
)

// Step types and sports that appear in several tables.
const (
	stepInterval  = "interval"
	stepRest      = "rest"
	sportRunning  = "running"
	sportCycling  = "cycling"
	sportSwimming = "swimming"
	sportHIIT     = "hiit"
	sportPilates  = "pilates"
	sportYoga     = "yoga"
	sportMobility = "mobility"
	kindOther     = "other" // both a sport and a step type
)

// exerciseSports are the sports whose steps may name an exercise: the ones
// Garmin Connect builds from its exercise lists.
var exerciseSports = []string{"strength", "cardio", sportHIIT, sportYoga, sportPilates, sportMobility}

// maxStepCalories bounds a calorie step so it fits the FIT uint32 slot with room to spare.
const maxStepCalories = 100000

// maxStepReps bounds a repetition step.
const maxStepReps = 10000

// maxWeightKg bounds a step's weight: FIT stores it in hundredths of a
// kilogram in a uint16.
const maxWeightKg = 650

// MaxRepeatDepth is how deep repeat groups may nest: a group inside a group
// inside a group.
const MaxRepeatDepth = 3

// step is a checked step with its texts read: what writes it cannot fail on them.
type step struct {
	StepSpec

	kind                     stepKind
	end                      stepEnd
	target                   target
	exercise                 *Exercise
	stroke, drill, equipment swimCode
	steps                    []step // of a repeat group
}

// parse checks the spec and returns the steps with their texts read. In the spec it
// leaves what it read: the words, times and distances as garminctl writes them.
func (w *WorkoutSpec) parse() ([]step, error) {
	if strings.TrimSpace(w.Name) == "" {
		return nil, errors.New("workout needs a name")
	}

	w.Sport = strings.ToLower(strings.TrimSpace(w.Sport))
	if w.Sport == "" {
		w.Sport = sportRunning
	}

	if _, ok := findSport(w.Sport); !ok {
		return nil, fmt.Errorf("unknown sport %q; use %s", w.Sport, wordsOf(sportKinds, func(s sportKind) string { return s.name }))
	}

	if len(w.Steps) == 0 {
		return nil, errors.New("workout needs steps")
	}

	if w.Sport != sportSwimming && anyStep(w.Steps, StepSpec.swims) {
		return nil, fmt.Errorf("a %s workout has no stroke, drill, equipment or sendOff", w.Sport)
	}

	if err := w.validatePool(); err != nil {
		return nil, err
	}

	steps, err := w.parseSteps(w.Steps, 0)
	if err != nil {
		return nil, err
	}

	flat, gym := flattenSteps(steps), slices.Contains(exerciseSports, w.Sport)

	switch {
	case flat[0].SendOff != "":
		return nil, errors.New("a workout cannot begin with a sendOff; it counts from the start of the step before it")
	case !gym && anyStep(w.Steps, StepSpec.namesExercise):
		return nil, fmt.Errorf("a %s workout cannot name exercises; use %s", w.Sport, strings.Join(exerciseSports, ", "))
	case !gym && anyStep(w.Steps, StepSpec.strengthSet):
		return nil, fmt.Errorf("a %s workout cannot count reps or set weights; use %s", w.Sport, strings.Join(exerciseSports, ", "))
	case len(flat) > math.MaxUint16: // the field that numbers the steps in FIT
		return nil, errors.New("workout has too many FIT steps")
	}

	return steps, nil
}

// parseSteps checks a step list; repeat groups nest up to MaxRepeatDepth.
func (w *WorkoutSpec) parseSteps(specs []StepSpec, depth int) ([]step, error) {
	out := make([]step, 0, len(specs))

	for i := range specs {
		st := &specs[i]

		switch {
		case st.Repeat < 0 || uint64(st.Repeat) > math.MaxUint32:
			return nil, errors.New("repeat count must fit an unsigned 32-bit slot")
		case st.Repeat == 0 && len(st.Steps) > 0:
			return nil, errors.New("a step with steps is a repeat group; give it repeat, 1 for once")
		}

		parse := w.parseStep
		if st.Repeat > 0 {
			parse = func(st *StepSpec) (step, error) { return w.parseGroup(st, depth) }
		}

		s, err := parse(st)
		if err != nil {
			return nil, err
		}

		out = append(out, s)
	}

	return out, nil
}

// parseGroup checks a repeat group at depth and the steps inside it.
func (w *WorkoutSpec) parseGroup(st *StepSpec, depth int) (step, error) {
	switch {
	case depth >= MaxRepeatDepth:
		return step{}, fmt.Errorf("repeat groups nest at most %d deep", MaxRepeatDepth)
	case len(st.Steps) == 0:
		return step{}, errors.New("a repeat group needs steps")
	case st.Exercise != "":
		return step{}, errors.New("a repeat group cannot name an exercise; name it on a step inside the group")
	case st.Reps != 0 || st.WeightKg != 0:
		return step{}, errors.New("a repeat group cannot have reps or a weight; set them on a step inside the group")
	case st.swims():
		return step{}, errors.New("a repeat group cannot have a stroke, drill, equipment or sendOff; set them on a step inside the group")
	}

	*st = StepSpec{Repeat: st.Repeat, Steps: st.Steps} // a group says nothing else

	steps, err := w.parseSteps(st.Steps, depth+1)

	return step{StepSpec: *st, steps: steps}, err
}

// parseStep checks one executable step.
func (w *WorkoutSpec) parseStep(st *StepSpec) (step, error) {
	var (
		s   step
		err error
		ok  bool
	)

	st.Type = strings.ToLower(strings.TrimSpace(st.Type))
	if st.Type == "" {
		st.Type = stepInterval
	}

	if s.kind, ok = findStepKind(st.Type); !ok {
		return s, fmt.Errorf("unknown step type %q; use %s", st.Type, wordsOf(stepKinds, func(k stepKind) string { return k.name }))
	}

	st.Name = cleanStepName(st.Name)
	if len(st.Name) > fit.MaxString {
		return s, fmt.Errorf("step name %q is longer than %d bytes", fit.CutString(st.Name, 40)+"…", fit.MaxString)
	}

	if st.Exercise != "" {
		if s.exercise, err = resolveExercise(st.Exercise); err != nil {
			return s, err
		}

		st.Exercise = s.exercise.ID
	}

	if err := validateAmounts(st); err != nil {
		return s, err
	}

	if s.end, err = parseEnd(*st); err != nil {
		return s, err
	}

	s.end.write(st, s.end.value)

	if w.Sport == sportSwimming {
		st.Target = swimPace(st.Target)
	}

	if s.target, err = parseTarget(st.Target); err != nil {
		return s, err
	}

	if err := s.target.validate(); err != nil {
		return s, err
	}

	if err := s.parseSwim(st); err != nil {
		return s, err
	}

	s.StepSpec = *st

	return s, nil
}

// validateAmounts checks a step's calories, reps and weight.
func validateAmounts(st *StepSpec) error {
	switch {
	case st.Calories < 0 || st.Calories > maxStepCalories:
		return fmt.Errorf("step %q: calories must be between 1 and %d", st.Type, maxStepCalories)
	case st.Reps < 0 || st.Reps > maxStepReps:
		return fmt.Errorf("step %q: reps must be between 1 and %d", st.Type, maxStepReps)
	case math.IsNaN(st.WeightKg) || st.WeightKg < 0 || st.WeightKg > maxWeightKg:
		return fmt.Errorf("step %q: weightKg must be between 0 and %d", st.Type, maxWeightKg)
	}

	return nil
}

func (st StepSpec) namesExercise() bool { return st.Exercise != "" }
func (st StepSpec) weighted() bool      { return st.WeightKg > 0 }
func (st StepSpec) strengthSet() bool   { return st.Reps > 0 || st.weighted() }

// cleanStepName puts a space for every control character, which would end the text
// early in a FIT string, and drops the spaces around the name.
func cleanStepName(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}

		return r
	}, name))
}
