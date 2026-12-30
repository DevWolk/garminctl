package health

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// SpO2 is one day's blood oxygen in percent.
type SpO2 struct {
	Average float64 `json:"average,omitempty"`
	Lowest  float64 `json:"lowest,omitempty"`
	Latest  float64 `json:"latest,omitempty"`
	Sleep   float64 `json:"sleepAverage,omitempty"`
	Hourly  Series  `json:"hourly,omitempty"` // [Unix ms, percent]
}

// Respiration is one day's breathing rate in breaths per minute.
type Respiration struct {
	Lowest  float64 `json:"lowest,omitempty"`
	Highest float64 `json:"highest,omitempty"`
	Waking  float64 `json:"wakingAverage,omitempty"`
	Sleep   float64 `json:"sleepAverage,omitempty"`
	Values  Series  `json:"values,omitempty"` // [Unix ms, breaths per minute]
}

// Hydration is one day's logged water intake.
type Hydration struct {
	Date   string  `json:"date"`
	ML     float64 `json:"ml"`
	GoalML float64 `json:"goalMl,omitempty"`
}

// wellness adds SpO2, respiration, 15-minute steps and hydration to a day.
func (c *accountReader) wellness(ctx context.Context, d *DayDetail, dn string) {
	var oxygen struct {
		Average float64 `json:"averageSpO2"`
		Lowest  float64 `json:"lowestSpO2"`
		Latest  float64 `json:"latestSpO2"`
		Sleep   float64 `json:"avgSleepSpO2"`
		Hourly  []any   `json:"spO2HourlyAverages"`
	}
	if err := c.gc.GetJSON(ctx, "/wellness-service/wellness/daily/spo2/"+d.Date, &oxygen); err != nil {
		d.Errors = append(d.Errors, "SpO2: "+err.Error())
	} else if s := (SpO2{Average: oxygen.Average, Lowest: oxygen.Lowest, Latest: oxygen.Latest, Sleep: oxygen.Sleep, Hourly: pairs(oxygen.Hourly, 0, 1)}); s.Average > 0 || len(s.Hourly) > 0 {
		d.SpO2 = &s
	}

	var breaths struct {
		Lowest  float64 `json:"lowestRespirationValue"`
		Highest float64 `json:"highestRespirationValue"`
		Waking  float64 `json:"avgWakingRespirationValue"`
		Sleep   float64 `json:"avgSleepRespirationValue"`
		Values  []any   `json:"respirationValuesArray"`
	}
	if err := c.gc.GetJSON(ctx, "/wellness-service/wellness/daily/respiration/"+d.Date, &breaths); err != nil {
		d.Errors = append(d.Errors, "respiration: "+err.Error())
	} else if r := (Respiration{Lowest: breaths.Lowest, Highest: breaths.Highest, Waking: breaths.Waking, Sleep: breaths.Sleep, Values: positiveSeries(pairs(breaths.Values, 0, 1))}); r.Highest > 0 || len(r.Values) > 0 {
		d.Respiration = &r
	}

	var chart []struct {
		StartGMT string  `json:"startGMT"`
		Steps    float64 `json:"steps"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/wellness-service/wellness/dailySummaryChart/%s?date=%s", url.PathEscape(dn), d.Date), &chart); err != nil {
		d.Errors = append(d.Errors, "steps: "+err.Error())
	} else {
		for _, b := range chart {
			if t, err := time.Parse("2006-01-02T15:04:05.0", b.StartGMT); err == nil {
				d.Steps = append(d.Steps, [2]float64{float64(t.UnixMilli()), b.Steps})
			}
		}
	}

	h, err := c.hydration(ctx, d.Date)
	if err != nil {
		d.Errors = append(d.Errors, "hydration: "+err.Error())
	} else if h.ML > 0 || h.GoalML > 0 {
		d.Hydration = h
	}
}

// positiveSeries drops Connect's negative placeholders for missing values.
func positiveSeries(s Series) Series {
	out := s[:0]

	for _, p := range s {
		if p[1] > 0 {
			out = append(out, p)
		}
	}

	return out
}

func (c *accountReader) hydration(ctx context.Context, date string) (*Hydration, error) {
	var h struct {
		ValueInML *float64 `json:"valueInML"`
		GoalInML  *float64 `json:"goalInML"`
	}

	if err := c.gc.GetJSON(ctx, "/usersummary-service/usersummary/hydration/daily/"+date, &h); err != nil {
		return nil, err
	}

	out := &Hydration{Date: date}
	if h.ValueInML != nil {
		out.ML = *h.ValueInML
	}

	if h.GoalInML != nil {
		out.GoalML = *h.GoalInML
	}

	return out, nil
}

// Hydration logging bounds per call, in ml.
const maxHydrationML = 5000

// LogHydrationAction adds water to a day's intake in Garmin Connect; a
// negative amount takes it away.
type LogHydrationAction struct{ accessFor AccessFor }

// Run logs ml on date (YYYY-MM-DD, today when empty) and returns the new total.
func (a LogHydrationAction) Run(ctx context.Context, sess *watchsession.Session, ml float64, date string, now time.Time) (*Hydration, error) {
	if ml == 0 || ml > maxHydrationML || ml < -maxHydrationML {
		return nil, fmt.Errorf("ml must be from -%d to %d and not 0", maxHydrationML, maxHydrationML)
	}

	if now.IsZero() {
		now = time.Now()
	}

	when := now

	if date != "" {
		d, err := time.ParseInLocation(time.DateOnly, date, time.Local)
		if err != nil {
			return nil, errors.New("date must be YYYY-MM-DD")
		}

		when = time.Date(d.Year(), d.Month(), d.Day(), now.Hour(), now.Minute(), now.Second(), 0, time.Local)
	}

	c := newAccountReader(a.accessFor(sess))

	pid, err := c.profile(ctx)
	if err != nil {
		return nil, err
	}

	day := when.Format(time.DateOnly)
	body := map[string]any{"calendarDate": day, "timestampLocal": when.Format("2006-01-02T15:04:05.000"), "userProfileId": pid, "valueInML": ml}

	if err := c.gc.SendJSON(gc.WithoutRetry(ctx), http.MethodPut, "/usersummary-service/usersummary/hydration/log", body, nil); err != nil {
		return nil, err
	}

	return c.hydration(ctx, day)
}

// WeighIn is one stored weight entry that can be deleted.
type WeighIn struct {
	ID     int64   `json:"id"`
	Date   string  `json:"date"`
	Time   string  `json:"time,omitempty"` // local time of day
	Kg     float64 `json:"kg"`
	Source string  `json:"source,omitempty"`
}

// WeighInsAction lists a day's weight entries with the ids
// DeleteWeighInAction takes.
type WeighInsAction struct{ accessFor AccessFor }

// Run reads the day view of date (YYYY-MM-DD).
func (a WeighInsAction) Run(ctx context.Context, sess *watchsession.Session, date string) ([]WeighIn, error) {
	return weighIns(ctx, a.accessFor(sess), date)
}

func weighIns(ctx context.Context, access AccountAccess, date string) ([]WeighIn, error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return nil, errors.New("date must be YYYY-MM-DD")
	}

	var v struct {
		List []struct {
			SamplePk   int64   `json:"samplePk"`
			Date       float64 `json:"date"`
			Weight     float64 `json:"weight"`
			SourceType string  `json:"sourceType"`
		} `json:"dateWeightList"`
	}

	if err := access.Client.GetJSON(ctx, "/weight-service/weight/dayview/"+date+"?includeAll=true", &v); err != nil {
		return nil, err
	}

	out := []WeighIn{}

	for _, w := range v.List {
		kg := w.Weight
		if kg > 1000 { // grams
			kg /= 1000
		}

		e := WeighIn{ID: w.SamplePk, Date: date, Kg: kg, Source: w.SourceType}
		if w.Date > 0 {
			e.Time = time.UnixMilli(int64(w.Date)).UTC().Format("15:04")
		}

		out = append(out, e)
	}

	return out, nil
}

// DeleteWeighInAction deletes one weight entry from Garmin Connect, for
// instance one health_log_weight added by mistake.
type DeleteWeighInAction struct{ accessFor AccessFor }

// Preview returns the entry Run would delete. id 0 picks the day's only entry.
func (a DeleteWeighInAction) Preview(ctx context.Context, sess *watchsession.Session, date string, id int64) (*WeighIn, []WeighIn, error) {
	list, err := weighIns(ctx, a.accessFor(sess), date)
	if err != nil {
		return nil, nil, err
	}

	if id == 0 {
		switch len(list) {
		case 0:
			return nil, list, fmt.Errorf("garmin Connect has no weight entry on %s", date)
		case 1:
			return &list[0], list, nil
		default:
			return nil, list, fmt.Errorf("%s has %d weight entries; pass the id of one", date, len(list))
		}
	}

	for i := range list {
		if list[i].ID == id {
			return &list[i], list, nil
		}
	}

	return nil, list, fmt.Errorf("%s has no weight entry %d", date, id)
}

// Run deletes the entry.
func (a DeleteWeighInAction) Run(ctx context.Context, sess *watchsession.Session, date string, id int64) (*WeighIn, error) {
	w, _, err := a.Preview(ctx, sess, date, id)
	if err != nil {
		return nil, err
	}

	p := fmt.Sprintf("/weight-service/weight/%s/byversion/%d", date, w.ID)
	if err := a.accessFor(sess).Client.SendJSON(ctx, http.MethodDelete, p, nil, nil); err != nil {
		return nil, err
	}

	return w, nil
}

// Paging of goal and challenge lists.
const listLimit = 50

// personal matches keys that identify the account or a place.
var personal = regexp.MustCompile(`(?i)profile|displayname|userid|ownerid|email|latitude|longitude|location|socialname|fullname|username|image|url`)

// scrub removes personal fields from a decoded Connect answer.
func scrub(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))

		for k, x := range t {
			if personal.MatchString(k) || x == nil {
				continue
			}

			out[k] = scrub(x)
		}

		return out
	case []any:
		out := make([]any, 0, len(t))
		for _, x := range t {
			out = append(out, scrub(x))
		}

		return out
	default:
		return v
	}
}

// Goal statuses Garmin Connect lists.
var goalStatuses = []string{"active", "future", "past"}

// GoalsAction lists the account's Connect goals. Fields are passed on as
// Connect returns them, without account identifiers.
type GoalsAction struct{ accessFor AccessFor }

// Run lists goals of status active (default), future or past.
func (a GoalsAction) Run(ctx context.Context, sess *watchsession.Session, status string) ([]any, error) {
	if status == "" {
		status = "active"
	}

	if indexOf(goalStatuses, status) < 0 {
		return nil, errors.New("status is active, future or past")
	}

	var raw []any

	ctx = gc.WithHeader(ctx, "Sec-Fetch-Site", "same-origin")
	if err := a.accessFor(sess).Client.GetJSON(ctx, fmt.Sprintf("/goal-service/goal/goals?status=%s&start=1&limit=%d", status, listLimit), &raw); err != nil {
		return nil, err
	}

	out, _ := scrub(raw).([]any)
	if out == nil {
		out = []any{}
	}

	return out, nil
}

// Challenge is one Connect challenge: a badge challenge, an ad hoc challenge
// between connections, or a virtual challenge.
type Challenge struct {
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	Name     string  `json:"name"`
	Start    string  `json:"start,omitempty"`
	End      string  `json:"end,omitempty"`
	Progress float64 `json:"progress,omitempty"`
	Target   float64 `json:"target,omitempty"`
	Unit     string  `json:"unit,omitempty"` // of Progress and Target
	Points   int     `json:"points,omitempty"`
	Joined   bool    `json:"joined,omitempty"`
	Premium  bool    `json:"premium,omitempty"` // needs Garmin Connect+
	Earned   string  `json:"earned,omitempty"`
	Rank     int     `json:"rank,omitempty"` // among the players of an ad hoc challenge
	Players  int     `json:"players,omitempty"`
}

// challengeUnits names Connect's badgeUnitId. The service sends no names; these
// come from the badges that use each number.
var challengeUnits = map[float64]string{
	1: "m", 2: "m climbed", 3: "times", 4: "days", 5: stepsName, 7: "s", 9: "kcal", 10: "weeks", 11: "likes", 12: "m swum",
}

// Challenges groups the lists ChallengesAction reads; a list that fails is
// named in Errors.
type Challenges struct {
	Challenges []Challenge `json:"challenges"`
	Errors     []string    `json:"errors,omitempty"`
}

// ChallengesAction reads badge, ad hoc and virtual challenges.
type ChallengesAction struct{ accessFor AccessFor }

// Run reads every list.
func (a ChallengesAction) Run(ctx context.Context, sess *watchsession.Session) (*Challenges, error) {
	// Badge lists count from 1 and answer HTTP 400 to 0; ad hoc lists count from 0.
	// Without includeExclusive the challenges of Garmin Connect+ are left out.
	lists := []struct{ kind, status, path string }{
		{"badge", "in progress", "/badgechallenge-service/badgeChallenge/non-completed?start=1&includeExclusive=true"},
		{"badge", "available", "/badgechallenge-service/badgeChallenge/available?start=1&includeExclusive=true"},
		{"badge", "completed", "/badgechallenge-service/badgeChallenge/completed?start=1&includeExclusive=true"},
		{"ad hoc", "in progress", "/adhocchallenge-service/adHocChallenge/nonCompleted?start=0"},
		{"ad hoc", "past", "/adhocchallenge-service/adHocChallenge/historical?start=0"},
		{"virtual", "in progress", "/badgechallenge-service/virtualChallenge/inProgress?start=1"},
	}

	account := a.accessFor(sess).Client
	out := &Challenges{Challenges: []Challenge{}}

	for _, l := range lists {
		var raw []map[string]any
		if err := account.GetJSON(ctx, fmt.Sprintf("%s&limit=%d", l.path, listLimit), &raw); err != nil {
			out.Errors = append(out.Errors, l.kind+" "+l.status+": "+err.Error())

			continue
		}

		for _, m := range raw {
			out.Challenges = append(out.Challenges, challenge(l.kind, l.status, m))
		}
	}

	return out, nil
}

func challenge(kind, status string, m map[string]any) Challenge {
	first := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}

		return ""
	}

	joined, _ := m["userJoined"].(bool)
	premium, _ := m["premium"].(bool)

	return Challenge{
		Kind: kind, Status: status,
		Name:  first("badgeChallengeName", "adHocChallengeName", "challengeName", "name", "badgeName"),
		Start: datePart(first("startDate", "badgeStartDate")), End: datePart(first("endDate", "badgeEndDate")),
		Progress: jsonNum(m["badgeProgressValue"]), Target: jsonNum(m["badgeTargetValue"]),
		Unit: challengeUnits[jsonNum(m["badgeUnitId"])], Points: int(jsonNum(m["badgePoints"])), Joined: joined, Premium: premium,
		Earned: datePart(first("badgeEarnedDate")), Rank: int(jsonNum(m["userRanking"])), Players: int(jsonNum(m["playerCount"])),
	}
}

// Gear is one item of gear, such as shoes, with its totals.
type Gear struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Type         string  `json:"type,omitempty"`
	Status       string  `json:"status,omitempty"`
	Make         string  `json:"make,omitempty"`
	Model        string  `json:"model,omitempty"`
	Since        string  `json:"since,omitempty"`
	MaxKm        float64 `json:"maxKm,omitempty"`
	DistanceKm   float64 `json:"distanceKm"`
	Activities   int     `json:"activities"`
	StatsMissing bool    `json:"statsMissing,omitempty"`
}

// GearAction lists the account's gear with distance and activity totals.
type GearAction struct{ accessFor AccessFor }

// Run reads the gear list and each item's totals.
func (a GearAction) Run(ctx context.Context, sess *watchsession.Session) ([]Gear, error) {
	c := newAccountReader(a.accessFor(sess))

	pid, err := c.profile(ctx)
	if err != nil {
		return nil, err
	}

	var raw []struct {
		UUID         string  `json:"uuid"`
		Name         string  `json:"displayName"`
		CustomModel  string  `json:"customMakeModel"`
		Make         string  `json:"gearMakeName"`
		Model        string  `json:"gearModelName"`
		Type         string  `json:"gearTypeName"`
		Status       string  `json:"gearStatusName"`
		DateBegin    string  `json:"dateBegin"`
		MaximumMeter float64 `json:"maximumMeters"`
	}

	if err := c.gc.GetJSON(ctx, "/gear-service/gear/filterGear?userProfilePk="+strconv.FormatInt(pid, 10), &raw); err != nil {
		return nil, err
	}

	out := make([]Gear, 0, len(raw))

	for _, g := range raw {
		name := g.Name
		if name == "" {
			name = g.CustomModel
		}

		item := Gear{ID: g.UUID, Name: name, Type: g.Type, Status: g.Status, Make: g.Make, Model: g.Model, Since: datePart(g.DateBegin), MaxKm: g.MaximumMeter / 1000}

		var st struct {
			TotalDistance   float64 `json:"totalDistance"`
			TotalActivities int     `json:"totalActivities"`
		}

		if err := c.gc.GetJSON(ctx, "/gear-service/gear/stats/"+url.PathEscape(g.UUID), &st); err != nil {
			item.StatsMissing = true
		} else {
			item.DistanceKm, item.Activities = st.TotalDistance/1000, st.TotalActivities
		}

		out = append(out, item)
	}

	return out, nil
}

// LinkGearAction adds gear to a Connect activity, or removes it.
type LinkGearAction struct{ accessFor AccessFor }

// Run links gear id to the activity, or unlinks it.
func (a LinkGearAction) Run(ctx context.Context, sess *watchsession.Session, gearID string, activity int64, unlink bool) error {
	if gearID == "" || activity <= 0 {
		return errors.New("give a gear id from gear_list and an activity id")
	}

	verb := "link"
	if unlink {
		verb = "unlink"
	}

	p := fmt.Sprintf("/gear-service/gear/%s/%s/activity/%d", verb, url.PathEscape(gearID), activity)

	return a.accessFor(sess).Client.SendJSON(ctx, http.MethodPut, p, nil, nil)
}
