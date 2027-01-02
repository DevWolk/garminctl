package workouts

import (
	"fmt"
	"math"
	"strconv"
)

func numericTargetRange(lo, hi, spec string) (low, high float64, err error) {
	low, lowErr := strconv.ParseFloat(lo, 64)

	high, highErr := strconv.ParseFloat(hi, 64)
	if lowErr != nil || highErr != nil {
		return 0, 0, fmt.Errorf("target %q needs plain numbers without a unit; write %s", spec, targetForms)
	}

	return low, high, nil
}

func validPaceDuration(seconds float64) bool {
	return seconds > 0 && !math.IsNaN(seconds) && !math.IsInf(seconds, 0)
}

// validateFITUint32 refuses a value that a 32-bit field of a FIT file cannot hold.
func validateFITUint32(name string, value float64) error {
	if math.IsNaN(value) || value < 0 || value >= 0x1p32 {
		return fmt.Errorf("%s must be finite and fit an unsigned 32-bit slot", name)
	}

	return nil
}
