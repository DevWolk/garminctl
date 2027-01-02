package activities

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Limits of Connect activity requests.
const (
	defaultConnectActivities = 20
	maxConnectActivities     = 100
	MaxImportBytes           = 25 << 20
	noWeight                 = -1
	gramsPerKg               = 1000
	connectSetTime           = "2006-01-02T15:04:05.0"
)

// ConnectActivity is one activity as Garmin Connect lists it.
type ConnectActivity struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Start       string  `json:"start"` // the watch's local time then, YYYY-MM-DD hh:mm:ss
	StartGMT    string  `json:"-"`     // UTC, the same layout
	DurationSec float64 `json:"durationSec"`
	DistanceM   float64 `json:"distanceM,omitempty"`
	AscentM     float64 `json:"ascentM,omitempty"`
	Calories    float64 `json:"calories,omitempty"`
	AvgHR       float64 `json:"avgHr,omitempty"`
	MaxHR       float64 `json:"maxHr,omitempty"`
	Steps       int     `json:"steps,omitempty"`
}

// ConnectQuery selects Connect activities.
type ConnectQuery struct {
	Start  int    // offset, newest first
	Limit  int    // default 20, at most 100
	From   string // YYYY-MM-DD
	To     string // YYYY-MM-DD
	Type   string // Connect type key; a main type, e.g. running, also finds its sub types
	Search string // words in the name
}

// ConnectLap is one lap of a Connect activity.
type ConnectLap struct {
	Index       int     `json:"index"`
	StartGMT    string  `json:"startGmt"`
	DurationSec float64 `json:"durationSec"`
	DistanceM   float64 `json:"distanceM,omitempty"`
	Calories    float64 `json:"calories,omitempty"`
	AvgHR       float64 `json:"avgHr,omitempty"`
	MaxHR       float64 `json:"maxHr,omitempty"`
}

// HRZone is the time spent in one heart rate zone.
type HRZone struct {
	Zone   int     `json:"zone"`
	Sec    float64 `json:"sec"`
	LowBpm int     `json:"lowBpm"`
}

// Weather is what the station near the start of the activity measured.
type Weather struct {
	Description string   `json:"description,omitempty"`
	TempC       *float64 `json:"tempC,omitempty"`
	FeelsLikeC  *float64 `json:"feelsLikeC,omitempty"`
	DewPointC   *float64 `json:"dewPointC,omitempty"`
	HumidityPct *float64 `json:"humidityPct,omitempty"`
	WindKmh     *float64 `json:"windKmh,omitempty"`
	WindFrom    string   `json:"windFrom,omitempty"`
}

const kmhPerKnot = 1.852

// ExerciseSet is one set of a strength activity.
type ExerciseSet struct {
	Type        string  `json:"type"` // ACTIVE or REST
	Category    string  `json:"category,omitempty"`
	Exercise    string  `json:"exercise,omitempty"`
	Reps        int     `json:"reps,omitempty"`
	WeightKg    float64 `json:"weightKg,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
}

// ConnectActivityDetail is one Connect activity with its training effect,
// effort, laps, heart rate zones, weather and exercise sets.
type ConnectActivityDetail struct {
	ConnectActivity

	Description     string        `json:"description,omitempty"`
	AerobicEffect   float64       `json:"aerobicEffect,omitempty"`
	AnaerobicEffect float64       `json:"anaerobicEffect,omitempty"`
	EffectLabel     string        `json:"effectLabel,omitempty"`
	TrainingLoad    float64       `json:"trainingLoad,omitempty"`
	RPE             int           `json:"rpe,omitempty"` // perceived effort 1-10
	Feel            string        `json:"feel,omitempty"`
	ModerateMinutes int           `json:"moderateMinutes,omitempty"`
	VigorousMinutes int           `json:"vigorousMinutes,omitempty"`
	Laps            []ConnectLap  `json:"laps"`
	HRZones         []HRZone      `json:"hrZones"`
	Weather         *Weather      `json:"weather,omitempty"`
	Sets            []ExerciseSet `json:"sets,omitempty"`
	Gear            []UsedGear    `json:"gear,omitempty"`
	Errors          []string      `json:"errors,omitempty"`
}

// Feel labels in Connect's 0-100 steps.
var feels = []string{"very weak", "weak", "normal", "strong", "very strong"}

type listedActivity struct {
	ActivityID   int64   `json:"activityId"`
	ActivityName string  `json:"activityName"`
	Start        string  `json:"startTimeLocal"`
	StartGMT     string  `json:"startTimeGMT"`
	Distance     float64 `json:"distance"`
	Elevation    float64 `json:"elevationGain"`
	Duration     float64 `json:"duration"`
	Calories     float64 `json:"calories"`
	AverageHR    float64 `json:"averageHR"`
	MaxHR        float64 `json:"maxHR"`
	Steps        int     `json:"steps"`
	ActivityType struct {
		TypeKey string `json:"typeKey"`
	} `json:"activityType"`
}

func (a listedActivity) summary() ConnectActivity {
	return ConnectActivity{
		ID: a.ActivityID, Name: a.ActivityName, Type: a.ActivityType.TypeKey, Start: connectTime(a.Start), StartGMT: connectTime(a.StartGMT), DurationSec: a.Duration,
		DistanceM: a.Distance, AscentM: a.Elevation, Calories: a.Calories, AvgHR: a.AverageHR, MaxHR: a.MaxHR, Steps: a.Steps,
	}
}

// connectTime writes Connect's "2006-01-02T15:04:05.0" and
// "2006-01-02 15:04:05" times as the latter.
func connectTime(s string) string {
	s = strings.Replace(s, "T", " ", 1)
	if i := strings.IndexByte(s, '.'); i > 0 {
		s = s[:i]
	}

	return s
}

// ConnectActivitiesAction lists activities stored in Garmin Connect, which
// keeps them after the watch has deleted its files.
type ConnectActivitiesAction struct{ account OpenAccount }

// Run returns the newest matching activities first.
func (a ConnectActivitiesAction) Run(ctx context.Context, q ConnectQuery) ([]ConnectActivity, error) {
	return connectActivities(ctx, a.account(), q)
}

func connectActivities(ctx context.Context, account Account, q ConnectQuery) ([]ConnectActivity, error) {
	v := url.Values{}

	limit := q.Limit
	if limit <= 0 {
		limit = defaultConnectActivities
	}

	v.Set("start", strconv.Itoa(max(q.Start, 0)))
	v.Set("limit", strconv.Itoa(min(limit, maxConnectActivities)))

	for key, day := range map[string]string{"startDate": q.From, "endDate": q.To} {
		if day == "" {
			continue
		}

		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return nil, refusal.Invalidf("from and to must be YYYY-MM-DD")
		}

		v.Set(key, day)
	}

	if q.Type != "" {
		typ, err := connectActivityType(ctx, account, q.Type)
		if err != nil {
			return nil, err
		}

		// Connect refuses a sub type where it expects a main one, and the other way round.
		if typ.ParentTypeID == allActivityTypes {
			v.Set("activityType", typ.TypeKey)
		} else {
			v.Set("activitySubType", typ.TypeKey)
		}
	}

	if q.Search != "" {
		v.Set("search", q.Search)
	}

	var raw []listedActivity
	if err := account.GetJSON(ctx, "/activitylist-service/activities/search/activities?"+v.Encode(), &raw); err != nil {
		return nil, err
	}

	out := make([]ConnectActivity, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.summary())
	}

	return out, nil
}

type activityRecord struct {
	ActivityID      int64  `json:"activityId"`
	ActivityName    string `json:"activityName"`
	Description     string `json:"description"`
	ActivityTypeDTO struct {
		TypeKey string `json:"typeKey"`
	} `json:"activityTypeDTO"`
	SummaryDTO struct {
		StartTimeLocal          string   `json:"startTimeLocal"`
		StartTimeGMT            string   `json:"startTimeGMT"`
		Distance                float64  `json:"distance"`
		ElevationGain           float64  `json:"elevationGain"`
		Duration                float64  `json:"duration"`
		Calories                float64  `json:"calories"`
		AverageHR               float64  `json:"averageHR"`
		MaxHR                   float64  `json:"maxHR"`
		Steps                   int      `json:"steps"`
		AerobicTrainingEffect   float64  `json:"aerobicTrainingEffect"`
		AnaerobicTrainingEffect float64  `json:"anaerobicTrainingEffect"`
		TrainingEffectLabel     string   `json:"trainingEffectLabel"`
		ActivityTrainingLoad    float64  `json:"activityTrainingLoad"`
		DirectWorkoutRPE        *float64 `json:"directWorkoutRpe"`
		DirectWorkoutFeel       *float64 `json:"directWorkoutFeel"`
		ModerateIntensityMin    int      `json:"moderateIntensityMinutes"`
		VigorousIntensityMin    int      `json:"vigorousIntensityMinutes"`
	} `json:"summaryDTO"`
}

// ConnectActivityAction reads one Connect activity with its parts. A part
// that fails is named in Errors; the rest is returned.
type ConnectActivityAction struct{ account OpenAccount }

// Run reads the activity, then splits, zones, weather and exercise sets.
func (a ConnectActivityAction) Run(ctx context.Context, id int64) (*ConnectActivityDetail, error) {
	return connectActivity(ctx, a.account(), id)
}

func readRecord(ctx context.Context, account Account, id int64) (*activityRecord, error) {
	var rec activityRecord

	err := account.GetJSON(ctx, fmt.Sprintf("/activity-service/activity/%d", id), &rec)
	if refusal.KindOf(err) == refusal.Missing {
		return nil, refusal.Missingf("no activity %d in Garmin Connect", id)
	}

	return &rec, err
}

func connectActivity(ctx context.Context, account Account, id int64) (*ConnectActivityDetail, error) {
	base := fmt.Sprintf("/activity-service/activity/%d", id)

	rec, err := readRecord(ctx, account, id)
	if err != nil {
		return nil, err
	}

	s := rec.SummaryDTO
	d := &ConnectActivityDetail{
		ID: rec.ActivityID, Name: rec.ActivityName, Type: rec.ActivityTypeDTO.TypeKey, Start: connectTime(s.StartTimeLocal), StartGMT: connectTime(s.StartTimeGMT), DurationSec: s.Duration,
		DistanceM: s.Distance, AscentM: s.ElevationGain, Calories: s.Calories, AvgHR: s.AverageHR, MaxHR: s.MaxHR, Steps: s.Steps,
		Description: rec.Description, AerobicEffect: s.AerobicTrainingEffect, AnaerobicEffect: s.AnaerobicTrainingEffect,
		EffectLabel: s.TrainingEffectLabel, TrainingLoad: s.ActivityTrainingLoad,
		ModerateMinutes: s.ModerateIntensityMin, VigorousMinutes: s.VigorousIntensityMin,
		Laps: []ConnectLap{}, HRZones: []HRZone{},
	}

	if s.DirectWorkoutRPE != nil {
		d.RPE = int(math.Round(*s.DirectWorkoutRPE / 10))
	}

	if s.DirectWorkoutFeel != nil {
		d.Feel = feels[min(max(int(math.Round(*s.DirectWorkoutFeel/25)), 0), len(feels)-1)]
	}

	parts := []struct {
		name string
		read func() error
	}{
		{"laps", func() error { return connectLaps(ctx, account, base, d) }},
		{"heart rate zones", func() error { return connectZones(ctx, account, base, d) }},
		{"weather", func() error { return connectWeather(ctx, account, base, d) }},
		{"exercise sets", func() error { return connectSets(ctx, account, base, d) }},
		{"gear", func() error { return connectGear(ctx, account, id, d) }},
	}

	for _, p := range parts {
		if err := p.read(); err != nil {
			d.Errors = append(d.Errors, p.name+": "+err.Error())
		}
	}

	return d, nil
}

func connectLaps(ctx context.Context, account Account, base string, d *ConnectActivityDetail) error {
	var sp struct {
		Laps []struct {
			LapIndex     int     `json:"lapIndex"`
			StartTimeGMT string  `json:"startTimeGMT"`
			Duration     float64 `json:"duration"`
			Distance     float64 `json:"distance"`
			Calories     float64 `json:"calories"`
			AverageHR    float64 `json:"averageHR"`
			MaxHR        float64 `json:"maxHR"`
		} `json:"lapDTOs"`
	}

	if err := account.GetJSON(ctx, base+"/splits", &sp); err != nil {
		return err
	}

	for _, l := range sp.Laps {
		d.Laps = append(d.Laps, ConnectLap{Index: l.LapIndex, StartGMT: connectTime(l.StartTimeGMT), DurationSec: l.Duration, DistanceM: l.Distance, Calories: l.Calories, AvgHR: l.AverageHR, MaxHR: l.MaxHR})
	}

	return nil
}

func connectZones(ctx context.Context, account Account, base string, d *ConnectActivityDetail) error {
	var zs []struct {
		ZoneNumber      int     `json:"zoneNumber"`
		SecsInZone      float64 `json:"secsInZone"`
		ZoneLowBoundary int     `json:"zoneLowBoundary"`
	}

	if err := account.GetJSON(ctx, base+"/hrTimeInZones", &zs); err != nil {
		return err
	}

	for _, z := range zs {
		d.HRZones = append(d.HRZones, HRZone{Zone: z.ZoneNumber, Sec: z.SecsInZone, LowBpm: z.ZoneLowBoundary})
	}

	return nil
}

func connectWeather(ctx context.Context, account Account, base string, d *ConnectActivityDetail) error {
	var w struct {
		Temp             *float64 `json:"temp"`
		ApparentTemp     *float64 `json:"apparentTemp"`
		DewPoint         *float64 `json:"dewPoint"`
		RelativeHumidity *float64 `json:"relativeHumidity"`
		WindSpeed        *float64 `json:"windSpeed"`
		WindFrom         string   `json:"windDirectionCompassPoint"`
		WeatherTypeDTO   *struct {
			Desc string `json:"desc"`
		} `json:"weatherTypeDTO"`
	}

	if err := account.GetJSON(ctx, base+"/weather", &w); err != nil {
		return err
	}

	out := Weather{
		TempC: celsius(w.Temp), FeelsLikeC: celsius(w.ApparentTemp), DewPointC: celsius(w.DewPoint),
		HumidityPct: w.RelativeHumidity, WindKmh: converted(w.WindSpeed, func(knots float64) float64 { return knots * kmhPerKnot }), WindFrom: w.WindFrom,
	}
	if w.WeatherTypeDTO != nil {
		out.Description = w.WeatherTypeDTO.Desc
	}

	if out != (Weather{}) {
		d.Weather = &out
	}

	return nil
}

// celsius converts a temperature of Connect's weather, which is in °F whatever
// units the account uses. The answer names no unit.
func celsius(fahrenheit *float64) *float64 {
	return converted(fahrenheit, func(f float64) float64 { return (f - 32) * 5 / 9 })
}

// converted keeps one decimal and leaves an absent value absent.
func converted(value *float64, convert func(float64) float64) *float64 {
	if value == nil {
		return nil
	}

	return new(math.Round(convert(*value)*10) / 10)
}

type rawSet struct {
	SetType         string  `json:"setType"`
	RepetitionCount int     `json:"repetitionCount"`
	Weight          float64 `json:"weight"`
	Duration        float64 `json:"duration"`
	Exercises       []struct {
		Category string `json:"category"`
		Name     string `json:"name"`
	} `json:"exercises"`
}

func connectSets(ctx context.Context, account Account, base string, d *ConnectActivityDetail) error {
	var es struct {
		Sets []rawSet `json:"exerciseSets"`
	}

	if err := account.GetJSON(ctx, base+"/exerciseSets", &es); err != nil {
		return err
	}

	for _, s := range es.Sets {
		set := ExerciseSet{Type: s.SetType, Reps: s.RepetitionCount, DurationSec: s.Duration}
		if s.Weight > 0 {
			set.WeightKg = s.Weight / gramsPerKg
		}

		if len(s.Exercises) > 0 {
			set.Category, set.Exercise = s.Exercises[0].Category, s.Exercises[0].Name
		}

		d.Sets = append(d.Sets, set)
	}

	return nil
}

// ActivityChange names the fields of a Connect activity to change; nil and
// empty fields stay as they are.
type ActivityChange struct {
	Name        *string `json:"name,omitempty" jsonschema:"new activity name"`
	Description *string `json:"description,omitempty" jsonschema:"new description; empty text clears it"`
	Type        string  `json:"type,omitempty" jsonschema:"Connect activity type key, e.g. strength_training"`
	RPE         *int    `json:"rpe,omitempty" jsonschema:"perceived effort from 1 to 10"`
	Feel        string  `json:"feel,omitempty" jsonschema:"normal, weak, very weak, strong or very strong"`
}

// UpdateActivityAction changes the name, description, type, effort or feel
// of a Connect activity. Only the changed fields are sent.
type UpdateActivityAction struct{ account OpenAccount }

// Run sends the change and returns the activity as Connect then has it.
func (a UpdateActivityAction) Run(ctx context.Context, id int64, ch ActivityChange) (*ConnectActivityDetail, error) {
	account := a.account()

	body, err := activityChangeBody(ctx, account, id, ch)
	if err != nil {
		return nil, err
	}

	if err := account.SendJSON(ctx, http.MethodPut, fmt.Sprintf("/activity-service/activity/%d", id), body, nil); err != nil {
		return nil, err
	}

	return connectActivity(ctx, account, id)
}

func activityChangeBody(ctx context.Context, account Account, id int64, ch ActivityChange) (map[string]any, error) {
	body := map[string]any{"activityId": id}
	summary := map[string]any{}

	if ch.Name != nil {
		body["activityName"] = *ch.Name
	}

	if ch.Description != nil {
		body["description"] = *ch.Description
	}

	if ch.RPE != nil {
		if *ch.RPE < 1 || *ch.RPE > 10 {
			return nil, refusal.Invalidf("rpe is perceived effort from 1 to 10")
		}

		summary["directWorkoutRpe"] = *ch.RPE * 10
	}

	if ch.Feel != "" {
		i := slices.Index(feels, strings.ToLower(ch.Feel))
		if i < 0 {
			return nil, refusal.Invalidf("feel is one of %s", strings.Join(feels, ", "))
		}

		summary["directWorkoutFeel"] = i * 25
	}

	if len(summary) > 0 {
		body["summaryDTO"] = summary
	}

	if ch.Type != "" {
		dto, err := connectActivityType(ctx, account, ch.Type)
		if err != nil {
			return nil, err
		}

		body["activityTypeDTO"] = dto
	}

	if len(body) == 1 {
		return nil, refusal.Invalidf("nothing to change: give a name, description, type, rpe or feel")
	}

	return body, nil
}

// allActivityTypes is the typeId of "all", the parent of main types such as running.
const allActivityTypes = 17

type activityType struct {
	TypeID       int    `json:"typeId"`
	TypeKey      string `json:"typeKey"`
	ParentTypeID int    `json:"parentTypeId"`
}

// connectActivityType finds a type key in Connect's list of activity types.
func connectActivityType(ctx context.Context, account Account, key string) (*activityType, error) {
	var types []activityType
	if err := account.GetJSON(ctx, "/activity-service/activity/activityTypes", &types); err != nil {
		return nil, err
	}

	i := slices.IndexFunc(types, func(t activityType) bool { return t.TypeKey == key })
	if i < 0 {
		return nil, refusal.Invalidf("garmin Connect has no activity type %q", key)
	}

	return &types[i], nil
}

// SetSpec is one exercise set to store on a Connect activity.
type SetSpec struct {
	Type        string  `json:"type,omitempty" jsonschema:"ACTIVE (default) or REST"`
	Category    string  `json:"category,omitempty" jsonschema:"exercise category from workout_exercises, e.g. BENCH_PRESS"`
	Exercise    string  `json:"exercise,omitempty" jsonschema:"exercise name from workout_exercises, e.g. BARBELL_BENCH_PRESS"`
	Reps        int     `json:"reps,omitempty" jsonschema:"repetitions"`
	WeightKg    float64 `json:"weightKg,omitempty" jsonschema:"weight in kg; 0 for none"`
	DurationSec float64 `json:"durationSec,omitempty" jsonschema:"set duration in seconds"`
}

// SetExercisesAction replaces the exercise sets of a Connect strength activity.
type SetExercisesAction struct{ account OpenAccount }

// Run sends every set; Connect keeps them in the given order.
func (a SetExercisesAction) Run(ctx context.Context, id int64, sets []SetSpec) (*ConnectActivityDetail, error) {
	if len(sets) == 0 {
		return nil, refusal.Invalidf("give at least one set")
	}

	// Connect answers HTTP 500 for a set without a start time. Sets follow
	// each other from the activity start, in UTC like Connect's own sets.
	account := a.account()

	rec, err := readRecord(ctx, account, id)
	if err != nil {
		return nil, err
	}

	at, err := time.Parse(time.DateTime, connectTime(rec.SummaryDTO.StartTimeGMT))
	if err != nil {
		return nil, fmt.Errorf("garmin Connect gave no start time for activity %d", id)
	}

	out := make([]map[string]any, 0, len(sets))

	for i, s := range sets {
		kind := strings.ToUpper(s.Type)
		if kind == "" {
			kind = setTypeActive
		}

		if kind != setTypeActive && kind != "REST" {
			return nil, refusal.Invalidf("set %d: type is ACTIVE or REST", i+1)
		}

		weight := float64(noWeight)
		if s.WeightKg > 0 {
			weight = math.Round(s.WeightKg * gramsPerKg)
		}

		// Connect also answers HTTP 500 when exercises is missing, so a set
		// without an exercise sends an empty list.
		set := map[string]any{
			"setType": kind, "repetitionCount": s.Reps, "weight": weight, "duration": s.DurationSec,
			"startTime": at.Format(connectSetTime), "exercises": []map[string]any{},
		}
		if kind == setTypeActive && s.Category != "" {
			set["exercises"] = []map[string]any{{"category": strings.ToUpper(s.Category), "name": strings.ToUpper(s.Exercise), "probability": 100}}
		}

		out = append(out, set)
		at = at.Add(time.Duration(s.DurationSec * float64(time.Second)))
	}

	p := fmt.Sprintf("/activity-service/activity/%d/exerciseSets", id)
	if err := account.SendJSON(ctx, http.MethodPut, p, map[string]any{"activityId": id, "exerciseSets": out}, nil); err != nil {
		return nil, err
	}

	return connectActivity(ctx, account, id)
}

// DeleteActivityAction deletes an activity from Garmin Connect. Connect
// cannot restore it; the file on the watch, if still there, is not touched.
type DeleteActivityAction struct{ account OpenAccount }

// Preview names the activity Run would delete.
func (a DeleteActivityAction) Preview(ctx context.Context, id int64) (*ConnectActivity, error) {
	d, err := connectActivity(ctx, a.account(), id)
	if err != nil {
		return nil, err
	}

	return &d.ConnectActivity, nil
}

// Run deletes the activity after reading it once more.
func (a DeleteActivityAction) Run(ctx context.Context, id int64) (*ConnectActivity, error) {
	act, err := a.Preview(ctx, id)
	if err != nil {
		return nil, err
	}

	if err := a.account().SendJSON(ctx, http.MethodDelete, fmt.Sprintf("/activity-service/activity/%d", id), nil, nil); err != nil {
		return nil, err
	}

	return act, nil
}

// Imported reports a file imported into Garmin Connect.
type Imported struct {
	File       string  `json:"file"`
	Format     string  `json:"format"`
	Duplicate  bool    `json:"duplicate,omitempty"`
	Activities []int64 `json:"activities,omitempty"`
	Messages   string  `json:"messages,omitempty"`
}

// ImportAction uploads a FIT, GPX or TCX file that did not come from the
// watch as a new Connect activity. HTTP 409 means Connect has it already.
type ImportAction struct{ account OpenAccount }

// Run checks the file's format and uploads it.
func (a ImportAction) Run(ctx context.Context, name string, data []byte) (*Imported, error) {
	format, err := importFormat(name, data)
	if err != nil {
		return nil, err
	}

	ctx = gc.WithHeader(gc.WithHeader(gc.WithoutRetry(ctx), "NK", "NT"), "Origin", "https://connect.garmin.com")

	st, body, err := a.account().Upload(ctx, "/upload-service/upload/"+format, path.Base(strings.ReplaceAll(name, "\\", "/")), data)
	if err != nil {
		return nil, err
	}

	out := &Imported{File: name, Format: format}

	if st == http.StatusConflict {
		out.Duplicate = true
		out.Messages = "Garmin Connect already has this activity."

		return out, nil
	}

	if st < 200 || st > 299 {
		return nil, &gc.HTTPError{Status: st, Body: string(body), URL: "/upload-service/upload/" + format}
	}

	var r struct {
		Result struct {
			Successes []struct {
				InternalID int64 `json:"internalId"`
			} `json:"successes"`
			Failures []struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			} `json:"failures"`
		} `json:"detailedImportResult"`
	}

	_ = json.Unmarshal(body, &r)

	for _, s := range r.Result.Successes {
		if s.InternalID != 0 {
			out.Activities = append(out.Activities, s.InternalID)
		}
	}

	var msgs []string

	for _, f := range r.Result.Failures {
		for _, m := range f.Messages {
			msgs = append(msgs, m.Content)
		}
	}

	out.Messages = strings.Join(msgs, "; ")
	if out.Messages == "" && len(out.Activities) == 0 {
		out.Messages = "Garmin Connect accepted the file; the activity appears once it is processed."
	}

	return out, nil
}

// importFormat checks the extension against the content.
func importFormat(name string, data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxImportBytes {
		return "", refusal.Invalidf("the file must have 1 to %d bytes", MaxImportBytes)
	}

	ext := strings.ToLower(strings.TrimPrefix(path.Ext(strings.ReplaceAll(name, "\\", "/")), "."))
	head := data[:min(len(data), 4096)]

	switch ext {
	case "fit":
		if len(data) < 14 || string(data[8:12]) != ".FIT" {
			return "", refusal.Invalidf("not a FIT file")
		}
	case "gpx":
		if !bytes.Contains(head, []byte("<gpx")) {
			return "", refusal.Invalidf("not a GPX file")
		}
	case "tcx":
		if !bytes.Contains(head, []byte("<TrainingCenterDatabase")) {
			return "", refusal.Invalidf("not a TCX file")
		}
	default:
		return "", refusal.Invalidf("the file name must end in .fit, .gpx or .tcx")
	}

	return ext, nil
}
