package health

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Analysis bounds and defaults.
const (
	connectPages       = 10 // of 100 activities, a request each
	restHRDays         = 7
	maxStrengthConnect = 20
	loadWarmupDays     = 120

	DefaultLoadDays    = 42
	DefaultVolumeCount = 4
	DefaultSimilar     = 10
)

// historyTask gathers the activity history and the inputs the analysis needs.
// The watch's part comes from the shared ActivityCoordinator, which borrows the
// watch itself; watch is for what an analysis reads beside it.
type historyTask struct {
	jobs    *ActivityCoordinator
	watch   *watchsession.Manager
	account OpenAccount
	wait    bool
}

// HistoryQuery narrows the activity history; an empty field does not narrow.
type HistoryQuery struct {
	Sport    string    // sport or sub-sport of the watch, or Garmin Connect activity type
	From, To time.Time // local days, To exclusive, as DayRange returns them
	Limit    int       // how many of the newest
	Connect  bool      // add Garmin Connect's activities
}

// ActivityHistoryAction lists every activity garminctl has seen.
type ActivityHistoryAction struct{ history historyTask }

// Run returns the activities that match the query, newest first.
func (a ActivityHistoryAction) Run(ctx context.Context, q HistoryQuery) (*ActivityHistory, error) {
	h, err := a.history.run(ctx, q.Connect, q.From, q.To)
	if err != nil {
		return nil, err
	}

	h.filter(q.Sport, q.From, q.To, q.Limit)

	return h, nil
}

// run reads the watch history and, with connect, Garmin Connect's activities
// between from and to as ConnectHistory takes them. A Connect failure is kept in
// Errors.
func (s historyTask) run(ctx context.Context, connect bool, from, to time.Time) (*ActivityHistory, error) {
	h, err := s.jobs.History(ctx, s.wait)
	if err != nil || !connect {
		return h, err
	}

	acts, err := ConnectHistory(ctx, s.account(), from, to)
	h.MergeConnect(acts)

	if err != nil {
		h.Errors = append(h.Errors, "Garmin Connect: "+err.Error())
	}

	return h, nil
}

// CompareActivitiesAction puts activities of the history side by side.
type CompareActivitiesAction struct{ history historyTask }

// Run compares 2 to 5 activities by file (connect:ID for Garmin Connect).
func (a CompareActivitiesAction) Run(ctx context.Context, files []string) (*Comparison, error) {
	if len(files) < 2 || len(files) > 5 {
		return nil, refusal.Invalidf("compare 2 to 5 activities")
	}

	h, err := a.history.run(ctx, HasConnect(files), time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}

	acts, missing := h.Find(files)
	if len(missing) > 0 {
		return nil, h.lacks(missing)
	}

	return Compare(acts), nil
}

// SimilarReport is an activity and the ones like it.
type SimilarReport struct {
	Coverage

	Target  ActivitySummary `json:"target"`
	Similar []Similar       `json:"similar"`
}

// SimilarActivitiesAction finds activities like one of the history.
type SimilarActivitiesAction struct{ history historyTask }

// Run finds up to limit activities like file (default 10).
func (a SimilarActivitiesAction) Run(ctx context.Context, file string, limit int, connect bool) (*SimilarReport, error) {
	h, err := a.history.run(ctx, connect || HasConnect([]string{file}), time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}

	target, missing := h.Find([]string{file})
	if len(missing) > 0 {
		return nil, h.lacks(missing)
	}

	if limit <= 0 {
		limit = DefaultSimilar
	}

	return &SimilarReport{Coverage: h.coverage(), Target: target[0], Similar: FindSimilar(target[0], h.Summaries(), limit)}, nil
}

// VolumeReport is the training volume per period.
type VolumeReport struct {
	Coverage

	Periods []VolumePeriod `json:"periods"`
}

// TrainingVolumeAction sums the history per period.
type TrainingVolumeAction struct{ history historyTask }

// Run takes to as DayRange returns it, exclusive; it defaults to today and count
// to 4.
func (a TrainingVolumeAction) Run(ctx context.Context, period string, from, to time.Time, count int, connect bool) (*VolumeReport, error) {
	end := time.Now()
	if !to.IsZero() {
		end = to.AddDate(0, 0, -1)
	}

	if count <= 0 {
		count = DefaultVolumeCount
	}

	bounds, err := volumeBounds(period, from, end, count)
	if err != nil {
		return nil, err
	}

	h, err := a.history.run(ctx, connect, bounds[len(bounds)-1][0], bounds[0][1])
	if err != nil {
		return nil, err
	}

	periods, err := Volume(h.Summaries(), period, from, end, count)
	if err != nil {
		return nil, err
	}

	return &VolumeReport{Coverage: h.coverage(), Periods: periods}, nil
}

// TrainingLoadAction models fitness, fatigue and form.
type TrainingLoadAction struct{ history historyTask }

// Run covers the last days (default 42) and warms the model up on the 120 days
// before.
func (a TrainingLoadAction) Run(ctx context.Context, in LoadInputs, days int, connect bool) (*LoadModel, error) {
	if days <= 0 {
		days = DefaultLoadDays
	}

	now := time.Now()

	h, err := a.history.run(ctx, connect, now.AddDate(0, 0, -days-loadWarmupDays), time.Time{})
	if err != nil {
		return nil, err
	}

	acts := h.Summaries()

	in, err = a.inputs(ctx, in, acts)
	if err != nil {
		return nil, err
	}

	model, err := Load(acts, in, now, days)
	if err != nil {
		return nil, err
	}

	model.Coverage = h.coverage()

	return model, nil
}

// inputs fills the heart rates the caller left at 0: maximum from the
// highest in an activity, resting from the last 7 days in Garmin Connect.
func (a TrainingLoadAction) inputs(ctx context.Context, in LoadInputs, acts []ActivitySummary) (LoadInputs, error) {
	in.RestSource, in.MaxSource = "given", "given"

	if in.MaxHR <= 0 {
		in.MaxHR, in.MaxSource = HighestHR(acts), "highest in an activity"
	}

	if in.MaxHR <= 0 && in.ThresholdHR <= 0 {
		return in, errors.New("no activity has a heart rate; pass the maximum heart rate")
	}

	if in.RestHR > 0 {
		return in, nil
	}

	in.RestSource = "Garmin Connect, last 7 days"

	daily, err := dailyHealth(ctx, newAccountReader(a.history.account()), restHRDays)
	in.RestHR = RestingHR(daily)
	failed := slices.IndexFunc(daily, func(d DailyHealth) bool { return d.Error != "" })

	switch {
	case err != nil:
		return in, fmt.Errorf("resting heart rate from Garmin Connect: %w; pass the resting heart rate", err)
	case in.RestHR <= 0 && failed >= 0:
		return in, fmt.Errorf("resting heart rate from Garmin Connect: %s; pass the resting heart rate", daily[failed].Error)
	case in.RestHR <= 0:
		return in, errors.New("no resting heart rate in Garmin Connect for the last 7 days; pass the resting heart rate")
	}

	return in, nil
}

// StrengthReport is the strength history of the activities read.
type StrengthReport struct {
	Coverage

	Exercises []ExerciseProgress `json:"exercises"`
	Workouts  int                `json:"workouts"`
	// Strength activities the watch deleted: only their summary is kept.
	WithoutSets int `json:"withoutSets,omitempty"`
	// Older workouts that only Garmin Connect holds, beyond the 20 read.
	NotRead int `json:"notRead,omitempty"`
}

// StrengthAction follows the strength exercises through the history.
type StrengthAction struct {
	history historyTask
	profile *fit.Profile
}

// Run reads the sets of every strength activity: Connect's (as edited, of the 20
// newest) when the history found it in Garmin Connect, else the watch file's.
func (a StrengthAction) Run(ctx context.Context, exercise string, connect bool) (*StrengthReport, error) {
	h, err := a.history.run(ctx, connect, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}

	return a.report(ctx, h, exercise)
}

func (a StrengthAction) report(ctx context.Context, h *ActivityHistory, exercise string) (*StrengthReport, error) {
	out := &StrengthReport{Coverage: h.coverage(), Exercises: []ExerciseProgress{}}

	var workouts []StrengthWorkout

	connectRead := 0

	for _, e := range h.Activities {
		if !IsStrength(e.ActivitySummary) {
			continue
		}

		w := StrengthWorkout{Date: e.Start.Local().Format(time.DateOnly), Source: e.File}

		var unread error

		switch {
		case e.ConnectID != 0 && connectRead < maxStrengthConnect: // Connect keeps the sets as the user edited them
			connectRead++
			w.Sets, unread = ConnectSets(ctx, a.history.account(), e.ConnectID)
		case e.Source == "watch":
			var err error
			if w.Sets, unread, err = a.watchSets(ctx, e.File); err != nil {
				return nil, err
			}
		case e.ConnectID != 0:
			out.NotRead++
			continue
		default: // the watch deleted the file; only the summary is kept
			out.WithoutSets++
			continue
		}

		if unread != nil {
			out.Errors = append(out.Errors, e.File+": "+unread.Error())
			continue
		}

		workouts = append(workouts, w)
	}

	out.Workouts = len(workouts)
	out.Exercises = StrengthProgress(workouts, exercise)

	return out, nil
}

// watchSets borrows the watch for one file. unread is about that file alone; err
// ends the report, because the watch gives no other file either.
func (a StrengthAction) watchSets(ctx context.Context, file string) (sets []StrengthSet, unread, err error) {
	sets, err = a.history.watch.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]StrengthSet, error) {
		d, failure := newActivityReader(a.profile, sess).Activity(ctx, file, 0)
		if failure != nil {
			unread = failure
			return nil, device.Lost(ctx, failure)
		}

		return d.Sets, nil
	})

	return sets, unread, err
}

// Effort is the drift and climbs of one activity.
type Effort struct {
	Activity  ActivitySummary `json:"activity"`
	Drift     *Drift          `json:"cardiacDrift,omitempty"`
	DriftNote string          `json:"cardiacDriftNote,omitempty"`
	Climbs    []Climb         `json:"climbs"`
	Points    int             `json:"points"`
}

// EffortAction reads every record of an activity on the watch and measures
// cardiac drift and climbs.
type EffortAction struct {
	profile *fit.Profile
	watch   *watchsession.Manager
}

// Run borrows the watch to read the file and analyses it.
func (a EffortAction) Run(ctx context.Context, file string) (*Effort, error) {
	d, err := a.watch.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*ActivityDetail, error) {
		d, err := newActivityReader(a.profile, sess).Activity(ctx, file, AllPoints)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}

		return d, nil
	})
	if err != nil {
		return nil, err
	}

	out := &Effort{Activity: d.ActivitySummary, Climbs: Climbs(d.Points), Points: len(d.Points)}

	if drift, err := CardiacDrift(d.Points); err != nil {
		out.DriftNote = err.Error()
	} else {
		out.Drift = drift
	}

	return out, nil
}
