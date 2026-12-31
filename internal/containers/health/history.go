package health

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/hostfile"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// historyWindow is the longest span Connect's range endpoints accept.
const historyWindow = 28

// historyFailure records one failed range fetch of a window (inclusive dates).
type historyFailure struct{ from, to, message string }

// historyBuild collects the rows of one History call; the fetchers run
// concurrently and write under mu.
type historyBuild struct {
	displayName string

	mu     sync.Mutex
	byDate map[string]*DailyHealth
	first  error            // of the failed fetches, by name
	failed []historyFailure // windows with a failed fetch; their rows are incomplete
	cached map[string]bool  // days copied from the cache; only final days are cached
}

// rangeValues are the measured fields that the range endpoints fill. They fill the
// step goal too, which a day has without the watch.
func (d *DailyHealth) rangeValues() []*int {
	return []*int{d.Steps, d.DistanceM, d.RestingHR, d.AvgStress, d.BodyBatteryHigh, d.BodyBatteryLow, d.SleepSec}
}

// complete reports a day with a value in each of rangeValues, empty one with none.
func (d *DailyHealth) empty() bool {
	return !slices.ContainsFunc(d.rangeValues(), func(v *int) bool { return v != nil })
}

// row returns the row for date, creating it. The caller holds mu.
func (h *historyBuild) row(date string) *DailyHealth {
	if r, ok := h.byDate[date]; ok {
		return r
	}

	r := &DailyHealth{Date: date}
	h.byDate[date] = r

	return r
}

func (h *historyBuild) fail(from, to, what string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// The requests run at once, so the error to name is not the one that came first.
	if named := fmt.Errorf("%s: %w", what, err); h.first == nil || named.Error() < h.first.Error() {
		h.first = named
	}

	h.failed = append(h.failed, historyFailure{from: from, to: to, message: what + ": " + reason(err)})
}

// reason is why a request failed, without its address and without Garmin's own words.
// Every day of the request repeats it, and a year of them is more than an answer may hold.
func reason(err error) string {
	if answer, ok := errors.AsType[*gc.HTTPError](err); ok {
		return fmt.Sprintf("HTTP %d", answer.Status)
	}

	if request, ok := errors.AsType[*url.Error](err); ok {
		return request.Err.Error()
	}

	return err.Error()
}

// failure joins the fetch errors of the window holding date.
func (h *historyBuild) failure(date string) string {
	var messages []string

	for _, f := range h.failed {
		if date >= f.from && date <= f.to {
			messages = append(messages, f.message)
		}
	}

	slices.Sort(messages) // the requests ran at once

	return strings.Join(messages, "; ")
}

// cachedWindow copies the cached rows of ws..we into the build and reports whether the
// whole window was cached.
func (h *historyBuild) cachedWindow(cache map[string]DailyHealth, ws, we time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	whole := true

	for d := ws; !d.After(we); d = d.AddDate(0, 0, 1) {
		ds := d.Format(time.DateOnly)

		r, ok := cache[ds]
		if !ok {
			whole = false

			continue
		}

		h.byDate[ds] = &r
		h.cached[ds] = true
	}

	return whole
}

// rows lays the collected days out in order and refreshes the cache. A day is cached
// when Connect has a value for a later one: the watch has synced past it, so no more of
// it will arrive, also when it has no value at all. A day of a window with a failed
// fetch is not cached, so a later call fetches it again; it names the failure unless an
// earlier call has cached it.
func (h *historyBuild) rows(cache map[string]DailyHealth, start, end time.Time, final string) []DailyHealth {
	out := make([]DailyHealth, 0, len(h.byDate))

	synced := "" // the newest day Connect has a value for

	for date, row := range h.byDate {
		if !row.empty() {
			synced = max(synced, date)
		}
	}

	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)

		row := h.row(date)
		failure := h.failure(date)

		if !h.cached[date] {
			row.Error = failure
		}

		if failure == "" && date <= final && date < synced {
			cache[date] = *row
		}

		out = append(out, *row)
	}

	return out
}

// historyFetch fills the rows of one window (from..to, inclusive dates).
type historyFetch func(ctx context.Context, h *historyBuild, from, to string) error

// lastDays are the first and the last of the given number of days up to now, at noon:
// no change of the clocks skips it, so none of the days between them is left out.
func lastDays(now time.Time, days int) (start, end time.Time) {
	end = time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())

	return end.AddDate(0, 0, -(days - 1)), end
}

// HistoryAction reads and caches what Connect's range endpoints return.
type HistoryAction struct {
	account OpenAccount
	saving  *sync.Mutex // one call at a time adds its days to the cache file
}

// Run returns one row per day for up to a year from Connect's range
// endpoints (steps, resting heart rate, stress, body battery, sleep). Each of
// them accepts at most 28 days per request, so the span is fetched in 28-day
// windows, a few at a time, and days older than two days are cached on disk.
// Calories and intensity minutes are not available this way.
func (a HistoryAction) Run(ctx context.Context, days int) ([]DailyHealth, error) {
	c := newAccountReader(a.account())

	if days < 1 {
		days = 30
	}

	if days > 366 {
		days = 366
	}

	dn, err := c.displayName(ctx)
	if err != nil {
		return nil, err
	}

	start, end := lastDays(time.Now(), days)
	cachePath := c.historyCachePath(dn)
	cache := loadHistoryCache(cachePath)
	final := end.AddDate(0, 0, -2).Format(time.DateOnly) // the two newest days are always read again
	h := &historyBuild{displayName: dn, byDate: map[string]*DailyHealth{}, cached: map[string]bool{}}

	var wg sync.WaitGroup

	sem := make(chan struct{}, 6)

	for ws := start; !ws.After(end); ws = ws.AddDate(0, 0, historyWindow) {
		we := ws.AddDate(0, 0, historyWindow-1)
		if we.After(end) {
			we = end
		}

		if h.cachedWindow(cache, ws, we) {
			continue
		}

		c.fetchWindow(ctx, &wg, sem, h, ws.Format(time.DateOnly), we.Format(time.DateOnly))
	}

	wg.Wait()

	if len(h.byDate) == 0 && h.first != nil {
		return nil, h.first
	}

	out := h.rows(cache, start, end, final)

	a.saving.Lock()
	defer a.saving.Unlock()

	latest := loadHistoryCache(cachePath) // another call may have added days meanwhile
	maps.Copy(latest, cache)
	saveHistoryCache(cachePath, latest)

	return out, nil
}

// fetchWindow starts the five range fetches of one window, bounded by sem.
func (c *accountReader) fetchWindow(ctx context.Context, wg *sync.WaitGroup, sem chan struct{}, h *historyBuild, from, to string) {
	fetches := []struct {
		what string
		fn   historyFetch
	}{
		{"steps", c.fetchSteps},
		{"resting heart rate", c.fetchRestingHR},
		{"stress", c.fetchStress},
		{"body battery", c.fetchBodyBattery},
		{"sleep", c.fetchSleep},
	}

	for _, f := range fetches {
		wg.Go(func() {
			if !acquire(ctx, sem) {
				h.fail(from, to, f.what, ctx.Err())

				return
			}

			defer func() { <-sem }()

			if err := f.fn(ctx, h, from, to); err != nil {
				h.fail(from, to, f.what, err)
			}
		})
	}
}

// measured is nil for 0 or less, which the range endpoints send for a day they
// have no value of.
func measured(value int) *int {
	if value <= 0 {
		return nil
	}

	return &value
}

func (c *accountReader) fetchSteps(ctx context.Context, h *historyBuild, from, to string) error {
	var steps []struct {
		CalendarDate  string `json:"calendarDate"`
		TotalSteps    int    `json:"totalSteps"`
		TotalDistance *int   `json:"totalDistance"`
		StepGoal      int    `json:"stepGoal"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/usersummary-service/stats/steps/daily/%s/%s", from, to), &steps); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, d := range steps {
		r := h.row(d.CalendarDate)
		r.Steps, r.StepGoal = measured(d.TotalSteps), measured(d.StepGoal)

		if r.Steps != nil {
			r.DistanceM = d.TotalDistance
		}
	}

	return nil
}

func (c *accountReader) fetchRestingHR(ctx context.Context, h *historyBuild, from, to string) error {
	var rhr struct {
		AllMetrics struct {
			MetricsMap map[string][]struct {
				Value        float64 `json:"value"`
				CalendarDate string  `json:"calendarDate"`
			} `json:"metricsMap"`
		} `json:"allMetrics"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/userstats-service/wellness/daily/%s?fromDate=%s&untilDate=%s&metricId=60", h.displayName, from, to), &rhr); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, d := range rhr.AllMetrics.MetricsMap["WELLNESS_RESTING_HEART_RATE"] {
		h.row(d.CalendarDate).RestingHR = measured(int(d.Value))
	}

	return nil
}

func (c *accountReader) fetchStress(ctx context.Context, h *historyBuild, from, to string) error {
	var stress []struct {
		CalendarDate string `json:"calendarDate"`
		Values       struct {
			OverallStressLevel int `json:"overallStressLevel"`
		} `json:"values"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/usersummary-service/stats/stress/daily/%s/%s", from, to), &stress); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, d := range stress {
		h.row(d.CalendarDate).AvgStress = measured(d.Values.OverallStressLevel)
	}

	return nil
}

func (c *accountReader) fetchBodyBattery(ctx context.Context, h *historyBuild, from, to string) error {
	var bb []struct {
		Date   string `json:"date"`
		Values []any  `json:"bodyBatteryValuesArray"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/wellness-service/wellness/bodyBattery/reports/daily?startDate=%s&endDate=%s", from, to), &bb); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, d := range bb {
		if level := pairs(d.Values, 1).span(); level != nil {
			r := h.row(d.Date)
			r.BodyBatteryLow, r.BodyBatteryHigh = new(int(level.Lowest)), new(int(level.Highest))
		}
	}

	return nil
}

func (c *accountReader) fetchSleep(ctx context.Context, h *historyBuild, from, to string) error {
	var sl struct {
		IndividualStats []struct {
			CalendarDate string `json:"calendarDate"`
			Values       struct {
				TotalSleepTimeInSeconds int `json:"totalSleepTimeInSeconds"`
			} `json:"values"`
		} `json:"individualStats"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/sleep-service/stats/sleep/daily/%s/%s", from, to), &sl); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, d := range sl.IndividualStats {
		h.row(d.CalendarDate).SleepSec = measured(d.Values.TotalSleepTimeInSeconds)
	}

	return nil
}

// historyCachePath names the cache of one account, so a later sign-in with
// another account does not read the previous account's days.
func (c *accountReader) historyCachePath(displayName string) string {
	sum := sha256.Sum256([]byte(displayName))

	return filepath.Join(c.cacheDir, "days-"+hex.EncodeToString(sum[:4])+".json")
}

func loadHistoryCache(path string) map[string]DailyHealth {
	m := map[string]DailyHealth{}

	b, err := os.ReadFile(path) //nolint:gosec // cache path built from the configured cache directory
	if err == nil {
		_ = json.Unmarshal(b, &m)
	}

	return m
}

// saveHistoryCache ignores an error: the days are then fetched again.
func saveHistoryCache(path string, m map[string]DailyHealth) {
	if b, err := json.Marshal(m); err == nil {
		_ = hostfile.WriteFile(path, b)
	}
}

// Extras is the rest of what Garmin Connect knows: fitness metrics,
// personal records, badges and weight.
type Extras struct {
	VO2Max         float64          `json:"vo2max,omitempty"`
	VO2MaxDate     string           `json:"vo2maxDate,omitempty"`
	FitnessAge     float64          `json:"fitnessAge,omitempty"`
	ChronologicalA int              `json:"chronologicalAge,omitempty"`
	HRV            *HRVStatus       `json:"hrv,omitempty"`
	Records        []PersonalRecord `json:"records,omitzero"` // missing when the part was not asked for or not read
	Badges         []Badge          `json:"badges,omitzero"`
	Weight         []WeightEntry    `json:"weight,omitzero"`
	Errors         []string         `json:"errors,omitempty"`
}

// HRVStatus is the nightly heart-rate-variability summary in ms. An average is
// missing when Connect has none, as after a night without the watch.
type HRVStatus struct {
	Date      string `json:"date"`
	WeeklyAvg int    `json:"weeklyAvg,omitempty"`
	LastNight int    `json:"lastNight,omitempty"`
	Status    string `json:"status"`
}

// PersonalRecord is one of Connect's personal records.
type PersonalRecord struct {
	TypeID       int     `json:"typeId"`
	Label        string  `json:"label"`
	Value        float64 `json:"value"`
	Display      string  `json:"display"`
	Date         string  `json:"date"`
	ActivityID   int64   `json:"activityId,omitempty"`
	ActivityType string  `json:"activityType,omitempty"`
}

// Badge is an earned Connect badge.
type Badge struct {
	Name   string `json:"name"`
	Key    string `json:"key"`
	Date   string `json:"date"`
	Points int    `json:"points"`
	Count  int    `json:"count"`
}

// WeightEntry is one weigh-in.
type WeightEntry struct {
	Date    string  `json:"date"`
	Kg      float64 `json:"kg"`
	BMI     float64 `json:"bmi,omitempty"`
	BodyFat float64 `json:"bodyFat,omitempty"`
	Source  string  `json:"source,omitempty"`
}

// Known Connect record type labels; unknown types retain their numeric id.
var recordLabels = map[int]string{
	1: "1 km run", 2: "1 mile run", 3: "5 km run", 4: "10 km run", 5: "Half marathon", 6: "Marathon",
	7: "Longest run", 8: "Longest ride", 12: "Most steps in a day", 13: "Most steps in a week", 14: "Most steps in a month", 15: "Longest goal streak",
}

func formatRecord(typeID int, v float64) string {
	switch {
	case typeID >= 1 && typeID <= 6:
		return FormatDuration(v)
	case typeID == 7 || typeID == 8:
		return fmt.Sprintf("%.2f km", v/1000)
	case typeID >= 12 && typeID <= 14:
		return fmt.Sprintf("%d steps", int(v))
	case typeID == 15:
		return fmt.Sprintf("%d days", int(v))
	}

	return fmt.Sprintf("%g", v)
}

// FormatDuration renders seconds as m:ss or h:mm:ss, rounded to the second.
func FormatDuration(sec float64) string {
	s := int(sec + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}

	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ExtrasAction reads optional fitness metrics, records, badges and weight.
type ExtrasAction struct{ account OpenAccount }

// Parts of Extras.
const (
	ExtrasFitness = "fitness" // VO2 max, fitness age and heart rate variability
	ExtrasRecords = "records"
	ExtrasBadges  = "badges"
	ExtrasWeight  = "weight" // weigh-ins of the last year
)

// AllExtras are the parts in the order they are read.
var AllExtras = []string{ExtrasFitness, ExtrasRecords, ExtrasBadges, ExtrasWeight}

// Run reads the given parts. One that fails is named in the result's errors.
func (a ExtrasAction) Run(ctx context.Context, parts ...string) (*Extras, error) {
	for _, part := range parts {
		if !slices.Contains(AllExtras, part) {
			return nil, refusal.Invalidf("no part %q; parts are %s", part, strings.Join(AllExtras, ", "))
		}
	}

	c := newAccountReader(a.account())

	dn, err := c.displayName(ctx)
	if err != nil {
		return nil, err
	}

	x := &Extras{}
	today := time.Now().Format(time.DateOnly)

	for _, part := range AllExtras {
		if !slices.Contains(parts, part) {
			continue
		}

		switch part {
		case ExtrasFitness:
			c.fetchFitnessMetrics(ctx, x, today)
		case ExtrasRecords:
			c.fetchRecords(ctx, x, dn)
		case ExtrasBadges:
			c.fetchBadges(ctx, x)
		case ExtrasWeight:
			c.fetchWeight(ctx, x, today)
		}
	}

	return x, nil
}

// fetchFitnessMetrics fills VO2 max, fitness age and HRV status.
func (c *accountReader) fetchFitnessMetrics(ctx context.Context, x *Extras, today string) {
	var mm []struct {
		Generic *struct {
			CalendarDate string  `json:"calendarDate"`
			VO2Max       float64 `json:"vo2MaxPreciseValue"`
		} `json:"generic"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/metrics-service/metrics/maxmet/daily/%s/%s", time.Now().AddDate(0, 0, -60).Format(time.DateOnly), today), &mm); err != nil {
		x.Errors = append(x.Errors, "VO2 max: "+err.Error())
	}

	for _, m := range mm {
		if m.Generic != nil && m.Generic.VO2Max > 0 {
			x.VO2Max, x.VO2MaxDate = m.Generic.VO2Max, m.Generic.CalendarDate
		}
	}

	var fa struct {
		ChronologicalAge int     `json:"chronologicalAge"`
		FitnessAge       float64 `json:"fitnessAge"`
	}
	if err := c.gc.GetJSON(ctx, "/fitnessage-service/fitnessage/"+today, &fa); err != nil {
		x.Errors = append(x.Errors, "fitness age: "+err.Error())
	} else {
		x.FitnessAge, x.ChronologicalA = fa.FitnessAge, fa.ChronologicalAge
	}

	var hrv struct {
		Summary *struct {
			CalendarDate string `json:"calendarDate"`
			WeeklyAvg    int    `json:"weeklyAvg"`
			LastNightAvg int    `json:"lastNightAvg"`
			Status       string `json:"status"`
		} `json:"hrvSummary"`
	}
	if err := c.gc.GetJSON(ctx, "/hrv-service/hrv/"+today, &hrv); err != nil {
		x.Errors = append(x.Errors, "HRV: "+err.Error())
	} else if hrv.Summary != nil {
		x.HRV = &HRVStatus{Date: hrv.Summary.CalendarDate, WeeklyAvg: hrv.Summary.WeeklyAvg, LastNight: hrv.Summary.LastNightAvg, Status: hrv.Summary.Status}
	}
}

// fetchRecords fills the personal records, sorted by type.
func (c *accountReader) fetchRecords(ctx context.Context, x *Extras, dn string) {
	var prs []struct {
		TypeID       int     `json:"typeId"`
		Value        float64 `json:"value"`
		ActivityID   int64   `json:"activityId"`
		ActivityType string  `json:"activityType"`
		When         string  `json:"prStartTimeGmtFormatted"`
		ActStart     string  `json:"actStartDateTimeInGMTFormatted"`
	}
	if err := c.gc.GetJSON(ctx, "/personalrecord-service/personalrecord/prs/"+dn, &prs); err != nil {
		x.Errors = append(x.Errors, "records: "+err.Error())

		return
	}

	x.Records = make([]PersonalRecord, 0, len(prs))

	for _, p := range prs {
		if p.Value == 0 {
			continue
		}

		label, ok := recordLabels[p.TypeID]
		if !ok {
			label = fmt.Sprintf("Record type %d", p.TypeID)
			if p.ActivityType != "" {
				label = fmt.Sprintf("%s record (type %d)", titleCase(p.ActivityType), p.TypeID)
			}
		}

		when := p.When
		if when == "" {
			when = p.ActStart
		}

		x.Records = append(x.Records, PersonalRecord{TypeID: p.TypeID, Label: label, Value: p.Value, Display: formatRecord(p.TypeID, p.Value), Date: datePart(when), ActivityID: p.ActivityID, ActivityType: p.ActivityType})
	}

	sort.Slice(x.Records, func(i, j int) bool { return x.Records[i].TypeID < x.Records[j].TypeID })
}

// fetchBadges fills the earned badges, newest first.
func (c *accountReader) fetchBadges(ctx context.Context, x *Extras) {
	var badges []struct {
		Name   string `json:"badgeName"`
		Key    string `json:"badgeKey"`
		Earned string `json:"badgeEarnedDate"`
		Points int    `json:"badgePoints"`
		Number int    `json:"badgeEarnedNumber"`
	}
	if err := c.gc.GetJSON(ctx, "/badge-service/badge/earned", &badges); err != nil {
		x.Errors = append(x.Errors, "badges: "+err.Error())

		return
	}

	x.Badges = make([]Badge, 0, len(badges))

	for _, b := range badges {
		x.Badges = append(x.Badges, Badge{Name: b.Name, Key: b.Key, Date: datePart(b.Earned), Points: b.Points, Count: b.Number})
	}

	sort.Slice(x.Badges, func(i, j int) bool { return x.Badges[i].Date > x.Badges[j].Date })
}

// fetchWeight fills a year of weigh-ins, oldest first.
func (c *accountReader) fetchWeight(ctx context.Context, x *Extras, today string) {
	var wr struct {
		List []struct {
			CalendarDate string  `json:"calendarDate"`
			Weight       float64 `json:"weight"`
			BMI          float64 `json:"bmi"`
			BodyFat      float64 `json:"bodyFat"`
			SourceType   string  `json:"sourceType"`
		} `json:"dateWeightList"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/weight-service/weight/dateRange?startDate=%s&endDate=%s", time.Now().AddDate(-1, 0, 0).Format(time.DateOnly), today), &wr); err != nil {
		x.Errors = append(x.Errors, "weight: "+err.Error())

		return
	}

	x.Weight = make([]WeightEntry, 0, len(wr.List))

	for _, w := range wr.List {
		kg := w.Weight
		if kg > 1000 { // grams
			kg /= 1000
		}

		x.Weight = append(x.Weight, WeightEntry{Date: w.CalendarDate, Kg: kg, BMI: w.BMI, BodyFat: w.BodyFat, Source: w.SourceType})
	}

	sort.Slice(x.Weight, func(i, j int) bool { return x.Weight[i].Date < x.Weight[j].Date })
}

// datePart keeps the YYYY-MM-DD of a Connect timestamp.
func datePart(ts string) string {
	if len(ts) >= len(time.DateOnly) {
		return ts[:len(time.DateOnly)]
	}

	return ts
}

// LogWeightAction records one manual weigh-in.
type LogWeightAction struct{ account OpenAccount }

// Run takes kilograms and sends the weigh-in once.
func (a LogWeightAction) Run(ctx context.Context, kg float64, when time.Time) error {
	if kg < 20 || kg > 400 {
		return refusal.Invalidf("weight %.1f kg is out of range", kg)
	}

	if when.IsZero() {
		when = time.Now()
	}

	body := map[string]any{
		"dateTimestamp": when.Format("2006-01-02T15:04:05.00"),
		"gmtTimestamp":  when.UTC().Format("2006-01-02T15:04:05.00"),
		"unitKey":       "kg",
		"sourceType":    "MANUAL",
		"value":         kg,
	}

	return a.account().Client.SendJSON(ctx, http.MethodPost, "/weight-service/user-weight", body, nil)
}

// titleCase upper-cases the first letter of every word and lower-cases the
// rest; underscores count as word breaks ("trail_running" -> "Trail Running").
func titleCase(s string) string {
	var b strings.Builder

	startWord := true

	for _, r := range strings.ReplaceAll(s, "_", " ") {
		switch {
		case unicode.IsSpace(r):
			startWord = true

			b.WriteRune(r)
		case startWord:
			startWord = false

			b.WriteRune(unicode.ToUpper(r))
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}

	return b.String()
}
