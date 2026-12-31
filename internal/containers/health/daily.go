package health

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// DailyHealth is one day as Garmin Connect summarises it. A field without a
// value is one Connect has none for: not measured, not synced yet, or not part
// of the answer. The range endpoints give the step goal and the fields of rangeValues
// only. When a request for the day failed, its fields are missing too and Error names it.
type DailyHealth struct {
	Date             string `json:"date"`
	Steps            *int   `json:"steps,omitempty"`
	StepGoal         *int   `json:"stepGoal,omitempty"`
	DistanceM        *int   `json:"distanceM,omitempty"`
	RestingHR        *int   `json:"restingHr,omitempty"`
	MinHR            *int   `json:"minHr,omitempty"`
	MaxHR            *int   `json:"maxHr,omitempty"`
	AvgStress        *int   `json:"avgStress,omitempty"`
	BodyBatteryHigh  *int   `json:"bodyBatteryHigh,omitempty"`
	BodyBatteryLow   *int   `json:"bodyBatteryLow,omitempty"`
	SleepSec         *int   `json:"sleepSec,omitempty"`
	Calories         *int   `json:"calories,omitempty"`
	ActiveCalories   *int   `json:"activeCalories,omitempty"`
	Floors           *int   `json:"floors,omitempty"`
	IntensityMinutes *int   `json:"intensityMinutes,omitempty"`
	ActiveSec        *int   `json:"activeSec,omitempty"`
	HighlyActiveSec  *int   `json:"highlyActiveSec,omitempty"`
	Error            string `json:"error,omitempty"`
}

// whole is the number under key without decimals, nil when Connect has none.
func whole(m map[string]any, key string) *int {
	number, ok := m[key].(float64)
	if !ok {
		return nil
	}

	value := int(math.Round(number))

	return &value
}

// jsonNum is a number of Connect, 0 when it has none.
func jsonNum(v any) float64 {
	number, _ := v.(float64)

	return number
}

// dailyHealth fetches the last n days (today included) from Garmin Connect.
func dailyHealth(ctx context.Context, c *accountReader, n int) ([]DailyHealth, error) {
	if n <= 0 {
		n = DefaultDays
	}

	if n > 90 {
		n = 90
	}

	dn, err := c.displayName(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]DailyHealth, n)

	var wg sync.WaitGroup

	sem := make(chan struct{}, 4)

	for i := range n {
		date := time.Now().AddDate(0, 0, -(n - 1 - i)).Format(time.DateOnly)
		out[i].Date = date

		wg.Go(func() {
			if !acquire(ctx, sem) {
				out[i].Error = ctx.Err().Error()

				return
			}

			defer func() { <-sem }()

			var m map[string]any
			if err := c.gc.GetJSON(ctx, fmt.Sprintf("/usersummary-service/usersummary/daily/%s?calendarDate=%s", dn, date), &m); err != nil {
				out[i].Error = reason(err)
				return
			}

			fillDaily(&out[i], m)
		})
	}

	wg.Wait()

	return out, nil
}

// fillDaily copies a usersummary answer into a row. A value the answer leaves
// out, sets to null or marks as not measured stays without one.
func fillDaily(d *DailyHealth, m map[string]any) {
	value := func(keys ...string) *int {
		total, found := 0, false

		for i, key := range keys {
			number, ok := m[key].(float64)
			if !ok {
				continue
			}

			found = true
			// Vigorous minutes count twice towards the weekly intensity total.
			total += (i + 1) * int(math.Round(number))
		}

		if !found || total < 0 {
			return nil
		}

		return &total
	}

	d.Steps, d.StepGoal, d.DistanceM = value("totalSteps"), value("dailyStepGoal"), value("totalDistanceMeters")
	d.RestingHR, d.MinHR, d.MaxHR = value("restingHeartRate"), value("minHeartRate"), value("maxHeartRate")
	d.AvgStress = value("averageStressLevel")
	d.BodyBatteryHigh, d.BodyBatteryLow = value("bodyBatteryHighestValue"), value("bodyBatteryLowestValue")
	d.SleepSec, d.Calories, d.ActiveCalories = value("sleepingSeconds"), value("totalKilocalories"), value("activeKilocalories")
	d.Floors = value("floorsAscended")
	d.IntensityMinutes = value("moderateIntensityMinutes", "vigorousIntensityMinutes")
	d.ActiveSec, d.HighlyActiveSec = value("activeSeconds"), value("highlyActiveSeconds")
}

// Measures of a day that have samples.
const (
	HeartRate   = "heartRate"
	Stress      = "stress"
	BodyBattery = "bodyBattery"
	Breathing   = "respiration"
	Oxygen      = "spo2"  // hourly, percent
	Steps       = "steps" // per 15 minutes
	SleepLevels = "sleep" // 0 deep 1 light 2 rem 3 awake, each from its time on
)

// AllMeasures are the names DayAction takes.
var AllMeasures = []string{HeartRate, Stress, BodyBattery, Breathing, Oxygen, Steps, SleepLevels}

// Series is a time series of [unix ms, value] pairs that were measured.
type Series [][2]float64

// Span is what the samples of a day say in three numbers.
type Span struct {
	Lowest  float64 `json:"lowest"`
	Highest float64 `json:"highest"`
	Average float64 `json:"average"`
}

// span is nil without a sample.
func (s Series) span() *Span {
	if len(s) == 0 {
		return nil
	}

	out, sum := Span{Lowest: math.Inf(1)}, 0.0

	for _, p := range s {
		out.Lowest, out.Highest = min(out.Lowest, p[1]), max(out.Highest, p[1])
		sum += p[1]
	}

	out.Average = math.Round(sum / float64(len(s)))

	return &out
}

// Day is one day in a few numbers, with the samples somebody asked for.
type Day struct {
	Date        string            `json:"date"`
	HeartRate   *Span             `json:"heartRate,omitempty"`
	Stress      *Span             `json:"stress,omitempty"`
	BodyBattery *Span             `json:"bodyBattery,omitempty"`
	Steps       int               `json:"steps,omitempty"` // Connect sends empty blocks for a day whose details it no longer has
	Sleep       *SleepSummary     `json:"sleep,omitempty"`
	SpO2        *SpO2             `json:"spo2,omitempty"`
	Respiration *Respiration      `json:"respiration,omitempty"`
	Hydration   *Hydration        `json:"hydration,omitempty"`
	Samples     map[string]Series `json:"samples,omitempty"` // by measure
	Errors      []string          `json:"errors,omitempty"`
}

// SleepSummary is one night. A field is missing when Connect has no value for it.
type SleepSummary struct {
	StartMs  int64  `json:"startMs,omitempty"`
	EndMs    int64  `json:"endMs,omitempty"`
	TotalSec int    `json:"totalSec"` // asleep
	DeepSec  *int   `json:"deepSec,omitempty"`
	LightSec *int   `json:"lightSec,omitempty"`
	RemSec   *int   `json:"remSec,omitempty"`
	AwakeSec *int   `json:"awakeSec,omitempty"`
	Score    *int   `json:"score,omitempty"`
	Quality  string `json:"quality,omitempty"`
}

// pairs reads a list of rows that start with a time and hold the value at idxVal.
// Connect writes null or a negative number while it could not measure.
func pairs(v any, idxVal int) Series {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}

	out := make(Series, 0, len(arr))
	for _, e := range arr {
		p, ok := e.([]any)
		if !ok || len(p) <= idxVal {
			continue
		}

		t, ok1 := p[0].(float64)

		val, ok2 := p[idxVal].(float64)
		if ok1 && ok2 && val >= 0 {
			out = append(out, [2]float64{t, val})
		}
	}

	return out
}

// DayAction reads what one day was like.
type DayAction struct{ account OpenAccount }

// Run returns the samples of the given measures beside the numbers. A part that
// cannot be read is named in the day's errors.
func (a DayAction) Run(ctx context.Context, date string, samples ...string) (*Day, error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return nil, refusal.Invalidf("date must be YYYY-MM-DD")
	}

	for _, name := range samples {
		if !slices.Contains(AllMeasures, name) {
			return nil, refusal.Invalidf("no measure %q; measures are %s", name, strings.Join(AllMeasures, ", "))
		}
	}

	c := newAccountReader(a.account())

	dn, err := c.displayName(ctx)
	if err != nil {
		return nil, err
	}

	d := &Day{Date: date, Samples: map[string]Series{}}

	var hr map[string]any
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/wellness-service/wellness/dailyHeartRate/%s?date=%s", dn, date), &hr); err != nil {
		d.Errors = append(d.Errors, "heart rate: "+err.Error())
	} else {
		d.Samples[HeartRate] = pairs(hr["heartRateValues"], 1)
	}

	var st map[string]any
	if err := c.gc.GetJSON(ctx, "/wellness-service/wellness/dailyStress/"+date, &st); err != nil {
		d.Errors = append(d.Errors, "stress: "+err.Error())
	} else {
		d.Samples[Stress] = pairs(st["stressValuesArray"], 1)
		d.Samples[BodyBattery] = pairs(st["bodyBatteryValuesArray"], 2)
	}

	var sl map[string]any
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/wellness-service/wellness/dailySleepData/%s?date=%s&nonSleepBufferMinutes=60", dn, date), &sl); err != nil {
		d.Errors = append(d.Errors, "sleep: "+err.Error())
	} else {
		d.Sleep, d.Samples[SleepLevels] = sleepSummary(sl)
	}

	c.wellness(ctx, d, dn)

	d.HeartRate, d.Stress, d.BodyBattery = d.Samples[HeartRate].span(), d.Samples[Stress].span(), d.Samples[BodyBattery].span()

	maps.DeleteFunc(d.Samples, func(name string, s Series) bool { return len(s) == 0 || !slices.Contains(samples, name) })

	return d, nil
}

// sleepSummary reads a dailySleepData answer and the sleep levels of the night;
// nil when no sleep was recorded.
func sleepSummary(sl map[string]any) (*SleepSummary, Series) {
	dto, _ := sl["dailySleepDTO"].(map[string]any)

	total := whole(dto, "sleepTimeSeconds")
	if total == nil || *total <= 0 {
		return nil, nil
	}

	ss := &SleepSummary{
		StartMs: int64(jsonNum(dto["sleepStartTimestampGMT"])), EndMs: int64(jsonNum(dto["sleepEndTimestampGMT"])), TotalSec: *total,
		DeepSec: whole(dto, "deepSleepSeconds"), LightSec: whole(dto, "lightSleepSeconds"),
		RemSec: whole(dto, "remSleepSeconds"), AwakeSec: whole(dto, "awakeSleepSeconds"),
	}

	if sc, ok := dto["sleepScores"].(map[string]any); ok {
		if ov, ok := sc["overall"].(map[string]any); ok {
			ss.Score = whole(ov, "value")
			ss.Quality, _ = ov["qualifierKey"].(string)
		}
	}

	var levels Series

	entries, _ := sl["sleepLevels"].([]any)
	for _, e := range entries {
		m, _ := e.(map[string]any)
		level, ok := m["activityLevel"].(float64)

		start, err := time.Parse("2006-01-02T15:04:05.0", fmt.Sprint(m["startGMT"]))
		if ok && level >= 0 && err == nil {
			levels = append(levels, [2]float64{float64(start.UnixMilli()), level})
		}
	}

	return ss, levels
}
