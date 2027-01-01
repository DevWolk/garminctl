// Package activities owns the activities of the watch and of Garmin Connect: lists,
// details, exports, gear, the history garminctl keeps and its analysis.
package activities

import (
	"context"
	"slices"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Account is what the feature asks of Garmin Connect.
type Account interface {
	GetJSON(ctx context.Context, path string, out any) error
	SendJSON(ctx context.Context, method, path string, in, out any) error
	Upload(ctx context.Context, path, filename string, data []byte) (int, []byte, error)
	// ProfileID returns the number gear requests take; it is never shown.
	ProfileID(ctx context.Context) (int64, error)
}

// OpenAccount returns the account of the process. It needs no watch; what never
// calls it leaves the saved sign-in alone.
type OpenAccount func() Account

// DecodeFirst makes the analysis wait until every watch file is decoded. A
// process that outlives the answer leaves it off: files still decoding are then
// counted as pending.
type DecodeFirst bool

// Actions are the operations of the activities feature, ready to call.
type Actions struct {
	ListActivities ListActivitiesAction
	ReadActivity   ReadActivityAction
	ExportActivity ExportActivityAction
	SaveExport     SaveExportAction

	ConnectActivities ConnectActivitiesAction
	ConnectActivity   ConnectActivityAction
	UpdateActivity    UpdateActivityAction
	SetExercises      SetExercisesAction
	DeleteActivity    DeleteActivityAction
	Import            ImportAction
	Gear              GearAction
	LinkGear          LinkGearAction

	ActivityHistory   ActivityHistoryAction
	CompareActivities CompareActivitiesAction
	SimilarActivities SimilarActivitiesAction
	TrainingVolume    TrainingVolumeAction
	TrainingLoad      TrainingLoadAction
	Effort            EffortAction
	Strength          StrengthAction
}

// Ports are what the feature needs from outside.
type Ports struct {
	Account     OpenAccount
	RestingHR   RestingHR
	DecodeFirst DecodeFirst
	Exports     ExportDir // where files go that nobody chose a place for
}

// New builds the actions. profile decodes FIT files, jobs decodes the activities of
// the watch in the background, and watch is for what an analysis reads beside it.
func New(profile *fit.Profile, watch *watchsession.Manager, jobs *ActivityCoordinator, ports Ports) Actions {
	account := ports.Account
	history := historyTask{jobs: jobs, account: account, wait: bool(ports.DecodeFirst)}

	return Actions{
		ListActivities: ListActivitiesAction{jobs},
		ReadActivity:   ReadActivityAction{profile},
		ExportActivity: ExportActivityAction{profile},
		SaveExport:     SaveExportAction{profile: profile, directory: ports.Exports},

		ConnectActivities: ConnectActivitiesAction{account},
		ConnectActivity:   ConnectActivityAction{account},
		UpdateActivity:    UpdateActivityAction{account},
		SetExercises:      SetExercisesAction{account},
		DeleteActivity:    DeleteActivityAction{account},
		Import:            ImportAction{account},
		Gear:              GearAction{account},
		LinkGear:          LinkGearAction{account},

		ActivityHistory:   ActivityHistoryAction{history},
		CompareActivities: CompareActivitiesAction{history},
		SimilarActivities: SimilarActivitiesAction{history},
		TrainingVolume:    TrainingVolumeAction{history},
		TrainingLoad:      TrainingLoadAction{history: history, restingHR: ports.RestingHR},
		Effort:            EffortAction{profile: profile, watch: watch},
		Strength:          StrengthAction{history: history, watch: watch, profile: profile},
	}
}

// ReadActivityAction decodes one activity using the caller's FIT profile.
type ReadActivityAction struct{ profile *fit.Profile }

// Run returns laps and sets with at most points of the track.
func (a ReadActivityAction) Run(ctx context.Context, sess *watchsession.Session, name string, points int) (*ActivityDetail, error) {
	return newActivityReader(a.profile, sess).activity(ctx, name, points)
}

// ListQuery narrows the activities on the watch; an empty field does not narrow.
type ListQuery struct {
	Wait     bool      // decode every file before answering
	From, To time.Time // local days, To exclusive, as DayRange returns them
	Limit    int       // how many of the newest
}

// ListActivitiesAction lists the activities on the watch.
type ListActivitiesAction struct{ jobs *ActivityCoordinator }

// Run returns the matches decoded so far, newest first. The coordinator takes its own
// leases, so the caller holds none.
func (a ListActivitiesAction) Run(ctx context.Context, q ListQuery) (*ActivityList, error) {
	list, err := a.jobs.Activities(ctx, q.Wait)
	if err != nil {
		return nil, err
	}

	if !q.From.IsZero() || !q.To.IsZero() {
		list.Activities = slices.DeleteFunc(list.Activities, func(a ActivitySummary) bool { return !a.within(q.From, q.To) })
		list.Total = len(list.Activities)
	}

	if q.Limit > 0 && len(list.Activities) > q.Limit {
		list.Activities = list.Activities[:q.Limit]
	}

	return list, nil
}
