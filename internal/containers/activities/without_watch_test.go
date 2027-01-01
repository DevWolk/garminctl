package activities

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

var errUnplugged = errors.New("no portable device connected; plug the watch in over USB")

// losingDevice is a watch that is gone when path is read or listed.
type losingDevice struct {
	device.Device
	path string
}

func (d losingDevice) List(ctx context.Context, path string) ([]device.Entry, error) {
	if path == d.path {
		return nil, device.ErrDisconnected
	}

	entries, err := d.Device.List(ctx, path)
	slices.SortFunc(entries, func(a, b device.Entry) int { return strings.Compare(a.Name, b.Name) }) // a folder has no order

	return entries, err
}

func (d losingDevice) Read(ctx context.Context, path string) ([]byte, error) {
	if path == d.path {
		return nil, device.ErrDisconnected
	}

	return d.Device.Read(ctx, path)
}

func (losingDevice) Close() error { return nil }

func keptCoordinator(t *testing.T, cache string, open watchsession.Opener) *ActivityCoordinator {
	t.Helper()

	watch := watchsession.NewManager(open)
	t.Cleanup(watch.Drop)
	c := NewActivityCoordinator(t.Context(), watch, fit.MustProfile(), cache)
	t.Cleanup(func() { _ = c.Close(context.WithoutCancel(t.Context())) })

	return c
}

// keptSummaries is a cache folder with the summaries of the watch in root.
func keptSummaries(t *testing.T, root string) (cache string) {
	t.Helper()

	cache = t.TempDir()

	c := keptCoordinator(t, cache, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	if _, err := c.History(t.Context(), true); err != nil {
		t.Fatal(err)
	}

	return cache
}

// newestKept names the summaries of testdump.HealthRoot.
var newestKept = "summaries kept on this computer, the newest of " + time.Date(2000, time.January, 2, 12, 0, 0, 0, time.UTC).Local().Format("2006-01-02 15:04")

func opener(d device.Device, err error) watchsession.Opener {
	return func(context.Context) (device.Device, error) { return d, err }
}

func TestTheHistoryGoesOnWithoutTheWatch(t *testing.T) {
	t.Parallel()

	both := []string{newestKept, "Garmin Connect"}

	root := testdump.HealthRoot(t)

	dir, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	cache := keptSummaries(t, root)
	signedIn := testdump.HealthClient(t, "")
	signedOut := gc.New(filepath.Join(t.TempDir(), "none.json"))

	for name, tt := range map[string]struct {
		open    watchsession.Opener
		cache   string
		account *gc.Client
		want    Coverage
	}{
		"no watch":           {opener(nil, errUnplugged), cache, signedIn, Coverage{BasedOn: both, Errors: []string{"the watch was not read: " + errUnplugged.Error()}}},
		"busy":               {opener(nil, device.ErrBusy), cache, signedIn, Coverage{BasedOn: both, Errors: []string{"the watch was not read: watch is busy"}}},
		"lost while listing": {opener(losingDevice{dir, "GARMIN/Activity"}, nil), cache, signedIn, Coverage{BasedOn: both, Errors: []string{"the watch was not read: watch disconnected"}}},
		"signed out":         {opener(nil, errUnplugged), cache, signedOut, Coverage{BasedOn: []string{newestKept}, Errors: []string{"the watch was not read: " + errUnplugged.Error(), "Garmin Connect: not signed in to Garmin Connect"}}},
		"nothing kept":       {opener(nil, errUnplugged), t.TempDir(), signedIn, Coverage{BasedOn: []string{"Garmin Connect"}, Errors: []string{"the watch was not read: " + errUnplugged.Error()}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := historyTask{jobs: keptCoordinator(t, tt.cache, tt.open), wait: true, account: func() Account { return tt.account }}

			h, err := s.run(t.Context(), false, time.Time{}, time.Time{})
			if err != nil || !reflect.DeepEqual(h.Coverage, tt.want) {
				t.Errorf("%+v, want %+v (%v)", h, tt.want, err)
			}
		})
	}
}

func TestTheHistoryEndsWithTheWatchWhenNothingElseIsThere(t *testing.T) {
	t.Parallel()

	signedOut := gc.New(filepath.Join(t.TempDir(), "none.json"))

	for name, tt := range map[string]struct {
		reason error
		cache  string
		want   string
	}{
		"nothing at all":          {errUnplugged, t.TempDir(), "no portable device connected; plug the watch in over USB; no summaries of activities are kept on this computer; Garmin Connect: not signed in to Garmin Connect"},
		"the program is stopping": {lifecycle.ErrStopped, keptSummaries(t, testdump.HealthRoot(t)), lifecycle.ErrStopped.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := historyTask{jobs: keptCoordinator(t, tt.cache, opener(nil, tt.reason)), wait: true, account: func() Account { return signedOut }}

			_, err := s.run(t.Context(), false, time.Time{}, time.Time{})
			if _, lent := errors.AsType[*watchsession.OpenError](err); !lent || err.Error() != tt.want {
				t.Errorf("%v, want %q and that the watch was not lent", err, tt.want)
			}
		})
	}
}

func TestAWatchLostWhileDecodingLeavesWhatWasFinished(t *testing.T) {
	t.Parallel()

	dir, err := device.NewDirFS(testdump.HealthRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	signedOut := gc.New(filepath.Join(t.TempDir(), "none.json"))
	s := historyTask{jobs: keptCoordinator(t, t.TempDir(), opener(losingDevice{dir, "GARMIN/Activity/invalid.FIT"}, nil)), wait: true, account: func() Account { return signedOut }}

	h, err := s.run(t.Context(), false, time.Time{}, time.Time{})
	if err != nil || h.Journal != 1 || h.Pending != 1 || h.Activities[0].File != testdump.HealthActivity || h.Errors[0] != "the watch was not read: watch disconnected" {
		t.Fatalf("%+v %v", h, err)
	}
}

func TestTheSummariesSayHowManyFilesTheyLack(t *testing.T) {
	t.Parallel()

	root := testdump.HealthRoot(t)
	cache := keptSummaries(t, root)

	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", "NEW.FIT"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	signedOut := gc.New(filepath.Join(t.TempDir(), "none.json"))
	s := historyTask{jobs: keptCoordinator(t, cache, opener(losingDevice{dir, "GARMIN/Activity/NEW.FIT"}, nil)), wait: true, account: func() Account { return signedOut }}

	h, err := s.run(t.Context(), false, time.Time{}, time.Time{})
	if err != nil || h.Pending != 1 {
		t.Fatalf("%+v %v", h, err)
	}

	// The file is gone from the watch the next time.
	if err := os.Remove(filepath.Join(root, "GARMIN", "Activity", "NEW.FIT")); err != nil {
		t.Fatal(err)
	}

	c := keptCoordinator(t, cache, opener(dir, nil))
	if _, err := c.Activities(t.Context(), false); err != nil || c.Kept().Pending != 0 {
		t.Fatalf("%+v %v", c.Kept(), err)
	}
}

// The watch has deleted the file of one of them.
func TestTheHistoryOfTheWatchNamesTheSummariesItAdds(t *testing.T) {
	t.Parallel()

	root := testdump.HealthRoot(t)
	cache := keptSummaries(t, root)

	if err := os.Remove(filepath.Join(root, "GARMIN", "Activity", testdump.HealthActivity)); err != nil {
		t.Fatal(err)
	}

	h, err := keptCoordinator(t, cache, func(context.Context) (device.Device, error) { return device.NewDirFS(root) }).History(t.Context(), true)
	if want := []string{"the watch", "summaries kept on this computer"}; err != nil || h.Journal != 1 || !slices.Equal(h.BasedOn, want) {
		t.Fatalf("%+v %v", h, err)
	}
}

func TestACallerWhoLeftGetsNoHistory(t *testing.T) {
	t.Parallel()

	ctx, leave := context.WithCancel(t.Context())
	account, sent := testdump.RecordedClient(t, "", func(*http.Request) *http.Response { return nil })

	s := historyTask{wait: true, account: func() Account { return account }, jobs: keptCoordinator(t, keptSummaries(t, testdump.HealthRoot(t)), func(context.Context) (device.Device, error) {
		leave()
		return nil, errUnplugged
	})}

	if h, err := s.run(ctx, false, time.Time{}, time.Time{}); err == nil || len(*sent) != 0 {
		t.Fatalf("%+v, %v after %d requests", h, err, len(*sent))
	}
}

func TestACallerWhoLeavesWhileGarminConnectIsAskedGetsNoHistory(t *testing.T) {
	t.Parallel()

	root := testdump.HealthRoot(t)
	cache := keptSummaries(t, root)

	for name, open := range map[string]watchsession.Opener{
		"with the watch":    func(context.Context) (device.Device, error) { return device.NewDirFS(root) },
		"without the watch": opener(nil, errUnplugged),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx, leave := context.WithCancel(t.Context())
			account, _ := testdump.RecordedClient(t, "", func(*http.Request) *http.Response {
				leave()
				return nil
			})
			s := historyTask{wait: true, account: func() Account { return account }, jobs: keptCoordinator(t, cache, open)}

			if h, err := s.run(ctx, true, time.Time{}, time.Time{}); !errors.Is(err, context.Canceled) {
				t.Fatalf("%+v, %v", h, err)
			}
		})
	}
}

// silentAccount is a Garmin Connect that never answers.
type silentAccount struct{ Account }

func (silentAccount) GetJSON(ctx context.Context, _ string, _ any) error {
	<-ctx.Done()
	return context.Cause(ctx)
}

func TestTheKeptSummariesDoNotWaitForGarminConnectForMinutes(t *testing.T) {
	t.Parallel()

	cache := keptSummaries(t, testdump.HealthRoot(t))

	synctest.Test(t, func(t *testing.T) {
		s := historyTask{jobs: keptCoordinator(t, cache, opener(nil, errUnplugged)), account: func() Account { return silentAccount{} }}
		began := time.Now()

		h, err := s.run(t.Context(), false, time.Time{}, time.Time{})
		if want := (Coverage{BasedOn: []string{newestKept}, Errors: []string{"the watch was not read: " + errUnplugged.Error(), "Garmin Connect: no answer within 30s"}}); err != nil || !reflect.DeepEqual(h.Coverage, want) || time.Since(began) != connectLimit {
			t.Fatalf("%+v %v after %s", h, err, time.Since(began))
		}
	})
}

func TestWithoutTheWatchGarminConnectIsAskedForThePeriod(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", nil)
	s := historyTask{jobs: keptCoordinator(t, t.TempDir(), opener(nil, errUnplugged)), account: func() Account { return account }}

	if _, err := s.run(t.Context(), false, time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local), time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}

	if len(*sent) != 1 || (*sent)[0].Query != "endDate=2026-11-30&limit=100&start=0&startDate=2026-11-01" {
		t.Fatalf("requests = %+v", *sent)
	}
}

// Garmin Connect has more activities than are read: what it gave is used, and the answer
// says that it is not all.
func TestAPartOfGarminConnectIsNamedAsASource(t *testing.T) {
	t.Parallel()

	full := "[" + strings.Repeat(`{"activityId":1},`, maxConnectActivities-1) + `{"activityId":1,"startTimeGMT":"2026-12-01 08:00:00"}]`
	account, _ := testdump.RecordedClient(t, "", func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(full))}
	})
	s := historyTask{jobs: keptCoordinator(t, t.TempDir(), opener(nil, errUnplugged)), wait: true, account: func() Account { return account }}

	h, err := s.run(t.Context(), false, time.Time{}, time.Time{})

	want := Coverage{BasedOn: []string{"Garmin Connect"}, Errors: []string{"the watch was not read: " + errUnplugged.Error(), "Garmin Connect: only the newest 1000 activities were read; older ones are missing"}}
	if err != nil || !reflect.DeepEqual(h.Coverage, want) || h.Activities[0].File != "connect:1" {
		t.Fatalf("%+v, want %+v (%v)", h.Coverage, want, err)
	}
}

// Nobody tells the unit ID without a watch: the watch that recorded last counts.
func TestTheSummariesOfTheWatchThatRecordedLastAreKept(t *testing.T) {
	t.Parallel()

	cache := t.TempDir()
	newest := time.Date(2026, time.December, 11, 8, 0, 0, 0, time.Local)

	for unit, start := range map[string]time.Time{"1": newest.AddDate(0, 0, -1), "42": newest, "9": {}} {
		if err := saveActivityCache(filepath.Join(cache, "activities-"+unit+".json"), activityCache{Entries: map[string]cachedActivity{unit: {ActivitySummary: ActivitySummary{File: unit, Start: start}}}}); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(cache, "activities-50.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := (&ActivityCoordinator{cache: cache}).Kept()
	if want := []string{"summaries kept on this computer, the newest of 2026-12-11 08:00"}; got.Journal != 1 || got.Activities[0].File != "42" || !slices.Equal(got.BasedOn, want) {
		t.Fatalf("got %+v", got)
	}
}

// No file of the watch could be read, so nobody knows when it recorded.
func TestSummariesWithoutATimeAreKept(t *testing.T) {
	t.Parallel()

	cache := t.TempDir()
	if err := saveActivityCache(filepath.Join(cache, "activities-1.json"), activityCache{Entries: map[string]cachedActivity{"untimed.fit": {ActivitySummary: ActivitySummary{File: "untimed.fit"}}}}); err != nil {
		t.Fatal(err)
	}

	want := &ActivityHistory{BasedOn: []string{"summaries kept on this computer"}, Activities: []HistoryEntry{{File: "untimed.fit", Source: sourceJournal}}, Journal: 1}
	if got := (&ActivityCoordinator{cache: cache}).Kept(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestTheReportThatLosesTheWatchStartsAgainWithoutIt(t *testing.T) {
	t.Parallel()

	root, cache := testdump.Root(t), t.TempDir()

	data := strengthFile(t)
	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", "GYM.FIT"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	// The activity 1001 of the account starts at the same time.
	gym := ActivitySummary{File: "GYM.FIT", Sport: sportTraining, SubSport: subStrength, Start: time.Date(2000, time.January, 2, 12, 0, 0, 0, time.UTC)}
	if err := saveActivityCache(filepath.Join(cache, "activities-1234567890.json"), activityCache{Entries: map[string]cachedActivity{"GYM.FIT": {ActivitySummary: gym, Size: int64(len(data))}}}); err != nil {
		t.Fatal(err)
	}

	dir, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	account := testdump.HealthClient(t, "")
	jobs := keptCoordinator(t, cache, opener(losingDevice{dir, "GARMIN/Activity/GYM.FIT"}, nil))
	s := historyTask{jobs: jobs, watch: jobs.watch, wait: true, account: func() Account { return account }}

	got, err := (StrengthAction{history: s, profile: fit.MustProfile()}).Run(t.Context(), "", false)
	if err != nil || got.Workouts != 1 || got.Exercises[0].Sessions[0].TopKg != 40 || got.Errors[0] != "the watch was not read: watch disconnected" {
		t.Fatalf("%+v %v", got, err)
	}
}

// Garmin Connect has an early activity 1 and, 26 seconds later, activity 2. The watch, or the
// summaries of it, may have both, one or none.
func TestActivitiesCloseTogetherStaySeparate(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, time.December, 1, 8, 0, 0, 0, time.UTC)
	early, late := HistoryEntry{File: "early.fit", Start: first}, HistoryEntry{File: "late.fit", Start: first.Add(26 * time.Second)}
	three := HistoryEntry{File: "three.fit", Start: first.Add(-3 * time.Minute)}

	one, two := ConnectActivity{ID: 1, StartGMT: "2026-12-01 08:00:00"}, ConnectActivity{ID: 2, StartGMT: "2026-12-01 08:00:26"}

	for name, tt := range map[string]struct {
		watch []HistoryEntry
		want  []string // newest first
	}{
		"both":                   {[]HistoryEntry{late, early}, []string{"late.fit 2", "early.fit 1"}},
		"the early one":          {[]HistoryEntry{early}, []string{"connect:2 2", "early.fit 1"}},
		"the late one":           {[]HistoryEntry{late}, []string{"late.fit 2", "connect:1 1"}},
		"none":                   {nil, []string{"connect:2 2", "connect:1 1"}},
		"one that is not theirs": {[]HistoryEntry{three}, []string{"connect:2 2", "connect:1 1", "three.fit 0"}},
	} {
		for order, acts := range map[string][]ConnectActivity{"newest first": {two, one}, "oldest first": {one, two}} {
			t.Run(name+", "+order, func(t *testing.T) {
				t.Parallel()

				h := &ActivityHistory{Activities: slices.Clone(tt.watch)}
				h.MergeConnect(acts)

				var got []string
				for _, a := range h.Activities {
					got = append(got, fmt.Sprintf("%s %d", a.File, a.ConnectID))
				}

				if !slices.Equal(got, tt.want) || h.Connect != len(tt.want)-len(tt.watch) {
					t.Errorf("%q with %d from Connect, want %q", got, h.Connect, tt.want)
				}
			})
		}
	}
}

func TestAnActivityOfTheWatchAnswersToItsConnectName(t *testing.T) {
	t.Parallel()

	h := &ActivityHistory{Activities: []HistoryEntry{{File: "ride.fit", ConnectID: 17}}}
	if got, missing := h.Find([]string{"connect:17", "connect:18"}); len(got) != 1 || got[0].File != "ride.fit" || !slices.Equal(missing, []string{"connect:18"}) {
		t.Fatalf("found %+v, missing %q", got, missing)
	}
}
