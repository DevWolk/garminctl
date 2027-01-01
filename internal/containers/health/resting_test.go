package health

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// restingDaysOf answers with the summaries of the last days, the newest first. An
// empty one is a request that fails.
type restingDaysOf []string

func (r restingDaysOf) GetJSON(_ context.Context, path string, out any) error {
	for i, summary := range r {
		switch {
		case !strings.HasSuffix(path, daysAgo(i)):
		case summary == "":
			return errors.New("no answer")
		default:
			return json.Unmarshal([]byte(summary), out)
		}
	}

	return nil
}

func (restingDaysOf) SendJSON(context.Context, string, string, any, any) error {
	return errors.New("nothing is sent")
}

func TestRestingHRAveragesTheDaysThatHaveOne(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		days    restingDaysOf
		name    error // why the account has no name
		want    float64
		failure string
	}{
		"some days have none":     {days: restingDaysOf{`{"restingHeartRate":50}`, "", `{"restingHeartRate":55}`, `{"restingHeartRate":0}`}, want: 53},
		"no day has one":          {days: restingDaysOf{`{"totalSteps":10}`}},
		"no day could be read":    {days: restingDaysOf{"{}", ""}, failure: "no answer"},
		"the account has no name": {name: errors.New("not signed in"), failure: "not signed in"},
	} {
		access := AccountAccess{Client: tt.days, DisplayName: func(context.Context) (string, error) { return "fixture", tt.name }}

		got, err := accountActions(access).RestingHR.Run(t.Context())
		if got != tt.want || (err == nil) != (tt.failure == "") || err != nil && err.Error() != tt.failure {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
