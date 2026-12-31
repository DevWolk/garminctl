package health

import (
	"reflect"
	"testing"
)

func TestFillDailyLeavesOutWhatTheSummaryLeavesOut(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		answer map[string]any
		want   DailyHealth
	}{
		{
			name:   "a day Connect has no data for yet answers null for every value",
			answer: map[string]any{"totalSteps": nil, "dailyStepGoal": nil, "restingHeartRate": nil, "calendarDate": "2000-01-02"},
		},
		{
			name: "a reported zero is a value",
			answer: map[string]any{
				"totalSteps": 1200.0, "dailyStepGoal": 7000.0, "totalDistanceMeters": 900.4, "restingHeartRate": 50.0,
				"minHeartRate": 44.0, "maxHeartRate": 120.0, "averageStressLevel": 31.0, "bodyBatteryHighestValue": 80.0,
				"bodyBatteryLowestValue": 12.0, "totalKilocalories": 2100.0, "activeKilocalories": 0.0, "floorsAscended": 0.0,
				"moderateIntensityMinutes": 3.0, "vigorousIntensityMinutes": 2.0, "activeSeconds": 600.0, "highlyActiveSeconds": 0.0,
			},
			want: DailyHealth{
				Steps: new(1200), StepGoal: new(7000), DistanceM: new(900), RestingHR: new(50), MinHR: new(44), MaxHR: new(120),
				AvgStress: new(31), BodyBatteryHigh: new(80), BodyBatteryLow: new(12), Calories: new(2100), ActiveCalories: new(0),
				Floors: new(0), IntensityMinutes: new(7), ActiveSec: new(600), HighlyActiveSec: new(0),
			},
		},
		{
			name:   "a negative stress level means Connect could not measure it",
			answer: map[string]any{"averageStressLevel": -1.0, "totalSteps": 10.0},
			want:   DailyHealth{Steps: new(10)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var row DailyHealth

			fillDaily(&row, test.answer)

			if !reflect.DeepEqual(row, test.want) {
				t.Fatalf("row = %+v, want %+v", row, test.want)
			}
		})
	}
}
