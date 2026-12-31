package workouts

import (
	"fmt"
	"math"
	"strconv"
)

func numericTargetRange(lo, hi, spec string) (float64, float64, error) {
	a, err := strconv.ParseFloat(lo, 64)

	b, err2 := strconv.ParseFloat(hi, 64)
	if err != nil || err2 != nil {
		return 0, 0, fmt.Errorf("target %q needs plain numbers without a unit; write %s", spec, targetForms)
	}

	return a, b, nil
}

func validPaceDuration(seconds float64) bool {
	return seconds > 0 && !math.IsNaN(seconds) && !math.IsInf(seconds, 0)
}

// validateFITUint32 checks before truncating fractional protocol units. It does
// not introduce a new rounding rule or impose physiological target limits.
func validateFITUint32(name string, value float64) error {
	if math.IsNaN(value) || value < 0 || value >= 0x1p32 {
		return fmt.Errorf("%s must be finite and fit an unsigned 32-bit slot", name)
	}

	return nil
}
