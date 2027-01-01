package activities

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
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

	return d.Device.List(ctx, path)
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

// keptSummaries is a cache folder with the summaries of the watch in root, which was read
// on 30 December 2026 at 19:46.
func keptSummaries(t *testing.T, root string) (cache string) {
	t.Helper()

	cache = t.TempDir()

	c := keptCoordinator(t, cache, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	if _, err := c.history(t.Context(), true); err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob(filepath.Join(cache, "activities-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("caches = %q, %v", files, err)
	}

	read := time.Date(2026, time.December, 30, 19, 46, 0, 0, time.Local)
	if err := os.Chtimes(files[0], read, read); err != nil {
		t.Fatal(err)
	}

	return cache
}

func opener(d device.Device, err error) watchsession.Opener {
	return func(context.Context) (device.Device, error) { return d, err }
}

func TestTheHistoryGoesOnWithoutTheWatch(t *testing.T) {
	t.Parallel()

	const kept = "summaries kept on this computer (watch last read 2026-12-30 19:46)"

	both := []string{kept, "Garmin Connect"}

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
		"no watch":           {opener(nil, errUnplugged), cache, signedIn, Coverage{BasedOn: both, Errors: []string{"watch: " + errUnplugged.Error()}}},
		"busy":               {opener(nil, device.ErrBusy), cache, signedIn, Coverage{BasedOn: both, Errors: []string{"watch: watch is busy"}}},
		"lost while listing": {opener(losingDevice{dir, "GARMIN/Activity"}, nil), cache, signedIn, Coverage{BasedOn: both, Errors: []string{"watch: watch disconnected"}}},
		"signed out":         {opener(nil, errUnplugged), cache, signedOut, Coverage{BasedOn: []string{kept}, Errors: []string{"watch: " + errUnplugged.Error(), "Garmin Connect: not signed in to Garmin Connect"}}},
		"nothing kept":       {opener(nil, errUnplugged), t.TempDir(), signedIn, Coverage{BasedOn: []string{"Garmin Connect"}, Errors: []string{"watch: " + errUnplugged.Error()}}},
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
	if err != nil || h.Journal != 1 || h.Activities[0].File != testdump.HealthActivity || h.Errors[0] != "watch: watch disconnected" {
		t.Fatalf("%+v %v", h, err)
	}
}

// The summaries are as old as the last reading that found every file, and this one did not.
func TestAWatchLostBeforeANewFileWasReadDoesNotCountAsRead(t *testing.T) {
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
	if want := []string{"summaries kept on this computer (watch last read 2026-12-30 19:46)"}; err != nil || !slices.Equal(h.BasedOn, want) {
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

// Garmin Connect has more activities than are read: what it gave is used, and the answer
// says that it is not all.
func TestAPartOfGarminConnectIsNamedAsASource(t *testing.T) {
	t.Parallel()

	full := "[" + strings.Repeat(`{"activityId":1},`, maxConnectActivities-1) + `{"activityId":1}]`
	account, _ := testdump.RecordedClient(t, "", func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(full))}
	})
	s := historyTask{jobs: keptCoordinator(t, t.TempDir(), opener(nil, errUnplugged)), wait: true, account: func() Account { return account }}

	h, err := s.run(t.Context(), false, time.Time{}, time.Time{})

	want := Coverage{BasedOn: []string{"Garmin Connect"}, Errors: []string{"watch: " + errUnplugged.Error(), "Garmin Connect: only the newest 1000 activities were read; older ones are missing"}}
	if err != nil || !reflect.DeepEqual(h.Coverage, want) {
		t.Fatalf("%+v, want %+v (%v)", h.Coverage, want, err)
	}
}

// Nobody tells the unit ID without a watch: the watch that was read last counts.
func TestTheSummariesOfTheWatchReadLastAreKept(t *testing.T) {
	t.Parallel()

	cache := t.TempDir()
	for i, unit := range []string{"7", "42", "9"} {
		file := filepath.Join(cache, "activities-"+unit+".json")
		if err := saveActivityCache(file, activityCache{Entries: map[string]cachedActivity{unit: {ActivitySummary: ActivitySummary{File: unit}}}}); err != nil {
			t.Fatal(err)
		}

		at := time.Date(2026, time.December, 10+i%2, 8, 0, 0, 0, time.Local)
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}

	want := &ActivityHistory{BasedOn: []string{"summaries kept on this computer (watch last read 2026-12-11 08:00)"}, Activities: []HistoryEntry{{File: "42", Source: sourceJournal}}, Journal: 1}
	if got := (&ActivityCoordinator{cache: cache}).kept(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestReadingTheWatchAgainRenewsTheTimeOfTheSummaries(t *testing.T) {
	t.Parallel()

	root, cache := testdump.HealthRoot(t), t.TempDir()

	c := keptCoordinator(t, cache, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	if _, err := c.Activities(t.Context(), true); err != nil {
		t.Fatal(err)
	}

	files, _ := filepath.Glob(filepath.Join(cache, "activities-*.json"))

	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(files[0], old, old); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Activities(t.Context(), true); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Stat(files[0]); err != nil || time.Since(info.ModTime()) > time.Minute {
		t.Fatalf("%v %v", info.ModTime(), err)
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
	if err != nil || got.Workouts != 1 || got.Exercises[0].Sessions[0].TopKg != 40 || got.Errors[0] != "watch: watch disconnected" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTwoActivitiesCloseTogetherKeepTheirOwnConnectID(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, time.December, 1, 8, 0, 0, 0, time.UTC)
	h := &ActivityHistory{Activities: []HistoryEntry{{File: "late.fit", Start: first.Add(26 * time.Second)}, {File: "early.fit", Start: first}}}

	h.mergeConnect([]ConnectActivity{{ID: 2, StartGMT: "2026-12-01 08:00:26"}, {ID: 1, StartGMT: "2026-12-01 08:00:00"}})

	if len(h.Activities) != 2 || h.Activities[0].ConnectID != 2 || h.Activities[1].ConnectID != 1 || h.Connect != 0 {
		t.Fatalf("%+v", h.Activities)
	}
}
