package health

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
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

	return historyTask{
		jobs:      jobs,
		wait:      true,
		accessFor: func(*watchsession.Session) AccountAccess { return access },
		watch:     emptyWatch(t, nil),
	}, sent
}

// emptyWatch lends a watch without files, or fails to open one.
func emptyWatch(t *testing.T, failure error) *watchsession.Manager {
	t.Helper()

	root := t.TempDir()
	watch := watchsession.NewManager(func(context.Context) (device.Device, error) {
		if failure != nil {
			return nil, failure
		}

		return device.NewDirFS(root)
	})
	t.Cleanup(watch.Drop)

	return watch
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
	a := StrengthAction{history: historyTask{
		accessFor: func(*watchsession.Session) AccountAccess { return access },
		watch:     emptyWatch(t, nil),
	}}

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
