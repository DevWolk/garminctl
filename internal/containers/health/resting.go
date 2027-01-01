package health

import (
	"context"
	"errors"
	"math"
)

// restingDays is how many days RestingHRAction averages.
const restingDays = 7

// RestingHRAction averages the resting heart rate of the last 7 days.
type RestingHRAction struct{ account OpenAccount }

// Run returns 0 when no day has one. Days that could not be read are an error only
// then.
func (a RestingHRAction) Run(ctx context.Context) (float64, error) {
	days, err := dailyHealth(ctx, newAccountReader(a.account()), restingDays)
	if err != nil {
		return 0, err
	}

	sum, n, failed := 0, 0, ""

	for _, d := range days {
		switch {
		case d.RestingHR != nil && *d.RestingHR > 0:
			sum += *d.RestingHR
			n++
		case failed == "":
			failed = d.Error
		}
	}

	switch {
	case n > 0:
		return math.Round(float64(sum) / float64(n)), nil
	case failed != "":
		return 0, errors.New(failed)
	}

	return 0, nil
}
