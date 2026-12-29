package workouts

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

// fitLapSwimming is the FIT sub_sport of a pool swim.
const fitLapSwimming = 17

// Pool lengths garminctl accepts, in the pool's own unit.
const (
	minPoolLength = 10
	maxPoolLength = 150
	yardMeters    = 0.9144
)

var rePool = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(m|meters?|metres?|yd|yards?)$`)

// poolLength is a parsed pool length.
type poolLength struct {
	length      float64 // in the pool's unit
	meters      float64
	fitUnit     int            // FIT display_measure: 0 metric, 1 statute
	connectUnit map[string]any // Connect's poolLengthUnit
}

var (
	connectMeter = map[string]any{"unitId": 1, "unitKey": "meter", "factor": 100.0}
	connectYard  = map[string]any{"unitId": 230, "unitKey": "yard", "factor": 91.44}
)

// parsePool reads "25m", "50 m" or "25yd".
func parsePool(s string) (poolLength, error) {
	m := rePool.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return poolLength{}, fmt.Errorf("pool length %q: use a number with m or yd, such as 25m or 25yd", s)
	}

	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v < minPoolLength || v > maxPoolLength {
		return poolLength{}, fmt.Errorf("pool length %q: it must be %d to %d", s, minPoolLength, maxPoolLength)
	}

	if strings.HasPrefix(m[2], "y") {
		return poolLength{length: v, meters: v * yardMeters, fitUnit: 1, connectUnit: connectYard}, nil
	}

	return poolLength{length: v, meters: v, fitUnit: 0, connectUnit: connectMeter}, nil
}

// validatePool checks the pool length; only a swim has one.
func (w *WorkoutSpec) validatePool() error {
	if strings.TrimSpace(w.PoolLength) == "" {
		return nil
	}

	if w.Sport != sportSwimming {
		return fmt.Errorf("a %s workout has no pool length", w.Sport)
	}

	_, err := parsePool(w.PoolLength)

	return err
}

// pool returns the validated pool length.
func (w *WorkoutSpec) pool() (poolLength, bool) {
	if strings.TrimSpace(w.PoolLength) == "" {
		return poolLength{}, false
	}

	p, err := parsePool(w.PoolLength)

	return p, err == nil
}

// swimPaces marks the pace targets of a swim as per 100 metres, unless a
// step names its unit.
func swimPaces(steps []StepSpec) {
	for i := range steps {
		st := &steps[i]
		swimPaces(st.Steps)

		t := strings.ToLower(strings.TrimSpace(st.Target))
		if strings.HasPrefix(t, targetPace) && !strings.HasSuffix(t, pace100mTag) && !strings.HasSuffix(t, "/km") {
			st.Target = strings.TrimSpace(st.Target) + " " + pace100mTag
		}
	}
}

// swimCode is a stroke, drill or piece of equipment in the words of a spec, of
// Garmin Connect (its /workout-service/workout/types) and of the FIT profile.
type swimCode struct {
	name       string
	connectID  int
	connectKey string
	fit        int
}

// wordDrill is a stroke, a kind of drill and a part of a step.
const wordDrill = "drill"

var (
	// The FIT profile has no value for any stroke; Garmin Connect writes 255. For
	// a step that names no stroke it writes 0, which is also freestyle.
	swimStrokes = []swimCode{
		{"any", 1, "any_stroke", 255},
		{"freestyle", 6, "free", 0},
		{"backstroke", 2, "backstroke", 1},
		{"breaststroke", 3, "breaststroke", 2},
		{"butterfly", 5, "fly", 3},
		{wordDrill, 4, wordDrill, 4},
		{"mixed", 8, "mixed", 5},
		{"medley", 7, "individual_medley", 6},
		{"medley by round", 9, "individual_medley_by_round", 7},
		{"reverse medley by round", 10, "reverse_individual_medley_by_round", 8},
	}
	// The FIT numbers of drills are not in the profile; they are what Garmin
	// Connect writes into fitDrillField.
	swimDrills = []swimCode{
		{"kick", 1, "kick", 0},
		{"pull", 2, "pull", 1},
		{wordDrill, 3, wordDrill, 2},
	}
	swimEquipment = []swimCode{
		{"fins", 1, "fins", 1},
		{"kickboard", 2, "kickboard", 2},
		{"paddles", 3, "paddles", 3},
		{"pull buoy", 4, "pull_buoy", 4},
		{"snorkel", 5, "snorkel", 5},
	}
)

// findSwimCode looks up a spec's or Garmin Connect's word; case, underscores
// and hyphens do not matter.
func findSwimCode(codes []swimCode, word string) (swimCode, bool) {
	spaces := strings.NewReplacer("_", " ", "-", " ")
	word = spaces.Replace(strings.ToLower(strings.TrimSpace(word)))

	i := slices.IndexFunc(codes, func(c swimCode) bool { return c.name == word || spaces.Replace(c.connectKey) == word })
	if i < 0 {
		return swimCode{}, false
	}

	return codes[i], true
}

// swims reports whether the step says something only a swim has.
func (st StepSpec) swims() bool {
	return st.Stroke != "" || st.Drill != "" || st.Equipment != "" || st.SendOff != ""
}

// anyStep reports whether a step, at any depth, is one that is looked for.
func anyStep(steps []StepSpec, is func(StepSpec) bool) bool {
	return slices.ContainsFunc(steps, func(st StepSpec) bool { return is(st) || anyStep(st.Steps, is) })
}

// validateSwim checks and normalises strokes, drills, equipment and send-offs.
func (w *WorkoutSpec) validateSwim(steps []StepSpec) error {
	for i := range steps {
		st := &steps[i]
		if err := w.validateSwim(st.Steps); err != nil {
			return err
		}

		switch {
		case !st.swims():
			continue
		case w.Sport != sportSwimming:
			return fmt.Errorf("a %s workout has no stroke, drill, equipment or sendOff", w.Sport)
		case st.Repeat > 0:
			return errors.New("a repeat group cannot have a stroke, drill, equipment or sendOff; set them on a step inside the group")
		case st.SendOff != "" && st.Type != stepRest:
			return fmt.Errorf("step %q: only a rest step has a sendOff", st.Type)
		case st.Type == stepRest && (st.Stroke != "" || st.Drill != "" || st.Equipment != ""):
			return errors.New("a rest step has no stroke, drill or equipment")
		}

		for _, part := range []struct {
			what  string
			word  *string
			codes []swimCode
		}{{"stroke", &st.Stroke, swimStrokes}, {wordDrill, &st.Drill, swimDrills}, {"equipment", &st.Equipment, swimEquipment}} {
			if *part.word == "" {
				continue
			}

			code, ok := findSwimCode(part.codes, *part.word)
			if !ok {
				return fmt.Errorf("unknown %s %q; use %s", part.what, *part.word, swimNames(part.codes))
			}

			*part.word = code.name
		}
	}

	return nil
}

func swimNames(codes []swimCode) string {
	names := make([]string, len(codes))
	for i, c := range codes {
		names[i] = c.name
	}

	return strings.Join(names, ", ")
}

// connectSwim adds the stroke, drill and equipment of a step in Connect's form.
func connectSwim(e map[string]any, st StepSpec) {
	for what, part := range map[string]struct {
		word  string
		codes []swimCode
	}{"stroke": {st.Stroke, swimStrokes}, wordDrill: {st.Drill, swimDrills}, "equipment": {st.Equipment, swimEquipment}} {
		if c, ok := findSwimCode(part.codes, part.word); ok {
			e[what+"Type"] = map[string]any{what + "TypeId": c.connectID, what + "TypeKey": c.connectKey}
		}
	}
}

// FIT codes Garmin Connect uses in a pool swim workout.
const (
	fitTargetSpeed      = 0
	fitTargetOpen       = 2
	fitTargetSwimStroke = 11
	fitIntensityActive  = 0
	fitIntensityRest    = 1
	fitCapabilitiesTCX  = 0x20
)

// fitSwimStepDefs are the secondary target fields Garmin Connect adds to every
// step of a pool swim.
var fitSwimStepDefs = []fit.FieldDef{{Num: 19, Size: 1, BaseType: fit.BaseEnum}, {Num: 20, Size: 4, BaseType: fit.BaseUint32}}

// Fields of a workout_step that only some steps of a pool swim have. Garmin does
// not document the drill.
const (
	fitEquipmentField = 9
	fitDrillField     = 30
)

// swimStep rewrites one step of a pool swim as Garmin Connect writes it. The
// stroke is the target where the step has no other one, and stands beside a pace
// in the target value; a heart rate leaves no room for it. The secondary target
// is always the stroke target with the value 0. An interval and a step of no
// special kind are active, a repeat has no intensity, a rest keeps an open target.
func swimStep(v map[uint8]any, f flatStep) {
	if f.repeatN > 0 {
		delete(v, 7)
		return
	}

	if v[7] == fitIntensityRest {
		v[19] = fitTargetOpen
		return
	}

	stroke, _ := findSwimCode(swimStrokes, f.st.Stroke)
	v[19], v[20] = fitTargetSwimStroke, 0

	switch v[3] {
	case fitTargetOpen:
		v[3], v[4] = fitTargetSwimStroke, stroke.fit
	case fitTargetSpeed:
		v[4] = stroke.fit
	}

	if equipment, ok := findSwimCode(swimEquipment, f.st.Equipment); ok {
		v[fitEquipmentField] = equipment.fit
	}

	if drill, ok := findSwimCode(swimDrills, f.st.Drill); ok {
		v[fitDrillField] = drill.fit
	}

	if v[7] == fitIntens[stepInterval] || v[7] == fitIntens[kindOther] {
		v[7] = fitIntensityActive
	}
}
