package workouts

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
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
