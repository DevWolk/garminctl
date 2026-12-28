package health

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Analysis bounds and defaults.
const (
	connectPages       = 10
	restHRDays         = 7
	maxStrengthConnect = 20
	loadWarmupDays     = 120

	DefaultLoadDays    = 42
	DefaultVolumeCount = 4
	DefaultSimilar     = 10
)

// Analyst gathers the activity history and the inputs the analysis needs.
// Lease runs a function with the watch held; the history itself comes from
// the shared ActivityCoordinator, which takes its own lease.
type Analyst struct {
	Activities *ActivityCoordinator
	Profile    *fit.Profile
	Lease      func(context.Context, func(context.Context, *watchsession.Session) error) error
	AccessFor  func(*watchsession.Session) AccountAccess
	// Wait decodes every watch file before answering; otherwise files still
	// decoding are counted in Pending.
	Wait bool
}

// HistoryQuery narrows the activity history; an empty field does not narrow.
type HistoryQuery struct {
	Sport    string    // sport or sub-sport
	From, To time.Time // local days, To exclusive, as DayRange returns them
	Limit    int       // how many of the newest
	Connect  bool      // add Garmin Connect's activities
}

// History returns the activities that match the query, newest first.
func (a Analyst) History(ctx context.Context, q HistoryQuery) (*ActivityHistory, error) {
	h, err := a.history(ctx, q.Connect, q.From)
	if err != nil {
		return nil, err
	}

	h.filter(q.Sport, q.From, q.To, q.Limit)

	return h, nil
}

// history reads the watch history and, with connect, Garmin Connect's
// activities that start on or after from (any when zero). A Connect failure is
// kept in Errors.
func (a Analyst) history(ctx context.Context, connect bool, from time.Time) (*ActivityHistory, error) {
	h, err := a.Activities.History(ctx, a.Wait)
	if err != nil || !connect {
		return h, err
	}

	err = a.Lease(ctx, func(ctx context.Context, sess *watchsession.Session) error {
		acts, err := ConnectHistory(ctx, a.AccessFor(sess), from, time.Time{}, connectPages)
		h.MergeConnect(acts)

		return err
	})
	if err != nil {
		h.Errors = append(h.Errors, "Garmin Connect: "+err.Error())
	}

	return h, nil
}

// CompareFiles compares 2 to 5 activities of the history by file (connect:ID
// for Garmin Connect).
func (a Analyst) CompareFiles(ctx context.Context, files []string) (*Comparison, error) {
	h, err := a.history(ctx, HasConnect(files), time.Time{})
	if err != nil {
		return nil, err
	}

	acts, missing := h.Find(files)
	if len(missing) > 0 {
		return nil, fmt.Errorf("not in the activity history: %v", missing)
	}

	return Compare(acts)
}

// SimilarReport is an activity and the ones like it.
type SimilarReport struct {
	Target  ActivitySummary `json:"target"`
	Similar []Similar       `json:"similar"`
}

// SimilarTo finds up to limit activities like file (default 10).
func (a Analyst) SimilarTo(ctx context.Context, file string, limit int, connect bool) (*SimilarReport, error) {
	h, err := a.history(ctx, connect || HasConnect([]string{file}), time.Time{})
	if err != nil {
		return nil, err
	}

	target, missing := h.Find([]string{file})
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s is not in the activity history", file)
	}

	if limit <= 0 {
		limit = DefaultSimilar
	}

	return &SimilarReport{Target: target[0], Similar: FindSimilar(target[0], h.Summaries(), limit)}, nil
}

// VolumeReport is the training volume per period.
type VolumeReport struct {
	Periods []VolumePeriod `json:"periods"`
	Pending int            `json:"pending,omitempty"` // watch files not decoded yet
}

// TrainingVolume sums the history per period; to (exclusive, from DayRange)
// defaults to today and count to 4.
func (a Analyst) TrainingVolume(ctx context.Context, period string, from, to time.Time, count int, connect bool) (*VolumeReport, error) {
	end := time.Now()
	if !to.IsZero() {
		end = to.AddDate(0, 0, -1)
	}

	if count <= 0 {
		count = DefaultVolumeCount
	}

	h, err := a.history(ctx, connect, time.Time{})
	if err != nil {
		return nil, err
	}

	periods, err := Volume(h.Summaries(), period, from, end, count)
	if err != nil {
		return nil, err
	}

	return &VolumeReport{Periods: periods, Pending: h.Pending}, nil
}

// TrainingLoad models fitness, fatigue and form for the last days (default
// 42), warming the model up on the 120 days before.
func (a Analyst) TrainingLoad(ctx context.Context, in LoadInputs, days int, connect bool) (*LoadModel, error) {
	if days <= 0 {
		days = DefaultLoadDays
	}

	now := time.Now()

	h, err := a.history(ctx, connect, now.AddDate(0, 0, -days-loadWarmupDays))
	if err != nil {
		return nil, err
	}

	acts := h.Summaries()

	in, err = a.LoadInputs(ctx, in, acts)
	if err != nil {
		return nil, err
	}

	return Load(acts, in, now, days)
}

// Effort reads every record of a watch activity and measures drift and climbs.
func (a Analyst) Effort(ctx context.Context, file string) (*Effort, error) {
	var out *Effort

	err := a.Lease(ctx, func(ctx context.Context, sess *watchsession.Session) error {
		var err error

		out, err = (EffortAction{Profile: a.Profile}).Run(ctx, sess, file)

		return err
	})

	return out, err
}

// LoadInputs fills the heart rates the caller left at 0: maximum from the
// highest in an activity, resting from the last 7 days in Garmin Connect.
func (a Analyst) LoadInputs(ctx context.Context, in LoadInputs, acts []ActivitySummary) (LoadInputs, error) {
	in.RestSource, in.MaxSource = "given", "given"

	if in.MaxHR <= 0 {
		in.MaxHR, in.MaxSource = HighestHR(acts), "highest in an activity"
	}

	if in.RestHR > 0 {
		return in, nil
	}

	in.RestSource = "Garmin Connect, last 7 days"

	err := a.Lease(ctx, func(ctx context.Context, sess *watchsession.Session) error {
		daily, err := (DailyAction{Access: a.AccessFor(sess)}).Run(ctx, restHRDays)
		in.RestHR = RestingHR(daily)

		return err
	})

	switch {
	case err != nil:
		return in, fmt.Errorf("resting heart rate from Garmin Connect: %w; pass the resting heart rate", err)
	case in.RestHR <= 0:
		return in, errors.New("no resting heart rate in Garmin Connect for the last 7 days; pass the resting heart rate")
	}

	return in, nil
}

// StrengthReport is the strength history of the activities read.
type StrengthReport struct {
	Exercises []ExerciseProgress `json:"exercises"`
	Workouts  int                `json:"workouts"`
	// Strength activities the watch deleted: only their summary is kept.
	WithoutSets int      `json:"withoutSets,omitempty"`
	Errors      []string `json:"errors,omitempty"`
}

// Strength reads the sets of every strength activity: Connect's (as edited,
// up to 20) when the history found it in Garmin Connect, else the watch file's.
func (a Analyst) Strength(ctx context.Context, exercise string, connect bool) (*StrengthReport, error) {
	h, err := a.history(ctx, connect, time.Time{})
	if err != nil {
		return nil, err
	}

	return a.strength(ctx, h, exercise)
}

func (a Analyst) strength(ctx context.Context, h *ActivityHistory, exercise string) (*StrengthReport, error) {
	out := &StrengthReport{Exercises: []ExerciseProgress{}, Errors: h.Errors}

	var workouts []StrengthWorkout

	err := a.Lease(ctx, func(ctx context.Context, sess *watchsession.Session) error {
		access := a.AccessFor(sess)
		connectRead := 0

		for _, e := range h.Activities {
			if !IsStrength(e.ActivitySummary) {
				continue
			}

			w := StrengthWorkout{Date: e.Start.Local().Format(time.DateOnly), Source: e.File}

			switch {
			case e.ConnectID != 0: // Connect keeps the sets as the user edited them
				if connectRead >= maxStrengthConnect {
					continue
				}

				connectRead++

				sets, err := ConnectSets(ctx, access, e.ConnectID)
				if err != nil {
					out.Errors = append(out.Errors, e.File+": "+err.Error())
					continue
				}

				w.Sets = sets
			case e.Source == "watch":
				d, err := (ReadActivityAction{Profile: a.Profile}).Run(ctx, sess, e.File, -1)
				if err != nil {
					out.Errors = append(out.Errors, e.File+": "+err.Error())
					continue
				}

				w.Sets = d.Sets
			default: // the watch deleted the file; only the summary is kept
				out.WithoutSets++
				continue
			}

			workouts = append(workouts, w)
		}

		return nil
	})
	if err != nil {
		return out, err
	}

	out.Workouts = len(workouts)
	out.Exercises = StrengthProgress(workouts, exercise)

	return out, nil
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
type EffortAction struct{ Profile *fit.Profile }

// Run reads the file and analyses it.
func (a EffortAction) Run(ctx context.Context, sess *watchsession.Session, file string) (*Effort, error) {
	d, err := ReadActivityAction(a).Run(ctx, sess, file, AllPoints)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	out := &Effort{Activity: d.ActivitySummary, Climbs: Climbs(d.Points), Points: len(d.Points)}

	if drift, err := CardiacDrift(d.Points); err != nil {
		out.DriftNote = err.Error()
	} else {
		out.Drift = drift
	}

	return out, nil
}
