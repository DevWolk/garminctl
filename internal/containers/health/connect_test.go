package health

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	dayOne     = "2000-01-01"
	dayTwo     = "2000-01-02"
	runningKey = "running"
	gymKey     = "strength_training" // Garmin Connect's type key
)

type sentRequest struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   string
}

// accountActions are the actions over access. They have no watch.
func accountActions(access AccountAccess) Actions {
	return New(nil, new(ActivityCoordinator), func() AccountAccess { return access }, false, nil)
}

// connectAccess returns fixture account access that records every request, also those
// that run at once.
func connectAccess(t *testing.T, mode string, override func(*http.Request) *http.Response) (AccountAccess, *[]sentRequest) {
	t.Helper()

	client := testdump.HealthClient(t, mode)
	delegate := client.HTTP.Transport
	sent := &[]sentRequest{}

	var mu sync.Mutex

	client.HTTP.Transport = weightTransport(func(req *http.Request) (*http.Response, error) {
		var body []byte

		if req.Body != nil {
			b, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}

			body = b
			req.Body = io.NopCloser(strings.NewReader(string(b)))
		}

		mu.Lock()

		*sent = append(*sent, sentRequest{req.Method, req.URL.Path, req.URL.RawQuery, req.Header.Clone(), string(body)})

		mu.Unlock()

		if override != nil {
			if resp := override(req); resp != nil {
				return resp, nil
			}
		}

		return delegate.RoundTrip(req)
	})

	access := AccountAccess{
		Client:      client,
		DisplayName: func(context.Context) (string, error) { return "fixture-health", nil },
		ProfileID:   client.ProfileID,
	}

	return access, sent
}

func lastSent(t *testing.T, sent *[]sentRequest, method, prefix string) sentRequest {
	t.Helper()

	for _, r := range slices.Backward(*sent) {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			return r
		}
	}

	t.Fatalf("no %s %s request among %d", method, prefix, len(*sent))

	return sentRequest{}
}

func TestConnectActivitiesQuery(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	list, err := accountActions(access).ConnectActivities.Run(t.Context(), ConnectQuery{Limit: 500, From: dayOne, To: dayTwo, Type: runningKey, Search: "Fixture Run"})
	if err != nil {
		t.Fatal(err)
	}

	if len(list) != 2 || list[0].ID != 1001 || list[0].Type != gymKey || list[1].DistanceM != 5000 {
		t.Fatalf("list = %+v", list)
	}

	q := lastSent(t, sent, http.MethodGet, "/activitylist-service/").Query
	for _, want := range []string{"limit=100", "start=0", "startDate=2000-01-01", "endDate=2000-01-02", "activityType=running", "search=Fixture+Run"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q lacks %q", q, want)
		}
	}

	if _, err := accountActions(access).ConnectActivities.Run(t.Context(), ConnectQuery{From: "01.01.2000"}); err == nil {
		t.Fatal("a bad date was accepted")
	}
}

func TestConnectActivityDetail(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", nil)

	d, err := accountActions(access).ConnectActivity.Run(t.Context(), 1001)
	if err != nil {
		t.Fatal(err)
	}

	if d.RPE != 7 || d.Feel != "strong" || d.TrainingLoad != 35.5 || d.EffectLabel != "BASE" || len(d.Errors) != 0 {
		t.Fatalf("detail = %+v", d)
	}

	if len(d.Laps) != 1 || len(d.HRZones) != 2 {
		t.Fatalf("parts = %+v %+v", d.Laps, d.HRZones)
	}

	// Connect sent 61, 59 and 50 °F and 5 knots.
	weather := &Weather{Description: "Cloudy", TempC: new(16.1), FeelsLikeC: new(15.0), DewPointC: new(10.0), HumidityPct: new(70.0), WindKmh: new(9.3), WindFrom: "nw"}
	if !reflect.DeepEqual(d.Weather, weather) {
		t.Fatalf("weather = %+v", d.Weather)
	}

	wantSets := []ExerciseSet{
		{Type: "ACTIVE", Category: "BENCH_PRESS", Exercise: "BARBELL_BENCH_PRESS", Reps: 10, WeightKg: 40, DurationSec: 45},
		{Type: "REST", DurationSec: 90},
	}
	if !slices.Equal(d.Sets, wantSets) {
		t.Fatalf("sets = %+v", d.Sets)
	}

	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(b), "latitude") || strings.Contains(string(b), "1.5") {
		t.Fatalf("detail carries a location: %s", b)
	}
}

func TestConnectActivityNamesFailedParts(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", func(req *http.Request) *http.Response {
		if strings.HasSuffix(req.URL.Path, "/weather") {
			return &http.Response{StatusCode: http.StatusInternalServerError, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("down")), Request: req}
		}

		return nil
	})

	d, err := accountActions(access).ConnectActivity.Run(t.Context(), 1001)
	if err != nil {
		t.Fatal(err)
	}

	if d.Weather != nil || len(d.Errors) != 1 || !strings.HasPrefix(d.Errors[0], "weather: ") {
		t.Fatalf("weather = %+v, errors = %v", d.Weather, d.Errors)
	}
}

func TestUpdateActivitySendsOnlyChangedFields(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)
	name, rpe := "Renamed", 8

	if _, err := accountActions(access).UpdateActivity.Run(t.Context(), 1001, ActivityChange{Name: &name, Type: runningKey, RPE: &rpe, Feel: "Weak"}); err != nil {
		t.Fatal(err)
	}

	var body map[string]any
	if err := json.Unmarshal([]byte(lastSent(t, sent, http.MethodPut, "/activity-service/activity/1001").Body), &body); err != nil {
		t.Fatal(err)
	}

	if len(body) != 4 || body["activityName"] != "Renamed" || body["activityId"] != float64(1001) {
		t.Fatalf("body = %v", body)
	}

	summary, _ := body["summaryDTO"].(map[string]any)
	if len(summary) != 2 || summary["directWorkoutRpe"] != float64(80) || summary["directWorkoutFeel"] != float64(25) {
		t.Fatalf("summaryDTO = %v", summary)
	}

	typ, _ := body["activityTypeDTO"].(map[string]any)
	if typ["typeId"] != float64(1) || typ["typeKey"] != runningKey {
		t.Fatalf("activityTypeDTO = %v", typ)
	}

	bad := 11
	for _, ch := range []ActivityChange{{}, {RPE: &bad}, {Feel: "tired"}, {Type: "no_such_type"}} {
		if _, err := accountActions(access).UpdateActivity.Run(t.Context(), 1001, ch); err == nil {
			t.Errorf("change %+v was accepted", ch)
		}
	}
}

func TestSetExercisesBody(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	sets := []SetSpec{{Category: "bench_press", Exercise: "barbell_bench_press", Reps: 8, WeightKg: 42.5, DurationSec: 30}, {Type: "rest", DurationSec: 90}, {Reps: 12}}
	if _, err := accountActions(access).SetExercises.Run(t.Context(), 1001, sets); err != nil {
		t.Fatal(err)
	}

	body := lastSent(t, sent, http.MethodPut, "/activity-service/activity/1001/exerciseSets").Body

	var got struct {
		Sets []struct {
			StartTime string            `json:"startTime"`
			Exercises []json.RawMessage `json:"exercises"`
		} `json:"exerciseSets"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}

	// Connect refuses a set without a start time or an exercises list; sets
	// follow on from the UTC start.
	want := []string{"2000-01-02T10:00:00.0", "2000-01-02T10:00:30.0", "2000-01-02T10:02:00.0"}
	for i, s := range got.Sets {
		if s.StartTime != want[i] {
			t.Errorf("set %d startTime = %q, want %q", i+1, s.StartTime, want[i])
		}

		if s.Exercises == nil {
			t.Errorf("set %d has no exercises list", i+1)
		}
	}

	testdump.CheckDigest(t, []byte(body), "1ee1da0065273a898e5e6bac0ecb80993598fd2546e1d9a96ba639ffdaac8895")

	if _, err := accountActions(access).SetExercises.Run(t.Context(), 1001, []SetSpec{{Type: "warmup"}}); err == nil {
		t.Fatal("an unknown set type was accepted")
	}
}

func TestDeleteActivityReadsBeforeDeleting(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	act, err := accountActions(access).DeleteActivity.Run(t.Context(), 1001)
	if err != nil {
		t.Fatal(err)
	}

	if act.Name != "Fixture Strength" {
		t.Fatalf("deleted = %+v", act)
	}

	lastSent(t, sent, http.MethodDelete, "/activity-service/activity/1001")
}

func TestImportChecksFormatAndHeaders(t *testing.T) {
	t.Parallel()

	duplicate := false
	access, sent := connectAccess(t, "", func(req *http.Request) *http.Response {
		if duplicate && strings.HasPrefix(req.URL.Path, "/upload-service/") {
			return &http.Response{StatusCode: http.StatusConflict, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}
		}

		return nil
	})

	gpx := []byte(`<?xml version="1.0"?><gpx version="1.1"><trk><name>t</name></trk></gpx>`)

	got, err := accountActions(access).Import.Run(t.Context(), `C:\tracks\ride.GPX`, gpx)
	if err != nil {
		t.Fatal(err)
	}

	if got.Format != "gpx" || len(got.Activities) != 1 || got.Activities[0] != 1002 {
		t.Fatalf("imported = %+v", got)
	}

	r := lastSent(t, sent, http.MethodPost, "/upload-service/upload/gpx")
	if r.Header.Get("NK") != "NT" || r.Header.Get("Origin") == "" || !strings.Contains(r.Body, `filename="ride.GPX"`) {
		t.Fatalf("upload headers %v, body %q", r.Header, r.Body[:min(len(r.Body), 200)])
	}

	duplicate = true

	got, err = accountActions(access).Import.Run(t.Context(), "ride.gpx", gpx)
	if err != nil || !got.Duplicate {
		t.Fatalf("duplicate = %+v, %v", got, err)
	}

	for name, data := range map[string][]byte{"ride.fit": gpx, "ride.tcx": gpx, "ride.kml": gpx, "ride.gpx": nil} {
		if _, err := accountActions(access).Import.Run(t.Context(), name, data); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestDayAddsWellness(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", nil)

	d, err := accountActions(access).Day.Run(t.Context(), dayTwo, Oxygen, Breathing, Steps)
	if err != nil {
		t.Fatal(err)
	}

	want := &Day{
		SpO2:        &SpO2{Average: 95, Lowest: 89, Latest: 96, Sleep: 94},
		Respiration: &Respiration{Lowest: 11, Highest: 19, Waking: 15, Sleep: 13},
		Steps:       120,
		Hydration:   &Hydration{Date: dayTwo, ML: new(750.0), GoalML: 2000},
		Samples: map[string]Series{
			Oxygen:    {{946771200000, 95}, {946774800000, 94}},
			Breathing: {{946771200000, 14}, {946771440000, 15}},
			Steps:     {{946800000000, 120}, {946800900000, 0}},
		},
	}

	got := &Day{SpO2: d.SpO2, Respiration: d.Respiration, Steps: d.Steps, Hydration: d.Hydration, Samples: d.Samples, Errors: d.Errors}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wellness = %+v, want %+v", got, want)
	}

	access, _ = connectAccess(t, "empty", nil)

	d, err = accountActions(access).Day.Run(t.Context(), dayTwo, AllMeasures...)
	if err != nil {
		t.Fatal(err)
	}

	if want := (&Day{Date: dayTwo, Samples: map[string]Series{}}); !reflect.DeepEqual(d, want) {
		t.Fatalf("empty day = %+v", d)
	}

	if _, err := accountActions(access).Day.Run(t.Context(), dayTwo, "pulse"); err == nil || !strings.Contains(err.Error(), HeartRate) {
		t.Fatalf("unknown measure: %v", err)
	}
}

func TestASeriesHoldsWhatWasMeasured(t *testing.T) {
	t.Parallel()

	rows := []any{[]any{1.0, 40.0}, []any{2.0, nil}, []any{3.0, -1.0}, []any{4.0, 0.0}, []any{5.0}, []any{6.0, 61.0}}

	got := pairs(rows, 1)
	if want := (Series{{1, 40}, {4, 0}, {6, 61}}); !slices.Equal(got, want) {
		t.Fatalf("series = %v, want %v", got, want)
	}

	if span := got.span(); *span != (Span{Lowest: 0, Highest: 61, Average: 34}) {
		t.Fatalf("span = %+v", span)
	}

	if span := (Series{}).span(); span != nil {
		t.Fatalf("span without a sample = %+v", span)
	}
}

// Connect has no score and no deep sleep for this night, and 0 seconds awake.
func TestANightLeavesOutWhatConnectDoesNotHave(t *testing.T) {
	t.Parallel()

	level := func(start string, value any) map[string]any {
		return map[string]any{"startGMT": start, "activityLevel": value}
	}

	night, levels := sleepSummary(map[string]any{
		"dailySleepDTO": map[string]any{"sleepTimeSeconds": 25200.0, "deepSleepSeconds": nil, "lightSleepSeconds": 25200.0, "awakeSleepSeconds": 0.0},
		"sleepLevels": []any{
			level("2000-01-02T00:00:00.0", 1.0), level("2000-01-02T01:00:00.0", nil), level("2000-01-02T02:00:00.0", -1.0),
			level("", 2.0), level("2000-01-02T03:00:00.0", 0.0),
		},
	})

	if want := (&SleepSummary{TotalSec: 25200, LightSec: new(25200), AwakeSec: new(0)}); !reflect.DeepEqual(night, want) {
		t.Errorf("night = %+v, want %+v", night, want)
	}

	if want := (Series{{946771200000, 1}, {946782000000, 0}}); !slices.Equal(levels, want) {
		t.Errorf("levels = %v, want %v", levels, want)
	}

	if night, levels := sleepSummary(map[string]any{"dailySleepDTO": map[string]any{"sleepTimeSeconds": 0.0}}); night != nil || levels != nil {
		t.Errorf("a night without sleep = %+v, %v", night, levels)
	}
}

// emptyBlocks sends the steps of a day as Connect does when it no longer has the details.
type emptyBlocks struct{ Account }

func (a emptyBlocks) GetJSON(ctx context.Context, path string, out any) error {
	if strings.Contains(path, "/dailySummaryChart/") {
		return json.Unmarshal([]byte(`[{"startGMT":"2000-01-02T08:00:00.0","steps":0},{"startGMT":"2000-01-02T08:15:00.0","steps":0}]`), out)
	}

	return a.Account.GetJSON(ctx, path, out)
}

func TestADayWithoutDetailsHasNoSteps(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", nil)
	access.Client = emptyBlocks{access.Client}

	d, err := accountActions(access).Day.Run(t.Context(), dayTwo, Steps)
	if err != nil || d.Steps != 0 || len(d.Samples) != 0 {
		t.Fatalf("steps = %d, samples = %v, %v", d.Steps, d.Samples, err)
	}
}

func TestExtrasReadsOnlyTheGivenParts(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	x, err := accountActions(access).Extras.Run(t.Context(), ExtrasBadges, ExtrasBadges)
	if err != nil {
		t.Fatal(err)
	}

	if len(*sent) != 1 || x.Badges == nil || x.Records != nil || x.Weight != nil || x.VO2Max != 0 {
		t.Fatalf("extras = %+v after %d requests", x, len(*sent))
	}

	if _, err := accountActions(access).Extras.Run(t.Context(), "medals"); err == nil || !strings.Contains(err.Error(), ExtrasBadges) {
		t.Fatalf("unknown part: %v", err)
	}
}

func TestADayNamesEveryRequestThatFailed(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", func(req *http.Request) *http.Response {
		if strings.HasPrefix(req.URL.Path, "/userprofile-service/") {
			return nil
		}

		return &http.Response{StatusCode: http.StatusBadGateway, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("down"))}
	})

	d, err := accountActions(access).Day.Run(t.Context(), dayTwo, AllMeasures...)
	if err != nil {
		t.Fatal(err)
	}

	var failed []string

	for _, text := range d.Errors {
		what, _, _ := strings.Cut(text, ": ")
		failed = append(failed, what)
	}

	if want := []string{"heart rate", "stress", "sleep", "SpO2", "respiration", "steps", "hydration"}; !slices.Equal(failed, want) {
		t.Fatalf("failed = %q, want %q", failed, want)
	}
}

// Connect has samples of a day before it has the figures of the day.
func TestSamplesWithoutTheFiguresOfADayMakeNone(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", func(req *http.Request) *http.Response {
		for path, body := range map[string]string{
			"/daily/spo2/":        `{"averageSpO2":null,"spO2HourlyAverages":[[1,95]]}`,
			"/daily/respiration/": `{"highestRespirationValue":null,"respirationValuesArray":[[1,14],[2,-2]]}`,
		} {
			if strings.Contains(req.URL.Path, path) {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
			}
		}

		return nil
	})

	d, err := accountActions(access).Day.Run(t.Context(), dayTwo, Oxygen, Breathing)
	if err != nil {
		t.Fatal(err)
	}

	if want := map[string]Series{Oxygen: {{1, 95}}, Breathing: {{1, 14}}}; d.SpO2 != nil || d.Respiration != nil || !reflect.DeepEqual(d.Samples, want) {
		t.Fatalf("SpO2 %+v, respiration %+v, samples %v", d.SpO2, d.Respiration, d.Samples)
	}
}

// A day with readings but no sleep yet has null for the averages of the sleep, and
// null for water that nobody logged.
func TestADayLeavesOutWhatConnectDoesNotHave(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", func(req *http.Request) *http.Response {
		for path, body := range map[string]string{
			"/daily/spo2/":        `{"averageSpO2":95,"lowestSpO2":89,"latestSpO2":96,"avgSleepSpO2":null,"spO2HourlyAverages":null}`,
			"/daily/respiration/": `{"lowestRespirationValue":11,"highestRespirationValue":19,"avgWakingRespirationValue":15,"avgSleepRespirationValue":null}`,
			"/hydration/":         `{"valueInML":null,"goalInML":2000}`,
		} {
			if strings.Contains(req.URL.Path, path) {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
			}
		}

		return nil
	})

	d, err := accountActions(access).Day.Run(t.Context(), dayTwo)
	if err != nil {
		t.Fatal(err)
	}

	got, err := json.Marshal([]any{d.SpO2, d.Respiration, d.Hydration})
	if want := `[{"average":95,"lowest":89,"latest":96},{"lowest":11,"highest":19,"wakingAverage":15},{"date":"2000-01-02","goalMl":2000}]`; err != nil || string(got) != want {
		t.Fatalf("wellness = %s, %v, want %s", got, err, want)
	}
}

func TestLogHydration(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)
	now := time.Date(2000, time.January, 2, 9, 30, 0, 0, time.Local)

	h, err := accountActions(access).LogHydration.Run(t.Context(), 250, dayOne, now)
	if err != nil {
		t.Fatal(err)
	}

	if h.ML == nil || *h.ML != 750 || h.Date != dayOne {
		t.Fatalf("hydration = %+v", h)
	}

	testdump.CheckDigest(t, []byte(lastSent(t, sent, http.MethodPut, "/usersummary-service/usersummary/hydration/log").Body), "869c6b4a32c8e13ff3b7b587ddb59cd6b745c603c39f4c675559f98511d021cd")

	for _, ml := range []float64{0, 5001, -6000} {
		if _, err := accountActions(access).LogHydration.Run(t.Context(), ml, "", now); err == nil {
			t.Errorf("%g ml was accepted", ml)
		}
	}

	noProfile, _ := connectAccess(t, "missing profile", nil)
	if _, err := accountActions(noProfile).LogHydration.Run(t.Context(), 250, "", now); err == nil {
		t.Fatal("logged without a profile id")
	}
}

func TestDeleteWeighIn(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	w, err := accountActions(access).DeleteWeighIn.Run(t.Context(), dayTwo, 0)
	if err != nil {
		t.Fatal(err)
	}

	if w.ID != 5001 || w.Kg != 71.25 || w.Time != "12:00" {
		t.Fatalf("weigh-in = %+v", w)
	}

	lastSent(t, sent, http.MethodDelete, "/weight-service/weight/2000-01-02/byversion/5001")

	if _, _, err := accountActions(access).DeleteWeighIn.Preview(t.Context(), dayTwo, 9); err == nil {
		t.Fatal("an unknown id was accepted")
	}

	empty, _ := connectAccess(t, "empty", nil)
	if _, _, err := accountActions(empty).DeleteWeighIn.Preview(t.Context(), dayTwo, 0); err == nil {
		t.Fatal("a day without entries was accepted")
	}
}

func TestGoalsSendHeaderAndDropAccountFields(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	goals, err := accountActions(access).Goals.Run(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	b, _ := json.Marshal(goals)
	if len(goals) != 1 || strings.Contains(string(b), "4242") || !strings.Contains(string(b), "STEPS") {
		t.Fatalf("goals = %s", b)
	}

	r := lastSent(t, sent, http.MethodGet, "/goal-service/")
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || !strings.Contains(r.Query, "status=active") {
		t.Fatalf("goal request %v %q", r.Header, r.Query)
	}

	if _, err := accountActions(access).Goals.Run(t.Context(), "done"); err == nil {
		t.Fatal("an unknown status was accepted")
	}

	// The header stays on the goal request only.
	if _, err := accountActions(access).Challenges.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if h := lastSent(t, sent, http.MethodGet, "/badgechallenge-service/").Header.Get("Sec-Fetch-Site"); h != "" {
		t.Fatalf("challenge request carries Sec-Fetch-Site %q", h)
	}
}

func TestChallenges(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	c, err := accountActions(access).Challenges.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := []Challenge{
		{Kind: "badge", Status: "available", Name: "Fixture Steps", Start: dayOne, End: "2000-01-31", Progress: 12000, Target: 70000, Unit: "steps", Points: 4, Premium: true},
		{Kind: "badge", Status: "completed", Name: "Fixture Climb", Progress: 900, Target: 800, Unit: "m climbed", Points: 2, Joined: true, Earned: dayTwo},
		{Kind: "ad hoc", Status: "in progress", Name: "Fixture Duel", Start: dayOne, Rank: 1, Players: 2},
		{Kind: "ad hoc", Status: "past", Name: "Fixture Race", Start: dayOne, End: "2000-01-31", Rank: 2, Players: 5},
	}
	if !slices.Equal(c.Challenges, want) || len(c.Errors) != 0 {
		t.Fatalf("challenges = %+v", c)
	}

	// Badge lists refuse start 0; an ad hoc list would lose its first entry with 1.
	starts := map[string]string{}
	for _, r := range *sent {
		starts[path.Base(r.Path)] = r.Query
	}

	wantStarts := map[string]string{
		"non-completed": "start=1&includeExclusive=true&limit=50", "available": "start=1&includeExclusive=true&limit=50", "completed": "start=1&includeExclusive=true&limit=50",
		"nonCompleted": "start=0&limit=50", "historical": "start=0&limit=50", "inProgress": "start=1&limit=50",
	}
	if !maps.Equal(starts, wantStarts) {
		t.Fatalf("requests = %v", starts)
	}
}

func TestChallengeWithoutProgressEncodes(t *testing.T) {
	t.Parallel()

	got := challenge("ad hoc", "past", map[string]any{"adHocChallengeName": "Fixture race"})

	data, err := json.Marshal(got)
	if err != nil || string(data) != `{"kind":"ad hoc","status":"past","name":"Fixture race"}` {
		t.Fatalf("json = %s, %v", data, err)
	}
}

func TestGearAndLink(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)

	gear, err := accountActions(access).Gear.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := Gear{ID: "g1", Name: "Fixture Shoes", Type: "Shoes", Status: "active", Make: "Fixture", Since: dayOne, MaxKm: 800, DistanceKm: 123.4, Activities: 17}
	if len(gear) != 1 || gear[0] != want {
		t.Fatalf("gear = %+v", gear)
	}

	if q := lastSent(t, sent, http.MethodGet, "/gear-service/gear/filterGear").Query; q != "userProfilePk=4242" {
		t.Fatalf("gear query %q", q)
	}

	if err := accountActions(access).LinkGear.Run(t.Context(), "g1", 1001, false); err != nil {
		t.Fatal(err)
	}

	lastSent(t, sent, http.MethodPut, "/gear-service/gear/link/g1/activity/1001")

	if err := accountActions(access).LinkGear.Run(t.Context(), "g1", 1001, true); err != nil {
		t.Fatal(err)
	}

	lastSent(t, sent, http.MethodPut, "/gear-service/gear/unlink/g1/activity/1001")
}

func TestImportFormat(t *testing.T) {
	t.Parallel()

	fit := make([]byte, 16)
	copy(fit[8:], ".FIT")

	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"a.fit", fit, "fit"},
		{"a.tcx", []byte("<TrainingCenterDatabase>"), "tcx"},
		{"dir/a.GPX", []byte("<gpx>"), "gpx"},
	} {
		got, err := importFormat(c.name, c.data)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
}

func TestAnActivityThatConnectDoesNotHaveIsMissing(t *testing.T) {
	t.Parallel()

	access, _ := connectAccess(t, "", func(req *http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}
	})
	actions := accountActions(access)

	_, read := actions.ConnectActivity.Run(t.Context(), 7)
	_, edit := actions.SetExercises.Run(t.Context(), 7, []SetSpec{{Reps: 5}})

	for name, err := range map[string]error{"read": read, "sets": edit} {
		if refusal.KindOf(err) != refusal.Missing || err.Error() != "no activity 7 in Garmin Connect" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
