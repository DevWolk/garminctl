package health

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// HistoryEntry is an activity the watch recorded, kept after the watch
// deleted its file, or one from Garmin Connect.
type HistoryEntry struct {
	ActivitySummary

	Source    string `json:"source"`              // watch, journal or connect
	ConnectID int64  `json:"connectId,omitempty"` // the same activity in Garmin Connect
}

// ActivityHistory is every known activity, newest first.
type ActivityHistory struct {
	Activities []HistoryEntry `json:"activities"`
	OnWatch    int            `json:"onWatch"`
	Journal    int            `json:"journal"` // kept from files the watch has deleted
	Connect    int            `json:"connect"`
	Pending    int            `json:"pending"` // watch files not decoded yet
	Errors     []string       `json:"errors,omitempty"`
}

// History returns the activities on the watch and the summaries garminctl
// kept of files the watch has since deleted.
func (c *ActivityCoordinator) History(ctx context.Context, wait bool) (*ActivityHistory, error) {
	list, err := c.Activities(ctx, wait)
	if err != nil {
		return nil, err
	}

	activityCacheMu.Lock()
	cache := loadActivityCache(list.cachePath)
	activityCacheMu.Unlock()

	on := map[string]bool{}
	out := &ActivityHistory{Activities: []HistoryEntry{}, Pending: list.Pending}

	for _, a := range list.Activities {
		on[a.File] = true
		out.Activities = append(out.Activities, HistoryEntry{ActivitySummary: a, Source: "watch"})
	}

	for name, a := range cache.Entries {
		if !on[name] {
			out.Activities = append(out.Activities, HistoryEntry{ActivitySummary: a, Source: "journal"})
			out.Journal++
		}
	}

	out.OnWatch = len(list.Activities)
	sortHistory(out.Activities)

	return out, nil
}

func sortHistory(h []HistoryEntry) {
	slices.SortStableFunc(h, func(a, b HistoryEntry) int { return b.Start.Compare(a.Start) })
}

// FIT sport names and the active set type.
const (
	sportRunning  = "running"
	sportWalking  = "walking"
	sportCycling  = "cycling"
	sportTraining = "training"
	setTypeActive = "ACTIVE"
)

// Connect activity types and the FIT sport names the watch uses for them.
var connectSports = map[string]string{
	sportRunning: sportRunning, "treadmill_running": sportRunning, "trail_running": sportRunning, "track_running": sportRunning,
	sportWalking: sportWalking, "casual_walking": sportWalking, "speed_walking": sportWalking, "hiking": "hiking",
	sportCycling: sportCycling, "road_biking": sportCycling, "mountain_biking": sportCycling, "indoor_cycling": sportCycling,
	"lap_swimming": "swimming", "open_water_swimming": "swimming",
	"strength_training": sportTraining, "indoor_cardio": sportTraining, "hiit": "hiit", "yoga": sportTraining, "pilates": sportTraining,
	"boxing": "boxing",
}

// connectSummary turns a Connect activity into the watch's summary shape.
func connectSummary(a ConnectActivity) HistoryEntry {
	start, err := time.ParseInLocation(time.DateTime, a.StartGMT, time.UTC)
	if err != nil {
		start, _ = time.ParseInLocation(time.DateTime, a.Start, time.Local)
	}

	sport := connectSports[a.Type]

	if sport == "" {
		sport = a.Type
	}

	return HistoryEntry{
		File: ConnectPrefix + strconv.FormatInt(a.ID, 10), Sport: sport, SubSport: a.Type, Start: start,
		Timer: a.DurationSec, Elapsed: a.DurationSec, Distance: a.DistanceM,
		Calories: int(a.Calories), AvgHR: int(a.AvgHR), MaxHR: int(a.MaxHR),
		Source: "connect", ConnectID: a.ID,
	}
}

// MergeConnect adds Connect activities the history lacks. An activity that
// starts within two minutes of one already there is the same one.
func (h *ActivityHistory) MergeConnect(acts []ConnectActivity) {
	for _, a := range acts {
		e := connectSummary(a)
		if e.Start.IsZero() {
			continue
		}

		if i := h.same(e.Start); i >= 0 {
			if h.Activities[i].ConnectID == 0 {
				h.Activities[i].ConnectID = e.ConnectID
			}

			continue
		}

		h.Activities = append(h.Activities, e)
		h.Connect++
	}

	sortHistory(h.Activities)
}

const sameActivity = 2 * time.Minute

// same returns the index of the activity that started within 2 minutes of t,
// or -1.
func (h *ActivityHistory) same(t time.Time) int {
	return slices.IndexFunc(h.Activities, func(a HistoryEntry) bool {
		d := a.Start.Sub(t)
		return d < sameActivity && d > -sameActivity
	})
}

// Filter keeps activities of sport (any when empty) between from and to
// (local days, open when zero), at most limit (all when 0).
func (h *ActivityHistory) Filter(sport string, from, to time.Time, limit int) {
	h.Activities = slices.DeleteFunc(h.Activities, func(a HistoryEntry) bool {
		t := a.Start.Local()

		return (sport != "" && !strings.EqualFold(a.Sport, sport) && !strings.EqualFold(a.SubSport, sport)) ||
			(!from.IsZero() && t.Before(from)) || (!to.IsZero() && !t.Before(to))
	})

	if limit > 0 && len(h.Activities) > limit {
		h.Activities = h.Activities[:limit]
	}
}

// Summaries returns the plain summaries.
func (h *ActivityHistory) Summaries() []ActivitySummary {
	out := make([]ActivitySummary, len(h.Activities))
	for i, a := range h.Activities {
		out[i] = a.ActivitySummary
	}

	return out
}

// ConnectPrefix names a Garmin Connect activity in the history: connect:ID.
const ConnectPrefix = "connect:"

// HasConnect reports whether any file names a Garmin Connect activity.
func HasConnect(files []string) bool {
	return slices.ContainsFunc(files, func(f string) bool {
		return len(f) > len(ConnectPrefix) && strings.EqualFold(f[:len(ConnectPrefix)], ConnectPrefix)
	})
}

// Find returns the entries named by file (or connect:ID), in the given order.
func (h *ActivityHistory) Find(files []string) ([]ActivitySummary, []string) {
	var (
		out     []ActivitySummary
		missing []string
	)

	for _, f := range files {
		i := slices.IndexFunc(h.Activities, func(a HistoryEntry) bool { return strings.EqualFold(a.File, f) })
		if i < 0 {
			missing = append(missing, f)
			continue
		}

		out = append(out, h.Activities[i].ActivitySummary)
	}

	return out, missing
}

// ConnectHistory lists Connect activities between from and to, newest first,
// reading at most the given number of pages of 100.
func ConnectHistory(ctx context.Context, access AccountAccess, from, to time.Time, pages int) ([]ConnectActivity, error) {
	q := ConnectQuery{Limit: maxConnectActivities}
	if !from.IsZero() {
		q.From = from.Format(time.DateOnly)
	}

	if !to.IsZero() {
		q.To = to.Format(time.DateOnly)
	}

	var out []ConnectActivity

	for range max(pages, 1) {
		list, err := (ConnectActivitiesAction{Access: access}).Run(ctx, q)
		if err != nil {
			return out, err
		}

		out = append(out, list...)
		if len(list) < maxConnectActivities {
			break
		}

		q.Start += len(list)
	}

	return out, nil
}

// ConnectSets reads the strength sets Connect keeps for an activity, as
// CATEGORY/NAME exercises.
func ConnectSets(ctx context.Context, access AccountAccess, id int64) ([]StrengthSet, error) {
	d := &ConnectActivityDetail{}
	if err := (ConnectActivityAction{Access: access}).sets(ctx, fmt.Sprintf("/activity-service/activity/%d", id), d); err != nil {
		return nil, err
	}

	out := make([]StrengthSet, 0, len(d.Sets))

	for _, s := range d.Sets {
		if s.Type != setTypeActive {
			continue
		}

		name := s.Category
		if s.Exercise != "" {
			name += "/" + s.Exercise
		}

		out = append(out, StrengthSet{Exercise: name, Reps: s.Reps, WeightKg: s.WeightKg, DurationSec: s.DurationSec})
	}

	return out, nil
}

// IsStrength reports whether an activity is strength training.
func IsStrength(a ActivitySummary) bool {
	return strings.EqualFold(a.SubSport, "strengthTraining") || strings.EqualFold(a.SubSport, "strength_training") || strings.EqualFold(a.Sport, "strength_training")
}

// RestingHR averages the resting heart rate of the days that have one.
func RestingHR(days []DailyHealth) float64 {
	sum, n := 0, 0

	for _, d := range days {
		if d.Error == "" && d.RestingHR > 0 && !d.Lacks("restingHr") {
			sum += d.RestingHR
			n++
		}
	}

	if n == 0 {
		return 0
	}

	return math.Round(float64(sum) / float64(n))
}

// HighestHR is the highest maximum heart rate among the activities.
func HighestHR(acts []ActivitySummary) float64 {
	hr := 0

	for _, a := range acts {
		hr = max(hr, a.MaxHR)
	}

	return float64(hr)
}

// DayRange turns from and to days into [start of from, start of the day after
// to) in the local time zone; an empty day leaves that side open.
func DayRange(from, to string) (time.Time, time.Time, error) {
	var start, end time.Time

	if from != "" {
		d, err := time.ParseInLocation(time.DateOnly, from, time.Local)
		if err != nil {
			return start, end, fmt.Errorf("from %q is not a YYYY-MM-DD date", from)
		}

		start = d
	}

	if to != "" {
		d, err := time.ParseInLocation(time.DateOnly, to, time.Local)
		if err != nil {
			return start, end, fmt.Errorf("to %q is not a YYYY-MM-DD date", to)
		}

		end = d.AddDate(0, 0, 1)
	}

	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return start, end, errors.New("from is after to")
	}

	return start, end, nil
}
