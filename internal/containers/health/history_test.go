package health

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// historyUser is the display name of the synthetic account.
const historyUser = "user"

// historyAccount serves the five range endpoints for every day of the
// requested window; sleep fails while failSleep is set.
type historyAccount struct {
	failSleep  atomic.Bool
	failBefore string // every range request of a window starting before this date fails
	// syncedThrough, when set, is the last day the watch synced; later days
	// are listed with a step goal, but without steps or sleep.
	syncedThrough atomic.Value
}

// historyDate finds the first date of a range request.
var historyDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

func (a *historyAccount) GetJSON(_ context.Context, path string, out any) error {
	if from := historyDate.FindString(path); a.failBefore != "" && from != "" && from < a.failBefore {
		return errors.New("window unavailable")
	}

	var body string

	switch {
	case strings.HasPrefix(path, "/usersummary-service/stats/steps/daily/"):
		body = a.rows(path, `{"calendarDate":%q,"totalSteps":100}`, `{"calendarDate":%q,"totalSteps":0,"totalDistance":0,"stepGoal":7000}`, "[", "]")
	case strings.HasPrefix(path, "/sleep-service/stats/sleep/daily/"):
		if a.failSleep.Load() {
			return errors.New("sleep unavailable")
		}

		body = a.rows(path, `{"calendarDate":%q,"values":{"totalSleepTimeInSeconds":3600}}`, `{"calendarDate":%q,"values":{}}`, `{"individualStats":[`, "]}")
	case strings.HasPrefix(path, "/userstats-service/"):
		body = "{}"
	default:
		body = "[]"
	}

	return json.Unmarshal([]byte(body), out)
}

func (*historyAccount) SendJSON(context.Context, string, string, any, any) error {
	return errors.New("unexpected write")
}

// rows formats one row per day of the window named by the path's last two
// segments, using empty for the days after syncedThrough.
func (a *historyAccount) rows(path, row, empty, open, closing string) string {
	parts := strings.Split(path, "/")

	from, err := time.Parse(time.DateOnly, parts[len(parts)-2])
	if err != nil {
		return open + closing
	}

	to, err := time.Parse(time.DateOnly, parts[len(parts)-1])
	if err != nil {
		return open + closing
	}

	synced, _ := a.syncedThrough.Load().(string)

	var rows []string

	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		if synced != "" && date > synced {
			rows = append(rows, fmt.Sprintf(empty, date))
		} else {
			rows = append(rows, fmt.Sprintf(row, date))
		}
	}

	return open + strings.Join(rows, ",") + closing
}

func TestHistoryDoesNotCacheWindowWithFailedFetch(t *testing.T) {
	t.Parallel()

	account := &historyAccount{}
	account.failSleep.Store(true)

	action := accountActions(AccountAccess{
		Client:      account,
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	// 40 days span two windows; the older one ends before the final-day cutoff
	// and would be served entirely from the cache on the next call.
	first, err := action.Run(t.Context(), 40)
	if err != nil {
		t.Fatal(err)
	}

	if first[0].Steps == nil || first[0].SleepSec != nil {
		t.Fatalf("first oldest row = %+v, want steps without sleep", first[0])
	}

	account.failSleep.Store(false)

	second, err := action.Run(t.Context(), 40)
	if err != nil {
		t.Fatal(err)
	}

	if second[0].SleepSec == nil {
		t.Fatalf("second oldest row = %+v, want sleep refetched after the failed window", second[0])
	}
}

func TestADayNamesTheRequestThatFailedBesideItsValues(t *testing.T) {
	t.Parallel()

	account := &historyAccount{}
	account.failSleep.Store(true)

	action := accountActions(AccountAccess{
		Client:      account,
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	rows, err := action.Run(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}

	for _, row := range rows {
		if want := (DailyHealth{Date: row.Date, Steps: new(100), Error: "sleep: sleep unavailable"}); !reflect.DeepEqual(row, want) {
			t.Fatalf("row = %+v, want %+v", row, want)
		}
	}
}

func TestHistoryReportsErrorForDaysWithoutData(t *testing.T) {
	t.Parallel()

	// Only the oldest window starts this far back, even across midnight.
	account := &historyAccount{failBefore: time.Now().AddDate(0, 0, -25).Format(time.DateOnly)}

	action := accountActions(AccountAccess{
		Client:      account,
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	rows, err := action.Run(t.Context(), 40)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 40 {
		t.Fatalf("rows = %d, want 40", len(rows))
	}

	if first := rows[0]; !strings.Contains(first.Error, "window unavailable") || first.Steps != nil {
		t.Fatalf("first row of the failed window = %+v, want its error", first)
	}

	if last := rows[len(rows)-1]; last.Error != "" || last.Steps == nil {
		t.Fatalf("row of the complete window = %+v", last)
	}
}

func TestHistoryKeepsCachedDaysOfWindowWithFailedFetch(t *testing.T) {
	t.Parallel()

	account := &historyAccount{}
	action := accountActions(AccountAccess{
		Client:      account,
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	if _, err := action.Run(t.Context(), 10); err != nil {
		t.Fatal(err)
	}

	// The window is fetched again for its two newest days, and sleep fails.
	account.failSleep.Store(true)

	rows, err := action.Run(t.Context(), 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 10 {
		t.Fatalf("rows = %d, want 10", len(rows))
	}

	for i, row := range rows {
		cached := i < len(rows)-2
		if (row.SleepSec != nil) != cached {
			t.Fatalf("row %+v, want sleep in a cached day only", row)
		}
	}
}

func TestHistoryCacheIsPerAccount(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	for _, name := range []string{"alice", "bob", "alice"} {
		action := accountActions(AccountAccess{
			Client:      &historyAccount{},
			DisplayName: func(context.Context) (string, error) { return name, nil },
			CacheDir:    dir,
		}).History

		if _, err := action.Run(t.Context(), 3); err != nil {
			t.Fatal(err)
		}
	}

	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || len(files) != 2 {
		t.Fatalf("cache files %v (%v), want one per account", files, err)
	}
}

// callDuring runs call while the first request of another call waits for its answer.
type callDuring struct {
	historyAccount

	started atomic.Bool
	call    func()
}

func (a *callDuring) GetJSON(ctx context.Context, path string, out any) error {
	if a.started.CompareAndSwap(false, true) {
		a.call()
	}

	return a.historyAccount.GetJSON(ctx, path, out)
}

func TestHistoryCallsKeepEachOthersDays(t *testing.T) {
	t.Parallel()

	account := new(callDuring)
	access := AccountAccess{Client: account, DisplayName: func(context.Context) (string, error) { return historyUser, nil }, CacheDir: t.TempDir()}
	action := accountActions(access).History

	account.call = func() {
		if _, err := action.Run(t.Context(), 60); err != nil {
			t.Error(err)
		}
	}

	if _, err := action.Run(t.Context(), 5); err != nil {
		t.Fatal(err)
	}

	days := loadHistoryCache(newAccountReader(access).historyCachePath(historyUser))
	if len(days) != 58 { // the last two of the 60 days still change
		t.Fatalf("%d days are cached", len(days))
	}
}

func TestAHistoryCallWaitsWhileAnotherOneSaves(t *testing.T) {
	t.Parallel()

	action := accountActions(AccountAccess{
		Client:      &historyAccount{},
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	ended := make(chan error, 1)

	action.saving.Lock()

	go func() {
		_, err := action.Run(t.Context(), 3)
		ended <- err
	}()

	select {
	case err := <-ended:
		t.Fatalf("the call did not wait: %v", err)
	case <-time.After(50 * time.Millisecond): // far more than a call needs
	}

	action.saving.Unlock()

	if err := <-ended; err != nil {
		t.Fatal(err)
	}
}

func TestHistoryLeavesOutWhatConnectDidNotReport(t *testing.T) {
	t.Parallel()

	action := accountActions(AccountAccess{
		Client:      &historyAccount{},
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	rows, err := action.Run(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}

	// The synthetic account reports steps and sleep only; the other range
	// endpoints answer without rows, so their fields are missing, not zero.
	for _, row := range rows {
		if want := (DailyHealth{Date: row.Date, Steps: new(100), SleepSec: new(3600)}); !reflect.DeepEqual(row, want) {
			t.Fatalf("row = %+v, want %+v", row, want)
		}
	}
}

func TestHistoryRefetchesDaysTheWatchHadNotSynced(t *testing.T) {
	t.Parallel()

	account := &historyAccount{}
	account.syncedThrough.Store(time.Now().AddDate(0, 0, -5).Format(time.DateOnly))

	action := accountActions(AccountAccess{
		Client:      account,
		DisplayName: func(context.Context) (string, error) { return historyUser, nil },
		CacheDir:    t.TempDir(),
	}).History

	// 30 days make an older window ending at the final-day cutoff; its last
	// days had not been synced yet and must not be cached as final.
	first, err := action.Run(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}

	unsynced := len(first) - 3
	if first[unsynced].Steps != nil {
		t.Fatalf("unsynced row = %+v, want steps missing", first[unsynced])
	}

	account.syncedThrough.Store("")

	second, err := action.Run(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}

	if second[unsynced].Steps == nil || second[unsynced].SleepSec == nil {
		t.Fatalf("row after the watch synced = %+v, want its steps and sleep", second[unsynced])
	}

	if second[0].Steps == nil {
		t.Fatalf("oldest row = %+v, want its steps", second[0])
	}
}

// partlyMeasured answers one day of stress and body battery with what Connect sends
// while the watch could not measure.
type partlyMeasured struct {
	historyAccount

	stress, battery string
}

func (a *partlyMeasured) GetJSON(ctx context.Context, path string, out any) error {
	today := time.Now().Format(time.DateOnly)

	switch {
	case strings.HasPrefix(path, "/usersummary-service/stats/stress/daily/"):
		return json.Unmarshal(fmt.Appendf(nil, `[{"calendarDate":%q,"values":{"overallStressLevel":%s}}]`, today, a.stress), out)
	case strings.HasPrefix(path, "/wellness-service/wellness/bodyBattery/"):
		return json.Unmarshal(fmt.Appendf(nil, `[{"date":%q,"bodyBatteryValuesArray":%s}]`, today, a.battery), out)
	default:
		return a.historyAccount.GetJSON(ctx, path, out)
	}
}

func TestHistoryTakesNoPlaceholderForAMeasurement(t *testing.T) {
	t.Parallel()

	day := DailyHealth{Date: time.Now().Format(time.DateOnly), Steps: new(100), SleepSec: new(3600)}
	measured := day
	measured.AvgStress, measured.BodyBatteryLow, measured.BodyBatteryHigh = new(25), new(40), new(90)

	for name, tt := range map[string]struct {
		stress, battery string
		want            DailyHealth
	}{
		"gaps":    {stress: "25", battery: "[[1,40],[2,null],[3,-1],[4,90]]", want: measured},
		"nothing": {stress: "-1", battery: "[[1,null],[2,null]]", want: day},
		"zero":    {stress: "0", battery: "[]", want: day},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rows, err := accountActions(AccountAccess{
				Client:      &partlyMeasured{stress: tt.stress, battery: tt.battery},
				DisplayName: func(context.Context) (string, error) { return historyUser, nil },
				CacheDir:    t.TempDir(),
			}).History.Run(t.Context(), 1)
			if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], tt.want) {
				t.Fatalf("rows = %+v, %v, want %+v", rows, err, tt.want)
			}
		})
	}
}

// In Berlin there is no 02:30 on the last Sunday of March.
func TestAChangeOfClocksSkipsNoDay(t *testing.T) {
	t.Parallel()

	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}

	start, end := lastDays(time.Date(2026, time.March, 30, 2, 30, 0, 0, berlin), 3)

	var days []string
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, d.Format(time.DateOnly))
	}

	if want := []string{"2026-03-28", "2026-03-29", "2026-03-30"}; !slices.Equal(days, want) {
		t.Fatalf("days = %v, want %v", days, want)
	}
}

// historyOf reads the history through one cache folder.
func historyOf(t *testing.T, client Account) HistoryAction {
	t.Helper()

	return accountActions(AccountAccess{Client: client, DisplayName: func(context.Context) (string, error) { return historyUser, nil }, CacheDir: t.TempDir()}).History
}

// sparseAccount has every value of a day, except for what it leaves out, and counts the
// requests.
type sparseAccount struct {
	missing   string // this day has no row
	sleepless string // this day has no sleep
	last      string // no later day has a row; empty for no limit
	refuses   bool   // Garmin answers nothing
	requests  atomic.Int32
}

func (a *sparseAccount) GetJSON(_ context.Context, path string, out any) error {
	a.requests.Add(1)

	if a.refuses {
		return &gc.HTTPError{Status: http.StatusServiceUnavailable}
	}

	row, open, closing := `{"calendarDate":%q,"totalSteps":100,"totalDistance":80,"values":{"overallStressLevel":25}}`, "[", "]"
	night := strings.HasPrefix(path, "/sleep-service/")

	switch {
	case night:
		row, open, closing = `{"calendarDate":%q,"values":{"totalSleepTimeInSeconds":3600}}`, `{"individualStats":[`, "]}"
	case strings.HasPrefix(path, "/userstats-service/"):
		row, open, closing = `{"calendarDate":%q,"value":50}`, `{"allMetrics":{"metricsMap":{"WELLNESS_RESTING_HEART_RATE":[`, "]}}}"
	case strings.HasPrefix(path, "/wellness-service/"):
		row = `{"date":%q,"bodyBatteryValuesArray":[[1,40],[2,90]]}`
	}

	dates := historyDate.FindAllString(path, -1)

	day, err := time.Parse(time.DateOnly, dates[0])
	if err != nil {
		return err
	}

	var rows []string

	for ; day.Format(time.DateOnly) <= dates[1]; day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		if date != a.missing && (a.last == "" || date <= a.last) && (date != a.sleepless || !night) {
			rows = append(rows, fmt.Sprintf(row, date))
		}
	}

	return json.Unmarshal([]byte(open+strings.Join(rows, ",")+closing), out)
}

func (*sparseAccount) SendJSON(context.Context, string, string, any, any) error {
	return errors.New("unexpected write")
}

func daysAgo(days int) string { return time.Now().AddDate(0, 0, -days).Format(time.DateOnly) }

// 40 days are two windows of 28; the newer one always asks for its last two days.
func TestADayWithoutAnythingIsAskedForOnce(t *testing.T) {
	t.Parallel()

	account := &sparseAccount{missing: daysAgo(35)}
	history := historyOf(t, account)

	var requests []int32

	for range 2 {
		account.requests.Store(0)

		if rows, err := history.Run(t.Context(), 40); err != nil || len(rows) != 40 {
			t.Fatalf("%d rows, %v", len(rows), err)
		}

		requests = append(requests, account.requests.Load())
	}

	if !slices.Equal(requests, []int32{10, 5}) {
		t.Fatalf("requests = %v, want both windows, then the newer one", requests)
	}
}

// Of 30 days, the day belongs to a window that comes from the cache alone the second
// time. Of 10, its window is always asked for.
func TestSleepThatIsAddedLaterStays(t *testing.T) {
	t.Parallel()

	account := &sparseAccount{sleepless: daysAgo(3)}
	history := historyOf(t, account)

	asleep := func(days int) bool {
		rows, err := history.Run(t.Context(), days)
		if err != nil {
			t.Fatal(err)
		}

		return rows[days-4].SleepSec != nil
	}

	before := asleep(30)
	account.sleepless = ""

	if got := []bool{before, asleep(10), asleep(30)}; !slices.Equal(got, []bool{false, true, true}) {
		t.Fatalf("sleep of the day = %v", got)
	}
}

// The watch synced on the morning of the day before yesterday, and then not until now.
func TestADayThatIsSyncedOnlyInPartIsReadAgain(t *testing.T) {
	t.Parallel()

	account := &sparseAccount{last: daysAgo(2)}
	history := historyOf(t, account)

	if _, err := history.Run(t.Context(), 30); err != nil {
		t.Fatal(err)
	}

	account.last, account.sleepless = "", daysAgo(2) // Connect has other values now

	// Of 30 days, the day is the last one of the older window.
	rows, err := history.Run(t.Context(), 30)
	if err != nil || rows[27].Date != daysAgo(2) || rows[27].SleepSec != nil {
		t.Fatalf("day = %+v, %v", rows[27], err)
	}
}

// Garmin does not answer any more. Of the 30 days, the cache has some at both ends.
func TestAFailedWindowKeepsWhatTheCacheHas(t *testing.T) {
	t.Parallel()

	const cachedDays = 5

	account := &sparseAccount{}
	history := historyOf(t, account)
	path := newAccountReader(history.account()).historyCachePath(historyUser)

	if _, err := history.Run(t.Context(), 30); err != nil {
		t.Fatal(err)
	}

	cache := loadHistoryCache(path)

	for age := range 30 {
		if age >= cachedDays && age < 30-cachedDays {
			delete(cache, daysAgo(age))
		}
	}

	saveHistoryCache(path, cache)

	account.refuses = true

	rows, err := history.Run(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}

	var kept, failed int

	for _, row := range rows {
		switch {
		case row.Steps != nil && row.Error == "":
			kept++
		case row.Steps == nil && row.Error == "body battery: HTTP 503; resting heart rate: HTTP 503; sleep: HTTP 503; steps: HTTP 503; stress: HTTP 503":
			failed++
		}
	}

	if kept != cachedDays+cachedDays-2 || kept+failed != 30 { // the two newest days are not cached
		t.Fatalf("%d days kept, %d failed: %+v", kept, failed, rows)
	}
}

func TestAHistoryThatCannotBeReadSaysWhyOnce(t *testing.T) {
	t.Parallel()

	account := &historyAccount{failBefore: "9999-12-31"}

	rows, err := historyOf(t, account).Run(t.Context(), 100)
	if err == nil || strings.Count(err.Error(), "window unavailable") != 1 || rows != nil {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
}

func TestLongRangesAreCut(t *testing.T) {
	t.Parallel()

	if rows, err := historyOf(t, &sparseAccount{}).Run(t.Context(), 400); err != nil || len(rows) != 366 {
		t.Fatalf("history: %d rows, %v", len(rows), err)
	}

	access, _ := connectAccess(t, "", nil)
	if rows, err := accountActions(access).Daily.Run(t.Context(), 120); err != nil || len(rows) != 90 {
		t.Fatalf("daily: %d rows, %v", len(rows), err)
	}
}

// Every day of a window repeats the failure, so its address and Garmin's own words are
// left out. The error for a history that cannot be read at all keeps them.
func TestAFailedRequestIsNamedShortly(t *testing.T) {
	t.Parallel()

	h := &historyBuild{}
	h.fail("2026-01-01", "2026-01-28", "stress", &url.Error{Op: "Get", URL: "https://connectapi.garmin.com/stress/2026-01-01/2026-01-28", Err: errors.New("connection reset")})
	h.fail("2026-01-01", "2026-01-28", "sleep", &gc.HTTPError{Status: http.StatusServiceUnavailable, Body: "a long page"})
	h.fail("2026-01-01", "2026-01-28", "steps", errors.New("unexpected answer"))

	if got, want := h.failure("2026-01-02"), "sleep: HTTP 503; steps: unexpected answer; stress: connection reset"; got != want || !strings.Contains(h.first.Error(), "a long page") {
		t.Fatalf("failure = %q, want %q, first = %v", got, want, h.first)
	}
}
