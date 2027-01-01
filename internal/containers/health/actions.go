// Package health owns what Garmin Connect knows of the body: days, records, weight,
// water, goals and challenges. It needs no watch.
package health

import (
	"context"
	"errors"
	"sync"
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
	// ProfileID returns the number hydration requests take; it is never shown.
	ProfileID func(context.Context) (int64, error)
}

// OpenAccount returns the access of one operation to the account. It needs no
// watch. Each call starts an identity cache of its own.
type OpenAccount func() AccountAccess

// Actions are the operations of the health feature, ready to call.
type Actions struct {
	Daily     DailyAction
	History   HistoryAction
	Day       DayAction
	Extras    ExtrasAction
	RestingHR RestingHRAction

	LogWeight     LogWeightAction
	WeighIns      WeighInsAction
	DeleteWeighIn DeleteWeighInAction
	LogHydration  LogHydrationAction
	Goals         GoalsAction
	Challenges    ChallengesAction
}

// New builds the actions; account reaches Garmin Connect.
func New(account OpenAccount) Actions {
	return Actions{
		Daily:     DailyAction{account},
		History:   HistoryAction{account: account, saving: new(sync.Mutex)},
		Day:       DayAction{account},
		Extras:    ExtrasAction{account},
		RestingHR: RestingHRAction{account},

		LogWeight:     LogWeightAction{account},
		WeighIns:      WeighInsAction{account},
		DeleteWeighIn: DeleteWeighInAction{account},
		LogHydration:  LogHydrationAction{account},
		Goals:         GoalsAction{account},
		Challenges:    ChallengesAction{account},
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

// DefaultDays is how many days DailyAction covers when nobody says. A longer
// span is read with HistoryAction.
const DefaultDays = 14

// DailyAction reads short daily summaries.
type DailyAction struct{ account OpenAccount }

// Run preserves defaults, bounds, concurrency and per-day errors.
func (a DailyAction) Run(ctx context.Context, days int) ([]DailyHealth, error) {
	return dailyHealth(ctx, newAccountReader(a.account()), days)
}
