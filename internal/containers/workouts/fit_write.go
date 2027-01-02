package workouts

import (
	"math"
	"slices"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// flatStep is one workout_step message: an executable step, or a "repeat
// from step N" marker after the body of a repeat group.
type flatStep struct {
	step

	repeatTo int
	repeatN  int
}

// flattenSteps lays repeat groups out the way the FIT file wants them: the
// body of a group, then a marker that repeats from the body's first step. A
// nested group is flattened inside its parent's body.
func flattenSteps(in []step) []flatStep { return appendFlat(nil, in) }

func appendFlat(steps []flatStep, in []step) []flatStep {
	for _, st := range in {
		if st.Repeat > 0 {
			from := len(steps)
			steps = appendFlat(steps, st.steps)
			steps = append(steps, flatStep{repeatTo: from, repeatN: st.Repeat})

			continue
		}

		steps = append(steps, flatStep{step: st})
	}

	return steps
}

// fitName fits a label into a 16-byte FIT string field (15 bytes plus NUL),
// cutting on a character boundary.
func fitName(s string) string { return fit.CutString(s, 15) }

var (
	fitWorkoutDefs = []fit.FieldDef{{Num: 254, Size: 2, BaseType: fit.BaseUint16}, {Num: 4, Size: 1, BaseType: fit.BaseEnum}, {Num: 11, Size: 1, BaseType: fit.BaseEnum}, {Num: 6, Size: 2, BaseType: fit.BaseUint16}, {Num: 8, Size: 16, BaseType: fit.BaseString}}
	fitStepDefs    = []fit.FieldDef{{Num: 254, Size: 2, BaseType: fit.BaseUint16}, {Num: 0, Size: 16, BaseType: fit.BaseString}, {Num: 1, Size: 1, BaseType: fit.BaseEnum}, {Num: 2, Size: 4, BaseType: fit.BaseUint32}, {Num: 3, Size: 1, BaseType: fit.BaseEnum}, {Num: 4, Size: 4, BaseType: fit.BaseUint32}, {Num: 5, Size: 4, BaseType: fit.BaseUint32}, {Num: 6, Size: 4, BaseType: fit.BaseUint32}, {Num: 7, Size: 1, BaseType: fit.BaseEnum}}
)

// fitStepLayout returns the workout_step fields of one step, as Garmin
// Connect lays them out: the base layout, notes (8) sized to the step's name
// when it has one, exercise_category (10) and exercise_name (11) when the
// workout names exercises, and exercise_weight (12) and weight_display_unit
// (13) when it sets weights. A step without a name in a workout without
// exercises or weights keeps the base layout.
func fitStepLayout(name string, exercises, weights bool) []fit.FieldDef {
	defs := slices.Clone(fitStepDefs)
	if name != "" {
		defs = append(defs, fit.FieldDef{Num: 8, Size: noteSize(name), BaseType: fit.BaseString})
	}

	if exercises {
		defs = append(defs, fit.FieldDef{Num: 10, Size: 2, BaseType: fit.BaseUint16}, fit.FieldDef{Num: 11, Size: 2, BaseType: fit.BaseUint16})
	}

	if weights {
		defs = append(defs, fit.FieldDef{Num: 12, Size: 2, BaseType: fit.BaseUint16}, fit.FieldDef{Num: 13, Size: 1, BaseType: fit.BaseEnum})
	}

	return defs
}

// noteSize returns the size of a field that holds a validated step name with
// its closing NUL.
func noteSize(name string) uint8 {
	return uint8(len(fit.CutString(name, fit.MaxString)) + 1) //nolint:gosec // G115: at most fit.MaxString+1, which is 255
}

// writeStepNote appends the memo_glob message Garmin Connect writes after a
// step with notes: the same text, addressed to the step's notes field.
func writeStepNote(b *fit.Builder, index int, f flatStep) error {
	if f.repeatN > 0 || f.Name == "" {
		return nil
	}

	note := fit.CutString(f.Name, fit.MaxString)
	data := make([]any, 0, len(note))

	for _, c := range []byte(note) {
		data = append(data, int(c))
	}

	defs := []fit.FieldDef{{Num: 250, Size: 4, BaseType: fit.BaseUint32}, {Num: 1, Size: 2, BaseType: fit.BaseUint16}, {Num: 2, Size: 2, BaseType: fit.BaseUint16}, {Num: 3, Size: 1, BaseType: fit.BaseUint8}, {Num: 4, Size: noteSize(note), BaseType: fit.BaseUint8z}}

	return b.Write(fit.MesgMemoGlob, defs, map[uint8]any{250: 0, 1: fit.MesgWorkoutStep, 2: index, 3: 8, 4: data})
}

// fit renders the spec as a workout file the watch reads from NewFiles.
func (w *WorkoutSpec) fit(unitID uint64, now time.Time) ([]byte, error) {
	parsed, err := w.parse()
	if err != nil {
		return nil, refusal.Invalidf("%w", err)
	}

	b := fit.NewBuilder(fit.ProfileVersion, true)
	if err := b.Write(fit.MesgFileID, fit.FileIDDefs(fit.FileType, fit.FileManufacturer, fit.FileProduct, fit.FileCreated, fit.FileSerial), map[uint8]any{
		fit.FileType: fit.TypeWorkout, fit.FileManufacturer: fit.ManufacturerGarmin, fit.FileProduct: fit.ProductConnect,
		fit.FileCreated: fit.Timestamp(now), fit.FileSerial: fit.Serial(unitID),
	}); err != nil {
		return nil, err
	}

	steps := flattenSteps(parsed)
	sport, _ := findSport(w.Sport)

	defs, values := fitWorkoutDefs, map[uint8]any{254: 0, 4: sport.fit, 11: sport.fitSub, 6: len(steps), 8: fitName(w.Name)}

	p, swim := w.pool()
	if swim {
		// Garmin Connect writes a pool swim as lap swimming with the pool
		// length in hundredths of a metre, the unit it is shown in, and the
		// TCX capability.
		defs = append(slices.Clone(defs), fit.FieldDef{Num: 14, Size: 2, BaseType: fit.BaseUint16}, fit.FieldDef{Num: 15, Size: 1, BaseType: fit.BaseEnum}, fit.FieldDef{Num: 5, Size: 4, BaseType: fit.BaseUint32z})
		values[11], values[14], values[15], values[5] = fitLapSwimming, uint16(math.Round(p.meters*100)), p.fitUnit, uint32(fitCapabilitiesTCX)
	}

	if err := b.Write(fit.MesgWorkout, defs, values); err != nil {
		return nil, err
	}

	exercises, weights := anyStep(w.Steps, StepSpec.namesExercise), anyStep(w.Steps, StepSpec.weighted)

	swims := anyStep(w.Steps, StepSpec.swims)
	if swims && !swim {
		return nil, refusal.Invalidf("a swim needs poolLength for the watch to take strokes, drills, equipment and sendOff")
	}

	for i, f := range steps {
		layout, v := fitStepLayout(f.Name, exercises, weights), fitStepValues(i, f)
		if swim {
			layout = append(layout, fitSwimStepDefs...)
			if swims {
				layout = append(layout, fit.FieldDef{Num: fitEquipmentField, Size: 1, BaseType: fit.BaseEnum}, fit.FieldDef{Num: fitDrillField, Size: 1, BaseType: fit.BaseEnum})
			}

			swimStep(v, f)
		}

		if err := b.Write(fit.MesgWorkoutStep, layout, v); err != nil {
			return nil, err
		}

		if err := writeStepNote(b, i, f); err != nil {
			return nil, err
		}
	}

	if err := writeExerciseTitles(b, steps); err != nil {
		return nil, err
	}

	return b.Bytes(), nil
}

// writeExerciseTitles appends one exercise_title message per exercise the
// steps name, as Garmin Connect does; the watch titles the step with it. One
// definition sizes the title field to the longest title.
func writeExerciseTitles(b *fit.Builder, steps []flatStep) error {
	var titled []*Exercise

	size := 0

	for _, f := range steps {
		ex := f.exercise
		if ex == nil || ex.Title == "" || slices.Contains(titled, ex) {
			continue
		}

		titled = append(titled, ex)
		size = max(size, len(fit.CutString(ex.Title, fit.MaxString))+1)
	}

	defs := []fit.FieldDef{{Num: 254, Size: 2, BaseType: fit.BaseUint16}, {Num: 0, Size: 2, BaseType: fit.BaseUint16}, {Num: 1, Size: 2, BaseType: fit.BaseUint16}, {Num: 2, Size: uint8(size), BaseType: fit.BaseString}}

	for i, ex := range titled {
		if err := b.Write(fit.MesgExerciseTitle, defs, map[uint8]any{254: i, 0: ex.fitCategory, 1: ex.fitName, 2: fit.CutString(ex.Title, fit.MaxString)}); err != nil {
			return err
		}
	}

	return nil
}

// fitStepValues fills one workout_step message (see docs/formats.md for the
// duration, target and intensity codes).
func fitStepValues(i int, f flatStep) map[uint8]any {
	v := map[uint8]any{254: i}
	if f.repeatN > 0 {
		v[1], v[2], v[3], v[4], v[7] = 6, f.repeatTo, 2, f.repeatN, 0 // repeat_until_steps_cmplt, open target, count

		return v
	}

	// The watch shows a step's name from its notes, as in Garmin Connect's
	// files; wkt_step_name keeps the short form.
	if f.Name != "" {
		v[0] = fitName(f.Name)
		v[8] = fit.CutString(f.Name, fit.MaxString)
	}

	fitEnd(v, f.end)
	fitTarget(v, f.target)

	v[7] = f.kind.fit

	if ex := f.exercise; ex != nil {
		v[10], v[11] = ex.fitCategory, ex.fitName
	}

	if f.WeightKg > 0 {
		v[12], v[13] = uint16(math.Round(f.WeightKg*100)), 1 // hundredths of a kilogram, shown in kilograms
	}

	return v
}

func fitEnd(v map[uint8]any, end stepEnd) {
	v[1] = end.fit
	if end.connectKey != endLap {
		v[2] = uint32(end.value * end.fitScale)
	}
}

func fitTarget(v map[uint8]any, t target) {
	kind, ok := targetKinds[t.kind]

	switch {
	case !ok:
		v[3] = fitTargetOpen
	case t.zone > 0:
		v[3], v[4] = kind.fit, t.zone
	default:
		v[3], v[4], v[5], v[6] = kind.fit, 0, kind.fitValue(t.low), kind.fitValue(t.hi)
	}
}

// fitValue rounds a speed to the millimetre per second and cuts other values.
func (k targetKind) fitValue(v float64) uint32 {
	if k.fitScale != 1 {
		v = math.Round(v * k.fitScale)
	}

	return uint32(v + k.fitOffset)
}
