package clix

import "fmt"

// Duration renders seconds as m:ss or h:mm:ss, rounded to the second.
func Duration(sec float64) string {
	s := int(sec + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}

	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Measured shows a value that is 0 when there is none.
func Measured(value float64, unit string) string {
	if value == 0 {
		return "-"
	}

	return fmt.Sprintf("%.0f%s", value, unit)
}
