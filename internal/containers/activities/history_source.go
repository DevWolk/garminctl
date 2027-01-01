package activities

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Where an activity of the history comes from.
const (
	sourceWatch   = "watch"
	sourceJournal = "journal"
	sourceConnect = "connect"
)

// HistoryEntry is an activity of the watch, of which the file or only the summary is at
// hand, or one from Garmin Connect.
type HistoryEntry struct {
	ActivitySummary

	Source    string `json:"source"`              // watch, journal or connect
	ConnectID int64  `json:"connectId,omitempty"` // the same activity in Garmin Connect
}

// ActivityHistory is every known activity, newest first.
type ActivityHistory struct {
	Coverage

	Activities []HistoryEntry `json:"activities"`
	Total      int            `json:"total"` // that match, also beyond the limit
	OnWatch    int            `json:"onWatch"`
	Journal    int            `json:"journal"` // kept on this computer, not read from the watch now
	Connect    int            `json:"connect"`
}

// Coverage says what an analysis is based on, and what it could not use.
type Coverage struct {
	BasedOn []string `json:"basedOn"`
	Pending int      `json:"pending,omitempty"` // watch files not decoded yet
	Errors  []string `json:"errors,omitempty"`
}

// lacks reports files the history does not have, and why it may lack them.
func (h *ActivityHistory) lacks(files []string) error {
	reasons := []string{"not in the activity history: " + strings.Join(files, ", ")}
	if h.Pending > 0 {
		reasons = append(reasons, fmt.Sprintf("%d watch files are not decoded yet", h.Pending))
	}

	return refusal.Missingf("%s", strings.Join(append(reasons, h.Errors...), "; "))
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

	out := &ActivityHistory{BasedOn: []string{"the watch"}, Pending: list.Pending, Activities: []HistoryEntry{}, OnWatch: len(list.Activities)}

	for _, a := range list.Activities {
		delete(cache.Entries, a.File)
		out.Activities = append(out.Activities, HistoryEntry{ActivitySummary: a, Source: sourceWatch})
	}

	out.addKept(cache)

	if out.Journal > 0 {
		out.BasedOn = append(out.BasedOn, keptHere)
	}

	return out, nil
}

// keptHere names the summaries of activities whose file is not read now.
const keptHere = "summaries kept on this computer"

// Kept returns the summaries of the watch that recorded last, without asking a watch. It
// is based on nothing when none are kept.
func (c *ActivityCoordinator) Kept() *ActivityHistory {
	out := &ActivityHistory{Activities: []HistoryEntry{}}

	files, _ := fs.Glob(os.DirFS(c.cache), fmt.Sprintf(cacheName, "*")) // the pattern is right
	for _, file := range files {
		activityCacheMu.Lock()
		cache := loadActivityCache(filepath.Join(c.cache, file))
		activityCacheMu.Unlock()

		h := &ActivityHistory{BasedOn: []string{keptHere}, Pending: cache.Pending}
		h.addKept(cache)

		if h.Journal > 0 && (out.Journal == 0 || h.Activities[0].Start.After(out.Activities[0].Start)) {
			out = h
		}
	}

	if out.Journal > 0 && !out.Activities[0].Start.IsZero() {
		out.BasedOn[0] += ", the newest of " + out.Activities[0].Start.Local().Format("2006-01-02 15:04")
	}

	return out
}

// addKept adds what the cache holds beside the files read from the watch.
func (h *ActivityHistory) addKept(cache activityCache) {
	for _, a := range cache.Entries {
		h.Activities = append(h.Activities, HistoryEntry{ActivitySummary: a.ActivitySummary, Source: sourceJournal})
	}

	h.Journal = len(cache.Entries)
	sortHistory(h.Activities)
}

func sortHistory(h []HistoryEntry) {
	slices.SortStableFunc(h, func(a, b HistoryEntry) int { return b.Start.Compare(a.Start) })
}

// setTypeActive marks a set with work in it, as opposed to rest.
const setTypeActive = "ACTIVE"

// connectSummary turns a Connect activity into the watch's summary shape.
func connectSummary(a ConnectActivity) HistoryEntry {
	start, err := time.ParseInLocation(time.DateTime, a.StartGMT, time.UTC)
	if err != nil {
		start, _ = time.ParseInLocation(time.DateTime, a.Start, time.Local)
	}

	sport := connectSport(a.Type)

	return HistoryEntry{
		File: connectFile(a.ID), Sport: sport.sport, SubSport: sport.sub, Start: start,
		Timer: a.DurationSec, Distance: a.DistanceM, Ascent: int(a.AscentM),
		Calories: int(a.Calories), AvgHR: int(a.AvgHR), MaxHR: int(a.MaxHR),
		Source: sourceConnect, ConnectID: a.ID,
	}
}

// MergeConnect adds the Connect activities that the history lacks. An activity of the watch
// and the one of Connect that started closest to it, less than two minutes away, are the
// same; every other one of Connect stands for itself.
func (h *ActivityHistory) MergeConnect(acts []ConnectActivity) {
	own := h.Activities
	same := map[int]HistoryEntry{} // by the index of the activity of the watch

	for _, a := range acts {
		e := connectSummary(a)
		if e.Start.IsZero() {
			continue
		}

		i := closest(own, e.Start)
		if i < 0 {
			h.addFromConnect(e)
			continue
		}

		start := own[i].Start
		other, taken := same[i]

		switch {
		case !taken:
			same[i] = e
		case e.Start.Sub(start).Abs() < other.Start.Sub(start).Abs():
			same[i] = e

			h.addFromConnect(other)
		default:
			h.addFromConnect(e)
		}
	}

	for i, e := range same {
		h.Activities[i].ConnectID = e.ConnectID
	}

	sortHistory(h.Activities)
}

func (h *ActivityHistory) addFromConnect(e HistoryEntry) {
	h.Activities = append(h.Activities, e)
	h.Connect++
}

const sameActivity = 2 * time.Minute

// closest returns the index of the activity that started closest to t, less than 2
// minutes from it, or -1.
func closest(activities []HistoryEntry, t time.Time) int {
	nearest, at := sameActivity, -1

	for i, a := range activities {
		if d := a.Start.Sub(t).Abs(); d < nearest {
			nearest, at = d, i
		}
	}

	return at
}

// filter keeps activities of sport (any when empty) between from and to
// (local days, open when zero), at most limit (all when 0).
func (h *ActivityHistory) filter(sport string, from, to time.Time, limit int) {
	h.Activities = slices.DeleteFunc(h.Activities, func(a HistoryEntry) bool {
		return (sport != "" && !a.isSport(sport)) || !a.within(from, to)
	})

	h.Total = len(h.Activities)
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

func connectFile(id int64) string { return ConnectPrefix + strconv.FormatInt(id, 10) }

// HasConnect reports whether any file names a Garmin Connect activity.
func HasConnect(files []string) bool {
	return slices.ContainsFunc(files, func(f string) bool {
		return len(f) > len(ConnectPrefix) && strings.EqualFold(f[:len(ConnectPrefix)], ConnectPrefix)
	})
}

// Find returns the entries named by file or connect:ID, in the given order. An activity of
// the watch answers to both names.
func (h *ActivityHistory) Find(files []string) ([]ActivitySummary, []string) {
	var (
		out     []ActivitySummary
		missing []string
	)

	for _, f := range files {
		i := slices.IndexFunc(h.Activities, func(a HistoryEntry) bool {
			return strings.EqualFold(a.File, f) || a.ConnectID != 0 && strings.EqualFold(connectFile(a.ConnectID), f)
		})
		if i < 0 {
			missing = append(missing, f)
			continue
		}

		out = append(out, h.Activities[i].ActivitySummary)
	}

	return out, missing
}

// ConnectHistory lists the Connect activities from the day of from to the day
// before to, newest first; a zero time does not narrow. With an error it returns
// what it had read, also when there may be more than it reads.
func ConnectHistory(ctx context.Context, account Account, from, to time.Time) ([]ConnectActivity, error) {
	q := ConnectQuery{Limit: maxConnectActivities}
	if !from.IsZero() {
		q.From = from.Format(time.DateOnly)
	}

	if !to.IsZero() {
		q.To = to.AddDate(0, 0, -1).Format(time.DateOnly)
	}

	var out []ConnectActivity

	for range connectPages {
		list, err := connectActivities(ctx, account, q)
		if err != nil {
			return out, err
		}

		out = append(out, list...)
		if len(list) < maxConnectActivities {
			return out, nil
		}

		q.Start += len(list)
	}

	return out, fmt.Errorf("only the newest %d activities were read; older ones are missing", len(out))
}

// ConnectSets reads the strength sets Connect keeps for an activity, as
// CATEGORY/NAME exercises.
func ConnectSets(ctx context.Context, account Account, id int64) ([]StrengthSet, error) {
	d := &ConnectActivityDetail{}
	if err := connectSets(ctx, account, fmt.Sprintf("/activity-service/activity/%d", id), d); err != nil {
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

// HighestHR is the highest maximum heart rate among the activities.
func HighestHR(acts []ActivitySummary) float64 {
	hr := 0

	for _, a := range acts {
		hr = max(hr, a.MaxHR)
	}

	return float64(hr)
}

// within reports whether the activity started in a range of DayRange. A file that
// cannot be read has no start and is in no range.
func (a ActivitySummary) within(from, to time.Time) bool {
	if from.IsZero() && to.IsZero() {
		return true
	}

	return !a.Start.IsZero() && !a.Start.Before(from) && (to.IsZero() || a.Start.Before(to))
}

// DayRange turns from and to days into [start of from, start of the day after
// to) in the local time zone; an empty day leaves that side open.
func DayRange(from, to string) (time.Time, time.Time, error) {
	var start, end time.Time

	if from != "" {
		d, err := time.ParseInLocation(time.DateOnly, from, time.Local)
		if err != nil {
			return start, end, refusal.Invalidf("from %q is not a YYYY-MM-DD date", from)
		}

		start = d
	}

	if to != "" {
		d, err := time.ParseInLocation(time.DateOnly, to, time.Local)
		if err != nil {
			return start, end, refusal.Invalidf("to %q is not a YYYY-MM-DD date", to)
		}

		end = d.AddDate(0, 0, 1)
	}

	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return start, end, refusal.Invalidf("from is after to")
	}

	return start, end, nil
}
