package health

import (
	"context"
	"errors"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Account is the health protocol supplied by the existing Connect client.
type Account interface {
	GetJSON(context.Context, string, any) error
	SendJSON(context.Context, string, string, any, any) error
}

// AccountAccess borrows account/identity/metadata and its existing cache policy.
// DisplayName retains its caller-owned profile cache and error behavior.
type AccountAccess struct {
	Client      Account
	DisplayName func(context.Context) (string, error)
	DeviceXML   func(context.Context) (*deviceinfo.DeviceXML, error)
	CacheDir    string
	// ProfileID returns the account's numeric profile id, which hydration
	// and gear requests take; it is never shown.
	ProfileID func(context.Context) (int64, error)
}

// AccessFor returns the account access of a leased watch session. Each call
// starts an identity cache of its own.
type AccessFor func(*watchsession.Session) AccountAccess

// DecodeFirst makes the analysis wait until every watch file is decoded. A
// process that outlives the answer leaves it off: files still decoding are then
// counted as pending.
type DecodeFirst bool

// Actions are the operations of the health feature, ready to call.
type Actions struct {
	ListActivities ListActivitiesAction
	ReadActivity   ReadActivityAction
	ExportActivity ExportActivityAction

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
// of the watch in the background and accessFor reaches Garmin Connect.
func New(profile *fit.Profile, jobs *ActivityCoordinator, accessFor AccessFor, decodeFirst DecodeFirst) Actions {
	source := historySource{jobs: jobs, lease: jobs.withLease, accessFor: accessFor, wait: bool(decodeFirst)}

	return Actions{
		ListActivities: ListActivitiesAction{jobs},
		ReadActivity:   ReadActivityAction{profile},
		ExportActivity: ExportActivityAction{profile},

		Daily:     DailyAction{accessFor},
		History:   HistoryAction{accessFor},
		Day:       DayAction{accessFor},
		Extras:    ExtrasAction{accessFor},
		LogWeight: LogWeightAction{accessFor},

		ConnectActivities: ConnectActivitiesAction{accessFor},
		ConnectActivity:   ConnectActivityAction{accessFor},
		UpdateActivity:    UpdateActivityAction{accessFor},
		SetExercises:      SetExercisesAction{accessFor},
		DeleteActivity:    DeleteActivityAction{accessFor},
		Import:            ImportAction{accessFor},

		LogHydration:  LogHydrationAction{accessFor},
		WeighIns:      WeighInsAction{accessFor},
		DeleteWeighIn: DeleteWeighInAction{accessFor},
		Goals:         GoalsAction{accessFor},
		Challenges:    ChallengesAction{accessFor},
		Gear:          GearAction{accessFor},
		LinkGear:      LinkGearAction{accessFor},

		ActivityHistory:   ActivityHistoryAction{source},
		CompareActivities: CompareActivitiesAction{source},
		SimilarActivities: SimilarActivitiesAction{source},
		TrainingVolume:    TrainingVolumeAction{source},
		TrainingLoad:      TrainingLoadAction{source},
		Effort:            EffortAction{profile: profile, lease: jobs.withLease},
		Strength:          StrengthAction{source: source, profile: profile},
	}
}

type accountReader struct {
	gc          Account
	displayName func(context.Context) (string, error)
	deviceXML   func(context.Context) (*deviceinfo.DeviceXML, error)
	cacheDir    string
	profileID   func(context.Context) (int64, error)
}

func newAccountReader(access AccountAccess) *accountReader {
	return &accountReader{gc: access.Client, displayName: access.DisplayName, deviceXML: access.DeviceXML, cacheDir: access.CacheDir, profileID: access.ProfileID}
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

// Run retains path validation, track resolution and lap extraction.
func (a ReadActivityAction) Run(ctx context.Context, sess *watchsession.Session, name string, points int) (*ActivityDetail, error) {
	return newActivityReader(a.profile, sess).Activity(ctx, name, points)
}

// ListActivitiesAction lists the activities on the watch.
type ListActivitiesAction struct{ jobs *ActivityCoordinator }

// Run returns what is decoded so far, or everything with wait. The coordinator
// takes its own leases, so the caller holds none.
func (a ListActivitiesAction) Run(ctx context.Context, wait bool) (*ActivityList, error) {
	return a.jobs.Activities(ctx, wait)
}

// DailyAction reads short daily summaries.
type DailyAction struct{ accessFor AccessFor }

// Run preserves defaults, bounds, concurrency and per-day errors.
func (a DailyAction) Run(ctx context.Context, sess *watchsession.Session, days int) ([]DailyHealth, error) {
	return newAccountReader(a.accessFor(sess)).daily(ctx, days)
}

// HistoryAction reads/cache-merges Connect range endpoints.
type HistoryAction struct{ accessFor AccessFor }

// Run retains windows, final-day policy and partial range behavior.
func (a HistoryAction) Run(ctx context.Context, sess *watchsession.Session, days int) ([]DailyHealth, error) {
	return newAccountReader(a.accessFor(sess)).history(ctx, days)
}

// DayAction reads intraday series and sleep.
type DayAction struct{ accessFor AccessFor }

// Run retains date validation and endpoint-specific warnings.
func (a DayAction) Run(ctx context.Context, sess *watchsession.Session, date string) (*DayDetail, error) {
	return newAccountReader(a.accessFor(sess)).day(ctx, date)
}

// ExtrasAction reads optional fitness metrics, records, badges and weight.
type ExtrasAction struct{ accessFor AccessFor }

// Run retains optional failures in the result's errors list.
func (a ExtrasAction) Run(ctx context.Context, sess *watchsession.Session) (*Extras, error) {
	return newAccountReader(a.accessFor(sess)).extras(ctx)
}

// LogWeightAction records one manual weigh-in.
type LogWeightAction struct{ accessFor AccessFor }

// Run preserves validation and timestamp/unit payloads without retries.
func (a LogWeightAction) Run(ctx context.Context, sess *watchsession.Session, kg float64, when time.Time) error {
	return newAccountReader(a.accessFor(sess)).logWeight(ctx, kg, when)
}
