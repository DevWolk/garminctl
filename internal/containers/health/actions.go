package health

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Account is the health protocol supplied by the existing Connect client.
type Account interface {
	GetJSON(context.Context, string, any) error
	SendJSON(context.Context, string, string, any, any) error
}

// AccountAccess borrows the account, its identity and the cache directory.
// DisplayName retains its caller-owned profile cache and error behavior.
type AccountAccess struct {
	Client      Account
	DisplayName func(context.Context) (string, error)
	CacheDir    string
	// ProfileID returns the account's numeric profile id, which hydration
	// and gear requests take; it is never shown.
	ProfileID func(context.Context) (int64, error)
}

// OpenAccount returns the access of one operation to the account. It needs no
// watch. Each call starts an identity cache of its own.
type OpenAccount func() AccountAccess

// DecodeFirst makes the analysis wait until every watch file is decoded. A
// process that outlives the answer leaves it off: files still decoding are then
// counted as pending.
type DecodeFirst bool

// Actions are the operations of the health feature, ready to call.
type Actions struct {
	ListActivities ListActivitiesAction
	ReadActivity   ReadActivityAction
	ExportActivity ExportActivityAction
	SaveExport     SaveExportAction

	Daily     DailyAction
	History   HistoryAction
	Day       DayAction
	Extras    ExtrasAction
	LogWeight LogWeightAction

	ConnectActivities ConnectActivitiesAction
	ConnectActivity   ConnectActivityAction
	UpdateActivity    UpdateActivityAction
	SetExercises      SetExercisesAction
	DeleteActivity    DeleteActivityAction
	Import            ImportAction

	LogHydration  LogHydrationAction
	WeighIns      WeighInsAction
	DeleteWeighIn DeleteWeighInAction
	Goals         GoalsAction
	Challenges    ChallengesAction
	Gear          GearAction
	LinkGear      LinkGearAction

	ActivityHistory   ActivityHistoryAction
	CompareActivities CompareActivitiesAction
	SimilarActivities SimilarActivitiesAction
	TrainingVolume    TrainingVolumeAction
	TrainingLoad      TrainingLoadAction
	Effort            EffortAction
	Strength          StrengthAction
}

// New builds the actions. profile decodes FIT files, jobs decodes the activities
// of the watch in the background, account reaches Garmin Connect and exports is
// where files go that nobody chose a place for.
func New(profile *fit.Profile, jobs *ActivityCoordinator, account OpenAccount, decodeFirst DecodeFirst, exports ExportDir) Actions {
	history := historyTask{jobs: jobs, watch: jobs.watch, account: account, wait: bool(decodeFirst)}

	return Actions{
		ListActivities: ListActivitiesAction{jobs},
		ReadActivity:   ReadActivityAction{profile},
		ExportActivity: ExportActivityAction{profile},
		SaveExport:     SaveExportAction{profile: profile, directory: exports},

		Daily:     DailyAction{account},
		History:   HistoryAction{account: account, saving: new(sync.Mutex)},
		Day:       DayAction{account},
		Extras:    ExtrasAction{account},
		LogWeight: LogWeightAction{account},

		ConnectActivities: ConnectActivitiesAction{account},
		ConnectActivity:   ConnectActivityAction{account},
		UpdateActivity:    UpdateActivityAction{account},
		SetExercises:      SetExercisesAction{account},
		DeleteActivity:    DeleteActivityAction{account},
		Import:            ImportAction{account},

		LogHydration:  LogHydrationAction{account},
		WeighIns:      WeighInsAction{account},
		DeleteWeighIn: DeleteWeighInAction{account},
		Goals:         GoalsAction{account},
		Challenges:    ChallengesAction{account},
		Gear:          GearAction{account},
		LinkGear:      LinkGearAction{account},

		ActivityHistory:   ActivityHistoryAction{history},
		CompareActivities: CompareActivitiesAction{history},
		SimilarActivities: SimilarActivitiesAction{history},
		TrainingVolume:    TrainingVolumeAction{history},
		TrainingLoad:      TrainingLoadAction{history},
		Effort:            EffortAction{profile: profile, watch: jobs.watch},
		Strength:          StrengthAction{history: history, profile: profile},
	}
}

type accountReader struct {
	gc          Account
	displayName func(context.Context) (string, error)
	cacheDir    string
	profileID   func(context.Context) (int64, error)
}

func newAccountReader(access AccountAccess) *accountReader {
	return &accountReader{gc: access.Client, displayName: access.DisplayName, cacheDir: access.CacheDir, profileID: access.ProfileID}
}

// profile returns the account's profile id.
func (c *accountReader) profile(ctx context.Context) (int64, error) {
	if c.profileID == nil {
		return 0, errors.New("the Garmin Connect profile id is not available")
	}

	return c.profileID(ctx)
}

// ReadActivityAction decodes one activity using the caller's FIT profile.
type ReadActivityAction struct{ profile *fit.Profile }

// Run returns laps and sets with at most points of the track.
func (a ReadActivityAction) Run(ctx context.Context, sess *watchsession.Session, name string, points int) (*ActivityDetail, error) {
	return newActivityReader(a.profile, sess).Activity(ctx, name, points)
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

// DefaultDays is how many days DailyAction covers when nobody says. A longer
// span is read with HistoryAction.
const DefaultDays = 14

// DailyAction reads short daily summaries.
type DailyAction struct{ account OpenAccount }

// Run preserves defaults, bounds, concurrency and per-day errors.
func (a DailyAction) Run(ctx context.Context, days int) ([]DailyHealth, error) {
	return dailyHealth(ctx, newAccountReader(a.account()), days)
}
