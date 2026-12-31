// Package workouts owns workout specifications, encoding and delivery scenarios.
package workouts

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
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
	Type      string     `json:"type,omitempty"`     // warmup, cooldown, interval, recovery, rest, other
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

// weightUnitKilogram is the unit Connect tags a step's weight with; the value
// itself is in grams.
var weightUnitKilogram = map[string]any{"unitId": 8, "unitKey": "kilogram", "factor": 1000.0}

var (
	// sportIDs are Connect's workout sport types. Connect has none for walking
	// or hiking; those workouts go to the watch as FIT only.
	sportIDs = map[string][2]any{sportRunning: {1, sportRunning}, sportCycling: {2, sportCycling}, kindOther: {3, kindOther}, sportSwimming: {4, sportSwimming}, "strength": {5, "strength_training"}, "cardio": {6, "cardio_training"}, sportYoga: {7, sportYoga}, sportPilates: {8, sportPilates}, sportHIIT: {9, sportHIIT}, sportMobility: {11, sportMobility}}
	stepIDs  = map[string][2]any{"warmup": {1, "warmup"}, "cooldown": {2, "cooldown"}, stepInterval: {3, stepInterval}, "recovery": {4, "recovery"}, stepRest: {5, stepRest}, kindOther: {7, kindOther}, "main": {8, "main"}}
	// fitSport holds the FIT sport and sub_sport of each sport; the gym sports
	// use the pairs Garmin Connect writes into its own workout files.
	fitSport = map[string][2]int{
		sportRunning: {1, 0}, sportCycling: {2, 0}, kindOther: {0, 0}, sportSwimming: {5, 0}, "walking": {11, 0}, "hiking": {17, 0},
		"strength": {10, 20}, "cardio": {10, 26}, sportYoga: {10, 43}, sportPilates: {4, 44}, sportHIIT: {62, 0}, sportMobility: {86, 0},
	}
	fitIntens = map[string]int{"warmup": 2, "cooldown": 3, stepInterval: 5, "recovery": 4, stepRest: 1, kindOther: 6, "main": 0}
	reRange   = regexp.MustCompile(`^(\S+)\s*[-–]\s*(\S+)$`)
	// Every other way to write hr at the start of a target.
	reHeartRate = regexp.MustCompile(`^(heart ?rate|heart|bpm)\b`)
	reDuration  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(h|min|m|sec|s)?`)
	reDistance  = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(km|k|m|mi|miles?|yd)?$`)
)

func parseDurationSec(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, errors.New("empty duration")
	}

	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		total := 0.0

		for _, p := range parts {
			v, err := strconv.ParseFloat(p, 64)
			if err != nil || v < 0 {
				return 0, fmt.Errorf("bad duration %q", s)
			}

			total = total*60 + v
		}

		return total, nil
	}

	return parseDurationUnits(s)
}

func parseDurationUnits(s string) (float64, error) {
	if strings.TrimSpace(reDuration.ReplaceAllString(s, "")) != "" {
		return 0, fmt.Errorf("bad duration %q", s)
	}

	total := 0.0
	matched := false
	bare := 60.0 // a number without a unit means minutes, after minutes seconds

	for _, m := range reDuration.FindAllStringSubmatch(s, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		switch m[2] {
		case "h":
			total += v * 3600
		case "m", "min":
			total += v * 60
			bare = 1
		case "s", "sec":
			total += v
			bare = 1
		default:
			total += v * bare
		}

		matched = true
	}

	if !matched {
		return 0, fmt.Errorf("bad duration %q", s)
	}

	return total, nil
}

func parseDistanceM(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	m := reDistance.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("bad distance %q", s)
	}

	v, _ := strconv.ParseFloat(m[1], 64)
	switch m[2] {
	case "km", "k":
		return v * 1000, nil
	case "mi", "mile", "miles":
		return v * 1609.344, nil
	case "yd":
		return v * 0.9144, nil
	}

	return v, nil
}

// target is a parsed target.
type target struct {
	kind    string  // none, hr, hrzone, pace, speed, cadence, power
	low, hi float64 // hr bpm, speed m/s, rpm, watts
	zone    int
}

func parsePaceSec(s string) (float64, error) {
	if strings.Contains(s, ":") {
		return parseDurationSec(s)
	}

	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}

	return v * 60, nil
}

// rangeTargets are the kinds of a target that take a range.
var rangeTargets = []string{targetHR, targetPace, targetSpeed, targetCadence, targetPower}

func parseTarget(spec string) (target, error) {
	s := strings.Join(strings.Fields(strings.ToLower(spec)), " ")
	if s == "" || s == targetNone || s == "no target" {
		return target{kind: targetNone}, nil
	}

	kind, rest, _ := strings.Cut(reHeartRate.ReplaceAllString(s, targetHR), " ")
	if isZoneTarget(kind, rest) {
		return parseZoneTarget(spec, rest)
	}

	rest, per := paceUnit(rest)

	m := reRange.FindStringSubmatch(rest)
	if m == nil {
		return target{}, fmt.Errorf("target %q needs a range like 140-160", spec)
	}

	if !slices.Contains(rangeTargets, kind) {
		return target{}, fmt.Errorf("unknown target %q (hr, hr zone, pace, speed, cadence, power)", spec)
	}

	t, err := rangeTarget(kind, m[1], m[2], spec, per)
	if err != nil {
		return target{}, err
	}

	if t.low > t.hi {
		t.low, t.hi = t.hi, t.low
	}

	return t, nil
}

// isZoneTarget recognises "zone 3" and "hr zone 3".
func isZoneTarget(kind, rest string) bool {
	return kind == "zone" || kind == targetHR && strings.HasPrefix(rest, "zone")
}

func parseZoneTarget(spec, rest string) (target, error) {
	z, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(rest, "zone")))
	if err != nil || z < 1 || z > 5 {
		return target{}, fmt.Errorf("bad heart-rate zone in %q", spec)
	}

	return target{kind: targetHRZone, zone: z}, nil
}

// Pace units: a pace is per kilometre, or per 100 metres with the /100m suffix.
const (
	paceKm      = 1000.0
	pace100m    = 100.0
	pace100mTag = "/100m"
)

// paceUnit strips a /km or /100m suffix from a range and returns the
// distance the pace is per.
func paceUnit(rest string) (string, float64) {
	for tag, per := range map[string]float64{pace100mTag: pace100m, "/km": paceKm} {
		if r, ok := strings.CutSuffix(rest, tag); ok {
			return strings.TrimSpace(r), per
		}
	}

	return rest, paceKm
}

// rangeTarget converts the two ends of a range into the target's unit; per
// is the distance in metres a pace is given for.
func rangeTarget(kind, lo, hi, spec string, per float64) (target, error) {
	t := target{kind: kind}

	switch kind {
	case targetPace:
		a, err1 := parsePaceSec(lo)

		b, err2 := parsePaceSec(hi)
		if err1 != nil || err2 != nil || !validPaceDuration(a) || !validPaceDuration(b) {
			return target{}, fmt.Errorf("bad pace in %q (use min:sec per km, or per 100 m for swimming)", spec)
		}

		t.low, t.hi = per/math.Max(a, b), per/math.Min(a, b) // m/s, slow..fast
	case targetSpeed:
		a, b, err := numericTargetRange(lo, hi)
		if err != nil {
			return target{}, err
		}

		t.low, t.hi = math.Min(a, b)/3.6, math.Max(a, b)/3.6
	default: // hr, cadence, power: plain numbers
		a, b, err := numericTargetRange(lo, hi)
		if err != nil {
			return target{}, err
		}

		t.low, t.hi = a, b
	}

	return t, nil
}

// Validate checks a spec and normalises sport/step names.
func (w *WorkoutSpec) Validate() error {
	if strings.TrimSpace(w.Name) == "" {
		return errors.New("workout needs a name")
	}

	w.Sport = strings.ToLower(strings.TrimSpace(w.Sport))
	if w.Sport == "" {
		w.Sport = sportRunning
	}

	if _, ok := fitSport[w.Sport]; !ok {
		return fmt.Errorf("unknown sport %q", w.Sport)
	}

	if len(w.Steps) == 0 {
		return errors.New("workout needs steps")
	}

	if err := w.validatePool(); err != nil {
		return err
	}

	if w.Sport == sportSwimming {
		swimPaces(w.Steps)
	}

	if err := validateSteps(w.Steps, 0); err != nil {
		return err
	}

	if err := w.validateSwim(w.Steps); err != nil {
		return err
	}

	if flattenSteps(w.Steps)[0].st.SendOff != "" {
		return errors.New("a workout cannot begin with a sendOff; it counts from the start of the step before it")
	}

	if hasExercises(w.Steps) && !slices.Contains(exerciseSports, w.Sport) {
		return fmt.Errorf("a %s workout cannot name exercises; use %s", w.Sport, strings.Join(exerciseSports, ", "))
	}

	if hasStrengthSets(w.Steps) && !slices.Contains(exerciseSports, w.Sport) {
		return fmt.Errorf("a %s workout cannot count reps or set weights; use %s", w.Sport, strings.Join(exerciseSports, ", "))
	}

	return validateFITStepCount(w.Steps)
}

// validateSteps checks a step list; repeat groups nest up to MaxRepeatDepth.
func validateSteps(steps []StepSpec, depth int) error {
	for i := range steps {
		st := &steps[i]
		if st.Repeat < 0 || uint64(st.Repeat) > math.MaxUint32 {
			return errors.New("repeat count must fit an unsigned 32-bit slot")
		}

		if st.Repeat > 0 {
			if err := validateGroup(st, depth); err != nil {
				return err
			}

			continue
		}

		if err := validateStep(st); err != nil {
			return err
		}
	}

	return nil
}

// validateGroup checks a repeat group at depth and the steps inside it.
func validateGroup(st *StepSpec, depth int) error {
	switch {
	case depth >= MaxRepeatDepth:
		return fmt.Errorf("repeat groups nest at most %d deep", MaxRepeatDepth)
	case len(st.Steps) == 0:
		return errors.New("a repeat group needs steps")
	case st.Exercise != "":
		return errors.New("a repeat group cannot name an exercise; name it on a step inside the group")
	case st.Reps != 0 || st.WeightKg != 0:
		return errors.New("a repeat group cannot have reps or a weight; set them on a step inside the group")
	}

	return validateSteps(st.Steps, depth+1)
}

// validateStep normalises one executable step and checks its parts parse.
func validateStep(st *StepSpec) error {
	st.Type = strings.ToLower(strings.TrimSpace(st.Type))
	if st.Type == "" {
		st.Type = stepInterval
	}

	if _, ok := stepIDs[st.Type]; !ok {
		return fmt.Errorf("unknown step type %q", st.Type)
	}

	st.Name = cleanStepName(st.Name)
	if len(st.Name) > fit.MaxString {
		return fmt.Errorf("step name %q is longer than %d bytes", fit.CutString(st.Name, 40)+"…", fit.MaxString)
	}

	if st.Exercise != "" {
		e, err := resolveExercise(st.Exercise)
		if err != nil {
			return err
		}

		st.Exercise = e.ID
	}

	if err := validateAmounts(st); err != nil {
		return err
	}

	n := 0

	for _, has := range []bool{st.Duration != "", st.Distance != "", st.Calories > 0, st.Reps > 0, st.Lap, st.SendOff != ""} {
		if has {
			n++
		}
	}

	switch {
	case n == 0:
		st.Lap = true
	case n > 1:
		return fmt.Errorf("step %q: give one of duration, distance, calories, reps, lap or sendOff", st.Type)
	}

	return validateStepNumbers(*st)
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
	sport string
	order int
	est   float64 // seconds
	began float64 // est when the step before the current one began
}

func (b *connectSteps) convert(steps []StepSpec) []map[string]any {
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

func (b *connectSteps) repeat(st StepSpec) map[string]any {
	ec := endCondition(7, "iterations")
	ec["displayable"] = false

	g := map[string]any{
		"type": "RepeatGroupDTO", "stepOrder": b.order, "stepType": map[string]any{"stepTypeId": 6, "stepTypeKey": "repeat"},
		"numberOfIterations": st.Repeat, "smartRepeat": false,
		"endCondition": ec, "endConditionValue": float64(st.Repeat),
	}

	before := b.est
	g["workoutSteps"] = b.convert(st.Steps)
	others := (b.est - before) * float64(st.Repeat-1) // the rounds after the first
	b.est += others
	b.began += others

	return g
}

func (b *connectSteps) step(st StepSpec) map[string]any {
	id := stepIDs[st.Type]

	e := map[string]any{"type": "ExecutableStepDTO", "stepOrder": b.order, "stepType": map[string]any{"stepTypeId": id[0], "stepTypeKey": id[1]}}
	if st.Name != "" {
		e["description"] = st.Name
	}

	// Connect keeps an exerciseName only when it is one of its own keys, so
	// Validate has already checked it against the catalog.
	if ex := stepExercise(st); ex != nil {
		e["category"], e["exerciseName"] = ex.category, ex.name
	}

	if st.WeightKg > 0 {
		e["weightValue"], e["weightUnit"] = st.WeightKg*1000, maps.Clone(weightUnitKilogram)
	}

	connectSwim(e, st)

	before := b.est
	b.end(e, st)
	b.began = before

	connectTarget(e, st.Target)

	return e
}

// end sets the step's end condition and adds its estimated seconds.
func (b *connectSteps) end(e map[string]any, st StepSpec) {
	switch {
	case st.Duration != "":
		sec, _ := parseDurationSec(st.Duration)
		e["endCondition"] = endCondition(2, "time")
		e["endConditionValue"] = sec
		b.est += sec
	case st.Distance != "":
		m, _ := parseDistanceM(st.Distance)
		e["endCondition"] = endCondition(3, "distance")
		e["endConditionValue"] = m
		b.est += travelSeconds(m, b.sport, st.Target)
	case st.Calories > 0:
		e["endCondition"] = endCondition(4, "calories")
		e["endConditionValue"] = float64(st.Calories)
		b.est += float64(st.Calories) * 6
	case st.SendOff != "":
		sec, _ := parseDurationSec(st.SendOff)
		e["endCondition"] = endCondition(9, "fixed.repetition")
		e["endConditionValue"] = sec
		b.est = max(b.est, b.began+sec)
	case st.Reps > 0:
		e["endCondition"] = endCondition(10, "reps")
		e["endConditionValue"] = float64(st.Reps)
		b.est += float64(st.Reps) * 3
	default:
		e["endCondition"] = endCondition(1, "lap.button")
		b.est += 300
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
func travelSeconds(m float64, sport, spec string) float64 {
	t, _ := parseTarget(spec)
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
func connectTarget(e map[string]any, spec string) {
	t, _ := parseTarget(spec)

	switch t.kind {
	case targetHR:
		e["targetType"] = targetType(4, "heart.rate.zone")
		e["targetValueOne"], e["targetValueTwo"] = t.low, t.hi
	case targetHRZone:
		e["targetType"] = targetType(4, "heart.rate.zone")
		e["zoneNumber"] = t.zone
	case targetPace:
		e["targetType"] = targetType(6, "pace.zone")
		e["targetValueOne"], e["targetValueTwo"] = t.low, t.hi
	case targetSpeed:
		e["targetType"] = targetType(5, "speed.zone")
		e["targetValueOne"], e["targetValueTwo"] = t.low, t.hi
	case targetCadence:
		e["targetType"] = targetType(3, "cadence")
		e["targetValueOne"], e["targetValueTwo"] = t.low, t.hi
	case targetPower:
		e["targetType"] = targetType(2, "power.zone")
		e["targetValueOne"], e["targetValueTwo"] = t.low, t.hi
	default:
		e["targetType"] = targetType(1, "no.target")
	}
}

// ConnectJSON renders the spec in Garmin Connect's workout format.
func (w *WorkoutSpec) ConnectJSON() (map[string]any, error) {
	if err := w.Validate(); err != nil {
		return nil, refusal.Invalidf("%w", err)
	}

	sp, ok := sportIDs[w.Sport]
	if !ok {
		return nil, refusal.Unsupportedf("no Garmin Connect workout type for %s; write it to the watch with local=true, or use sport other", w.Sport)
	}

	sport := map[string]any{"sportTypeId": sp[0], "sportTypeKey": sp[1]}
	b := &connectSteps{sport: w.Sport}

	steps := b.convert(w.Steps)
	if math.IsNaN(b.est) || b.est < 0 || b.est >= float64(math.MaxInt) {
		return nil, refusal.Invalidf("estimated workout duration is outside the host integer range")
	}

	doc := map[string]any{
		"workoutName": w.Name, "sportType": sport, "estimatedDurationInSecs": int(b.est),
		"workoutSegments": []map[string]any{{"segmentOrder": 1, "sportType": sport, "workoutSteps": steps}},
	}
	if w.Description != "" {
		doc["description"] = w.Description
	}

	if p, ok := w.pool(); ok {
		doc["poolLength"], doc["poolLengthUnit"] = p.length, maps.Clone(p.connectUnit)
	}

	return doc, nil
}

// flatStep is one workout_step message: an executable step, or a "repeat
// from step N" marker after the body of a repeat group.
type flatStep struct {
	st       StepSpec
	repeatTo int
	repeatN  int
}

// flattenSteps lays repeat groups out the way the FIT file wants them: the
// body of a group, then a marker that repeats from the body's first step. A
// nested group is flattened inside its parent's body.
func flattenSteps(in []StepSpec) []flatStep {
	return appendFlat(nil, in)
}

func appendFlat(steps []flatStep, in []StepSpec) []flatStep {
	for _, st := range in {
		if st.Repeat > 0 {
			from := len(steps)
			steps = appendFlat(steps, st.Steps)
			steps = append(steps, flatStep{repeatTo: from, repeatN: st.Repeat})

			continue
		}

		steps = append(steps, flatStep{st: st})
	}

	return steps
}

// fitName fits a label into a 16-byte FIT string field (15 bytes plus NUL),
// cutting on a character boundary.
func fitName(s string) string { return fit.CutString(s, 15) }

var (
	fitFileIDDefs  = []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseEnum}, {Num: 1, Size: 2, BaseType: fit.BaseUint16}, {Num: 2, Size: 2, BaseType: fit.BaseUint16}, {Num: 4, Size: 4, BaseType: fit.BaseUint32}, {Num: 3, Size: 4, BaseType: fit.BaseUint32z}}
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

// cleanStepName drops control characters, which would end the text early in
// a FIT string, and the spaces around the name.
func cleanStepName(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, name))
}

// writeStepNote appends the memo_glob message Garmin Connect writes after a
// step with notes: the same text, addressed to the step's notes field.
func writeStepNote(b *fit.Builder, index int, f flatStep) error {
	if f.repeatN > 0 || f.st.Name == "" {
		return nil
	}

	note := fit.CutString(f.st.Name, fit.MaxString)
	data := make([]any, 0, len(note))

	for _, c := range []byte(note) {
		data = append(data, int(c))
	}

	defs := []fit.FieldDef{{Num: 250, Size: 4, BaseType: fit.BaseUint32}, {Num: 1, Size: 2, BaseType: fit.BaseUint16}, {Num: 2, Size: 2, BaseType: fit.BaseUint16}, {Num: 3, Size: 1, BaseType: fit.BaseUint8}, {Num: 4, Size: noteSize(note), BaseType: fit.BaseUint8z}}

	return b.Write(145, defs, map[uint8]any{250: 0, 1: 27, 2: index, 3: 8, 4: data})
}

// FIT renders the spec as a workout file the watch reads from NewFiles.
func (w *WorkoutSpec) FIT(unitID uint64, now time.Time) ([]byte, error) {
	if err := w.Validate(); err != nil {
		return nil, refusal.Invalidf("%w", err)
	}

	b := fit.NewBuilder(21217, true)
	if err := b.Write(0, fitFileIDDefs, map[uint8]any{0: 5, 1: 1, 2: 65534, 4: fit.Timestamp(now), 3: fitSerial(unitID)}); err != nil {
		return nil, err
	}

	steps := flattenSteps(w.Steps)
	sport := fitSport[w.Sport]

	defs, values := fitWorkoutDefs, map[uint8]any{254: 0, 4: sport[0], 11: sport[1], 6: len(steps), 8: fitName(w.Name)}

	p, swim := w.pool()
	if swim {
		// Garmin Connect writes a pool swim as lap swimming with the pool
		// length in hundredths of a metre, the unit it is shown in, and the
		// TCX capability.
		defs = append(slices.Clone(defs), fit.FieldDef{Num: 14, Size: 2, BaseType: fit.BaseUint16}, fit.FieldDef{Num: 15, Size: 1, BaseType: fit.BaseEnum}, fit.FieldDef{Num: 5, Size: 4, BaseType: fit.BaseUint32z})
		values[11], values[14], values[15], values[5] = fitLapSwimming, uint16(math.Round(p.meters*100)), p.fitUnit, uint32(fitCapabilitiesTCX)
	}

	if err := b.Write(26, defs, values); err != nil {
		return nil, err
	}

	exercises, weights := hasExercises(w.Steps), hasWeights(w.Steps)

	swims := anyStep(w.Steps, StepSpec.swims)
	if swims && !swim {
		return nil, refusal.Invalidf("a swim needs poolLength for the watch to take strokes, drills, equipment and sendOff")
	}

	for i, f := range steps {
		name := ""
		if f.repeatN == 0 {
			name = f.st.Name
		}

		layout, v := fitStepLayout(name, exercises, weights), fitStepValues(i, f)
		if swim {
			layout = append(layout, fitSwimStepDefs...)
			if swims {
				layout = append(layout, fit.FieldDef{Num: fitEquipmentField, Size: 1, BaseType: fit.BaseEnum}, fit.FieldDef{Num: fitDrillField, Size: 1, BaseType: fit.BaseEnum})
			}

			swimStep(v, f)
		}

		if err := b.Write(27, layout, v); err != nil {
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
		ex := stepExercise(f.st)
		if f.repeatN > 0 || ex == nil || ex.Title == "" || slices.Contains(titled, ex) {
			continue
		}

		titled = append(titled, ex)
		size = max(size, len(fit.CutString(ex.Title, fit.MaxString))+1)
	}

	defs := []fit.FieldDef{{Num: 254, Size: 2, BaseType: fit.BaseUint16}, {Num: 0, Size: 2, BaseType: fit.BaseUint16}, {Num: 1, Size: 2, BaseType: fit.BaseUint16}, {Num: 2, Size: uint8(size), BaseType: fit.BaseString}}

	for i, ex := range titled {
		if err := b.Write(264, defs, map[uint8]any{254: i, 0: ex.fitCategory, 1: ex.fitName, 2: fit.CutString(ex.Title, fit.MaxString)}); err != nil {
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
	st := f.st
	if st.Name != "" {
		v[0] = fitName(st.Name)
		v[8] = fit.CutString(st.Name, fit.MaxString)
	}

	fitDuration(v, st)
	fitTarget(v, st.Target)

	v[7] = fitIntens[st.Type]

	if ex := stepExercise(st); ex != nil {
		v[10], v[11] = ex.fitCategory, ex.fitName
	}

	if st.WeightKg > 0 {
		v[12], v[13] = uint16(math.Round(st.WeightKg*100)), 1 // hundredths of a kilogram, shown in kilograms
	}

	return v
}

// hasWeights reports whether any step sets a weight.
func hasWeights(steps []StepSpec) bool {
	for _, st := range steps {
		if st.WeightKg > 0 || hasWeights(st.Steps) {
			return true
		}
	}

	return false
}

// hasStrengthSets reports whether any step counts reps or sets a weight.
func hasStrengthSets(steps []StepSpec) bool {
	for _, st := range steps {
		if st.Reps > 0 || st.WeightKg > 0 || hasStrengthSets(st.Steps) {
			return true
		}
	}

	return false
}

func fitDuration(v map[uint8]any, st StepSpec) {
	switch {
	case st.Duration != "":
		sec, _ := parseDurationSec(st.Duration)
		v[1], v[2] = 0, uint32(sec*1000)
	case st.Distance != "":
		m, _ := parseDistanceM(st.Distance)
		v[1], v[2] = 1, uint32(m*100)
	case st.Calories > 0:
		v[1], v[2] = 4, uint32(st.Calories) //nolint:gosec // Validate bounds calories to maxStepCalories
	case st.SendOff != "":
		sec, _ := parseDurationSec(st.SendOff)
		v[1], v[2] = 28, uint32(sec*1000)
	case st.Reps > 0:
		v[1], v[2] = 29, uint32(st.Reps) //nolint:gosec // Validate bounds reps to maxStepReps
	default:
		v[1] = 5 // open: lap button
	}
}

func fitTarget(v map[uint8]any, spec string) {
	t, _ := parseTarget(spec)

	switch t.kind {
	case targetHR:
		v[3], v[4], v[5], v[6] = 1, 0, uint32(t.low+100), uint32(t.hi+100)
	case targetHRZone:
		v[3], v[4] = 1, t.zone
	case targetPace, targetSpeed:
		v[3], v[4], v[5], v[6] = 0, 0, uint32(math.Round(t.low*1000)), uint32(math.Round(t.hi*1000))
	case targetCadence:
		v[3], v[4], v[5], v[6] = 3, 0, uint32(t.low), uint32(t.hi)
	case targetPower:
		v[3], v[4], v[5], v[6] = 4, 0, uint32(t.low+1000), uint32(t.hi+1000)
	default:
		v[3] = 2
	}
}
