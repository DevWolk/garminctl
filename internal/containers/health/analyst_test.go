package health

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// analysisWithoutConnect is the history of a watch with three activities while
// Garmin Connect refuses every request. sent counts the requests.
func analysisWithoutConnect(t *testing.T) (historyTask, *[]sentRequest) {
	t.Helper()

	jobs, _, _ := managedActivityTest(t, 3)
	access, sent := connectAccess(t, "", func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusBadGateway, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("out of service"))}
	})

	return historyTask{jobs: jobs, wait: true, account: func() AccountAccess { return access }}, sent
}

func TestEffortNamesTheFileItCannotReadOnce(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "GARMIN", "Activity"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", "broken.fit"), []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	t.Cleanup(watch.Drop)

	_, err := (EffortAction{profile: fit.MustProfile(), watch: watch}).Run(t.Context(), "broken.fit")
	if err == nil || err.Error() != "broken.fit: fit: not a FIT file" || refusal.KindOf(err) != refusal.Unsupported {
		t.Fatalf("error=%v", err)
	}
}

// Unknown files are refused later, for another reason.
func TestTwoToFiveActivitiesAreCompared(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	history, _ := analysisWithoutConnect(t)
	files := strings.Split("abcdef", "")

	for count, want := range map[int]refusal.Kind{1: refusal.Invalid, 2: refusal.Missing, 5: refusal.Missing, 6: refusal.Invalid} {
		if _, err := (CompareActivitiesAction{history: history}).Run(t.Context(), files[:count]); refusal.KindOf(err) != want {
			t.Errorf("%d activities: %v", count, err)
		}
	}
}

// Both heart rates that the caller leaves out come from what there is, so their absence
// is no mistake of the request, and Connect need not be asked for the other one.
func TestTrainingLoadWithoutAHeartRateAsksForOne(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	jobs, _, _ := managedActivityTest(t, 0)
	access, sent := connectAccess(t, "", nil)
	history := historyTask{jobs: jobs, wait: true, account: func() AccountAccess { return access }}

	_, err := (TrainingLoadAction{history: history}).Run(t.Context(), LoadInputs{}, 7, false)
	if err == nil || err.Error() != "no activity has a heart rate; pass the maximum heart rate" || refusal.KindOf(err) != 0 || len(*sent) != 0 {
		t.Fatalf("error=%v after the requests %v", err, *sent)
	}
}

// failedDay is an account that cannot read one day.
type failedDay struct {
	Account

	date string
}

func (a failedDay) GetJSON(ctx context.Context, path string, out any) error {
	if strings.Contains(path, a.date) {
		return errors.New("no answer")
	}

	return a.Account.GetJSON(ctx, path, out)
}

func TestARestingHeartRateNeedsNotEveryDay(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", nil)
	access.Client = failedDay{access.Client, daysAgo(3)}

	in, err := (TrainingLoadAction{history: historyTask{account: func() AccountAccess { return access }}}).inputs(t.Context(), LoadInputs{MaxHR: 180}, nil)
	if want := (LoadInputs{RestHR: 55, MaxHR: 180, RestSource: "Garmin Connect, last 7 days", MaxSource: "given"}); err != nil || in != want {
		t.Fatalf("inputs = %+v, %v, want %+v", in, err, want)
	}
}

func TestAnalysesNameWhatGarminConnectDidNotGive(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	history, _ := analysisWithoutConnect(t)
	given := LoadInputs{RestHR: 50, MaxHR: 180}

	coverage := map[string]func(context.Context) (Coverage, error){
		"volume": func(ctx context.Context) (Coverage, error) {
			r, err := (TrainingVolumeAction{history: history}).Run(ctx, PeriodMonth, time.Time{}, time.Time{}, 1, true)
			if err != nil {
				return Coverage{}, err
			}

			return r.Coverage, nil
		},
		"load": func(ctx context.Context) (Coverage, error) {
			r, err := (TrainingLoadAction{history: history}).Run(ctx, given, 7, true)
			if err != nil {
				return Coverage{}, err
			}

			return r.Coverage, nil
		},
		"similar activities": func(ctx context.Context) (Coverage, error) {
			list, err := history.jobs.Activities(ctx, true)
			if err != nil {
				return Coverage{}, err
			}

			r, err := (SimilarActivitiesAction{history: history}).Run(ctx, list.Activities[0].File, 5, true)
			if err != nil {
				return Coverage{}, err
			}

			return r.Coverage, nil
		},
		"strength": func(ctx context.Context) (Coverage, error) {
			r, err := (StrengthAction{history: history, profile: fit.MustProfile()}).Run(ctx, "", true)
			if err != nil {
				return Coverage{}, err
			}

			return r.Coverage, nil
		},
	}
	for name, run := range coverage {
		got, err := run(t.Context())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}

		if len(got.Errors) != 1 || !strings.Contains(got.Errors[0], "Garmin Connect") || !strings.Contains(got.Errors[0], "out of service") {
			t.Errorf("%s: errors = %q", name, got.Errors)
		}
	}
}

func TestCompareSaysWhyAnActivityIsMissing(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	history, _ := analysisWithoutConnect(t)

	_, err := (CompareActivitiesAction{history: history}).Run(t.Context(), []string{"connect:7", "connect:8"})
	if err == nil || !strings.Contains(err.Error(), "not in the activity history: connect:7, connect:8; Garmin Connect: ") {
		t.Fatalf("error = %v", err)
	}

	h := &ActivityHistory{Pending: 2}
	if err := h.lacks([]string{"new.fit"}); err.Error() != "not in the activity history: new.fit; 2 watch files are not decoded yet" {
		t.Fatalf("pending = %v", err)
	}
}

func TestVolumeAsksConnectOnlyForItsPeriods(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	history, sent := analysisWithoutConnect(t)
	to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local) // exclusive: November is the last month

	if _, err := (TrainingVolumeAction{history: history}).Run(t.Context(), PeriodMonth, time.Time{}, to, 2, true); err != nil {
		t.Fatal(err)
	}

	// Two months, and one more to compare the second with.
	if len(*sent) != 1 || (*sent)[0].Query != "endDate=2026-11-30&limit=100&start=0&startDate=2026-09-01" {
		t.Fatalf("requests = %+v", *sent)
	}
}

func TestConnectHistorySaysThatOlderActivitiesAreMissing(t *testing.T) {
	t.Parallel()

	full := "[" + strings.Repeat(`{"activityId":1},`, maxConnectActivities-1) + `{"activityId":1}]`

	for _, tc := range []struct {
		name  string
		pages int // full ones Connect has
		read  int
		err   string
	}{
		{name: "nothing", read: 0},
		{name: "less than the limit", pages: connectPages - 1, read: (connectPages - 1) * maxConnectActivities},
		{name: "at the limit", pages: connectPages, read: connectPages * maxConnectActivities, err: "only the newest 1000 activities were read; older ones are missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			answered := 0
			access, _ := connectAccess(t, "", func(*http.Request) *http.Response {
				body := "[]"
				if answered < tc.pages {
					body = full
				}

				answered++

				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
			})

			got, err := ConnectHistory(t.Context(), access, time.Time{}, time.Time{})
			if len(got) != tc.read || (err == nil) != (tc.err == "") || err != nil && err.Error() != tc.err {
				t.Fatalf("read %d, want %d: %v", len(got), tc.read, err)
			}
		})
	}
}

func TestCoverageNamesEverythingLeftOut(t *testing.T) {
	t.Parallel()

	h := &ActivityHistory{Pending: 2, Errors: []string{"synthetic"}}
	if got := h.coverage(); got.Pending != 2 || !slices.Equal(got.Errors, h.Errors) {
		t.Fatalf("coverage = %+v", got)
	}
}

func TestStrengthReadsTheNewestTwentyFromConnect(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)
	a := StrengthAction{history: historyTask{account: func() AccountAccess { return access }}}

	entry := HistoryEntry{Sport: sportTraining, SubSport: subStrength, Source: "connect", ConnectID: 1001}
	h := &ActivityHistory{Activities: slices.Repeat([]HistoryEntry{entry}, maxStrengthConnect+3)}

	got, err := a.report(t.Context(), h, "")
	if err != nil {
		t.Fatal(err)
	}

	if got.Workouts != maxStrengthConnect || got.NotRead != 3 || got.WithoutSets != 0 || len(*sent) != maxStrengthConnect {
		t.Fatalf("workouts=%d not read=%d without sets=%d requests=%d", got.Workouts, got.NotRead, got.WithoutSets, len(*sent))
	}
}

// Garmin can need seconds for an answer, and others want to use the watch meanwhile.
func TestNoAnalysisHoldsTheWatchWhileGarminAnswers(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	jobs, _, _ := managedActivityTest(t, 1)

	var asked atomic.Int32

	client := testdump.HealthClient(t, "")
	garmin := client.HTTP.Transport
	client.HTTP.Transport = weightTransport(func(req *http.Request) (*http.Response, error) {
		asked.Add(1)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		if _, err := jobs.watch.Connect(ctx); err != nil {
			t.Errorf("%s: the watch is not free: %v", req.URL.Path, err)
		}

		return garmin.RoundTrip(req)
	})

	account := func() AccountAccess {
		return AccountAccess{Client: client, DisplayName: func(context.Context) (string, error) { return "fixture-health", nil }}
	}
	history := historyTask{jobs: jobs, watch: jobs.watch, account: account, wait: true}

	for name, run := range map[string]func() error{
		"activities": func() error {
			_, err := (ActivityHistoryAction{history: history}).Run(t.Context(), HistoryQuery{Connect: true})
			return err
		},
		"resting heart rate": func() error {
			_, err := (TrainingLoadAction{history: history}).Run(t.Context(), LoadInputs{MaxHR: 180}, 7, false)
			return err
		},
		"strength sets": func() error {
			report, err := (StrengthAction{history: history, profile: fit.MustProfile()}).Run(t.Context(), "", true)
			if err == nil && report.Workouts == 0 {
				t.Error("no sets were read")
			}

			return err
		},
	} {
		asked.Store(0)

		if err := run(); err != nil || asked.Load() == 0 {
			t.Errorf("%s: error %v after %d requests", name, err, asked.Load())
		}
	}
}

// fromWatch is the source of an entry whose file is on the watch.
const fromWatch = "watch"

// failingReads is a watch whose files cannot be read.
type failingReads struct {
	device.Device

	err   error
	reads int
}

func (d *failingReads) Read(context.Context, string) ([]byte, error) {
	d.reads++
	return nil, d.err
}

func (*failingReads) Close() error { return nil }

func TestStrengthEndsWithTheWatchButNotWithAFile(t *testing.T) {
	t.Parallel()

	missing := errors.New("no watch connected")
	unreadable := errors.New("synthetic read failure")

	for _, tt := range []struct {
		name       string
		open, read error
		reads      int
		err        error
		lines      []string
	}{
		{name: "files that cannot be read", read: unreadable, reads: 2, lines: []string{"new.fit: synthetic read failure", "old.fit: synthetic read failure"}},
		{name: "lost watch", read: device.ErrDisconnected, reads: 1, err: device.ErrDisconnected},
		{name: "no watch", open: missing, err: missing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dev := &failingReads{err: tt.read}
			watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, tt.open })
			t.Cleanup(watch.Drop)

			h := &ActivityHistory{Activities: []HistoryEntry{
				{File: "new.fit", Sport: sportTraining, SubSport: subStrength, Source: fromWatch},
				{File: "old.fit", Sport: sportTraining, SubSport: subStrength, Source: fromWatch},
			}}

			report, err := (StrengthAction{history: historyTask{watch: watch}, profile: fit.MustProfile()}).report(t.Context(), h, "")
			if !errors.Is(err, tt.err) || (report == nil) != (tt.err != nil) || dev.reads != tt.reads {
				t.Fatalf("report=%+v error=%v after %d reads", report, err, dev.reads)
			}

			if report != nil && !slices.Equal(report.Errors, tt.lines) {
				t.Fatalf("errors=%q", report.Errors)
			}
		})
	}
}

// Connect keeps the sets as the person edited them, so they win over the file.
func TestStrengthReadsTheFileUnlessConnectHasTheSets(t *testing.T) {
	t.Parallel()

	files := testdump.Root(t)
	if err := os.WriteFile(filepath.Join(files, "GARMIN", "Activity", "GYM.FIT"), strengthFile(t), 0o600); err != nil {
		t.Fatal(err)
	}

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(files) })
	t.Cleanup(watch.Drop)

	access, _ := connectAccess(t, "", nil)
	action := StrengthAction{history: historyTask{watch: watch, account: func() AccountAccess { return access }}, profile: fit.MustProfile()}

	for connectID, weight := range map[int64]float64{0: 45, 1001: 40} {
		h := &ActivityHistory{Activities: []HistoryEntry{{File: "GYM.FIT", Sport: sportTraining, SubSport: subStrength, Source: fromWatch, ConnectID: connectID}}}

		report, err := action.report(t.Context(), h, "")
		if err != nil || len(report.Errors) != 0 || len(report.Exercises) != 1 || report.Exercises[0].Sessions[0].TopKg != weight {
			t.Errorf("activity %d: %+v, %v", connectID, report, err)
		}
	}
}
