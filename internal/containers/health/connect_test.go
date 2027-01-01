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
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	dayOne     = "2000-01-01"
	dayTwo     = "2000-01-02"
	runningKey = "running"
	gymKey     = "strength_training" // Garmin Connect's type key
)

func accountActions(access AccountAccess) Actions {
	return New(func() AccountAccess { return access })
}

// connectAccess is the account of a testdump.RecordedClient.
func connectAccess(t *testing.T, mode string, override func(*http.Request) *http.Response) (AccountAccess, *[]testdump.Request) {
	t.Helper()

	client, sent := testdump.RecordedClient(t, mode, override)

	return AccountAccess{
		Client:      client,
		DisplayName: func(context.Context) (string, error) { return "fixture-health", nil },
		ProfileID:   client.ProfileID,
	}, sent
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
	action := accountActions(access).LogHydration
	action.now = func() time.Time { return time.Date(2000, time.January, 2, 9, 30, 0, 0, time.Local) }

	h, err := action.Run(t.Context(), 250, dayOne)
	if err != nil {
		t.Fatal(err)
	}

	if h.ML == nil || *h.ML != 750 || h.Date != dayOne {
		t.Fatalf("hydration = %+v", h)
	}

	testdump.CheckDigest(t, []byte(testdump.LastRequest(t, *sent, http.MethodPut, "/usersummary-service/usersummary/hydration/log").Body), "869c6b4a32c8e13ff3b7b587ddb59cd6b745c603c39f4c675559f98511d021cd")

	for _, ml := range []float64{0, 5001, -6000} {
		if _, err := action.Run(t.Context(), ml, ""); err == nil {
			t.Errorf("%g ml was accepted", ml)
		}
	}

	noProfile, _ := connectAccess(t, "missing profile", nil)
	if _, err := accountActions(noProfile).LogHydration.Run(t.Context(), 250, ""); err == nil {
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

	testdump.LastRequest(t, *sent, http.MethodDelete, "/weight-service/weight/2000-01-02/byversion/5001")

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

	r := testdump.LastRequest(t, *sent, http.MethodGet, "/goal-service/")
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

	if h := testdump.LastRequest(t, *sent, http.MethodGet, "/badgechallenge-service/").Header.Get("Sec-Fetch-Site"); h != "" {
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
