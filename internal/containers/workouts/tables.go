package workouts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Each table has one row per thing a spec can say, in its words and in the
// numbers of Garmin Connect and of the FIT profile. What writes a workout and
// what reads one back use the same row; only a target is read back by its kind.

type sportKind struct {
	name       string
	connectID  int // 0: Connect has no such workout; it goes to the watch as FIT only
	connectKey string
	fit        int
	fitSub     int // the gym sports use the pairs Connect writes into its own files
}

var sportKinds = []sportKind{
	{sportRunning, 1, sportRunning, 1, 0},
	{sportCycling, 2, sportCycling, 2, 0},
	{kindOther, 3, kindOther, 0, 0},
	{sportSwimming, 4, sportSwimming, 5, 0},
	{"strength", 5, "strength_training", 10, 20},
	{"cardio", 6, "cardio_training", 10, 26},
	{sportYoga, 7, sportYoga, 10, 43},
	{sportPilates, 8, sportPilates, 4, 44},
	{sportHIIT, 9, sportHIIT, 62, 0},
	{sportMobility, 11, sportMobility, 86, 0},
	{"walking", 0, "", 11, 0},
	{"hiking", 0, "", 17, 0},
}

func findSport(name string) (sportKind, bool) {
	return find(sportKinds, func(s sportKind) bool { return s.name == name })
}

type stepKind struct {
	name      string // also Connect's key
	connectID int
	fit       int // intensity
}

var stepKinds = []stepKind{
	{"warmup", 1, 2}, {"cooldown", 2, 3}, {stepInterval, 3, 5}, {"recovery", 4, 4}, {stepRest, 5, 1}, {kindOther, 7, 6}, {"main", 8, 0},
}

func findStepKind(name string) (stepKind, bool) {
	return find(stepKinds, func(k stepKind) bool { return k.name == name })
}

// endKind is one way a step can end. Its value is in seconds, metres,
// kilocalories or repetitions.
type endKind struct {
	connectID  int
	connectKey string
	fit        int
	fitScale   float64
	fitUnit    string
	read       func(StepSpec) (value float64, given bool, err error)
	write      func(*StepSpec, float64)
}

const (
	endLap     = "lap.button"
	endSendOff = "fixed.repetition"
)

var endKinds = []endKind{
	{
		2, "time", 0, 1000, "duration milliseconds",
		func(st StepSpec) (float64, bool, error) { return readText(st.Duration, parseDurationSec) },
		func(st *StepSpec, v float64) { st.Duration = clock(v) },
	},
	{
		3, "distance", 1, 100, "distance centimetres",
		func(st StepSpec) (float64, bool, error) { return readText(st.Distance, parseDistanceM) },
		func(st *StepSpec, v float64) { st.Distance = plain(v) + "m" },
	},
	{
		4, "calories", 4, 1, "calories",
		func(st StepSpec) (float64, bool, error) { return float64(st.Calories), st.Calories > 0, nil },
		func(st *StepSpec, v float64) { st.Calories = int(v) },
	},
	{
		10, "reps", 29, 1, "reps",
		func(st StepSpec) (float64, bool, error) { return float64(st.Reps), st.Reps > 0, nil },
		func(st *StepSpec, v float64) { st.Reps = int(v) },
	},
	{
		9, endSendOff, 28, 1000, "duration milliseconds",
		func(st StepSpec) (float64, bool, error) { return readText(st.SendOff, parseDurationSec) },
		func(st *StepSpec, v float64) { st.SendOff = clock(v) },
	},
	{
		1, endLap, 5, 0, "",
		func(st StepSpec) (float64, bool, error) { return 0, st.Lap, nil },
		func(st *StepSpec, _ float64) { st.Lap = true },
	},
}

func readText(text string, parse func(string) (float64, error)) (float64, bool, error) {
	if text == "" {
		return 0, false, nil
	}

	v, err := parse(text)

	return v, true, err
}

func findEnd(key string) (endKind, bool) {
	return find(endKinds, func(k endKind) bool { return k.connectKey == key })
}

// stepEnd is how one step ends.
type stepEnd struct {
	endKind

	value float64
}

// parseEnd reads how a step ends; one that does not say ends with the lap button.
func parseEnd(st StepSpec) (stepEnd, error) {
	var ends []stepEnd

	for _, kind := range endKinds {
		value, given, err := kind.read(st)
		if err != nil {
			return stepEnd{}, err
		}

		if given {
			ends = append(ends, stepEnd{kind, value})
		}
	}

	switch len(ends) {
	case 0:
		lap, _ := findEnd(endLap)

		return stepEnd{endKind: lap}, nil
	case 1:
		return ends[0], validateFITUint32(ends[0].fitUnit, ends[0].value*ends[0].fitScale)
	}

	return stepEnd{}, fmt.Errorf("step %q: give one of duration, distance, calories, reps, lap or sendOff", st.Type)
}

// targetKind is one kind of target.
type targetKind struct {
	connectID  int
	connectKey string
	fit        int
	fitScale   float64
	fitOffset  float64 // tells a value from the number of a zone
}

var targetKinds = map[string]targetKind{
	targetHR:      {4, connectHeartRate, 1, 1, 100},
	targetHRZone:  {4, connectHeartRate, 1, 1, 100},
	targetPace:    {6, connectPace, fitTargetSpeed, 1000, 0},
	targetSpeed:   {5, "speed.zone", fitTargetSpeed, 1000, 0},
	targetCadence: {3, "cadence", 3, 1, 0},
	targetPower:   {2, "power.zone", 4, 1, 1000},
}

// validate checks that FIT can hold the target. It sets no limits of the body.
func (t target) validate() error {
	if t.low < 0 {
		return errors.New("a target cannot be negative")
	}

	kind := targetKinds[t.kind]
	if err := validateFITUint32("target lower bound", t.low*kind.fitScale+kind.fitOffset); err != nil {
		return err
	}

	return validateFITUint32("target upper bound", t.hi*kind.fitScale+kind.fitOffset)
}

// wordsOf lists what a spec can say of a table.
func wordsOf[T any](rows []T, name func(T) string) string {
	words := make([]string, len(rows))
	for i, row := range rows {
		words[i] = name(row)
	}

	return strings.Join(words, ", ")
}

func find[T any](rows []T, is func(T) bool) (T, bool) {
	i := slices.IndexFunc(rows, is)
	if i < 0 {
		var none T
		return none, false
	}

	return rows[i], true
}
