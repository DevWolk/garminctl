package activities

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	dayOne     = "2000-01-01"
	dayTwo     = "2000-01-02"
	runningKey = "running"
	gymKey     = "strength_training" // Garmin Connect's type key
)

// accountActions are the actions over account. They have no watch.
func accountActions(account Account) Actions {
	return New(nil, new(ActivityCoordinator), Ports{Account: func() Account { return account }})
}

func TestConnectActivitiesQuery(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", nil)

	list, err := accountActions(account).ConnectActivities.Run(t.Context(), ConnectQuery{Limit: 500, From: dayOne, To: dayTwo, Type: runningKey, Search: "Fixture Run"})
	if err != nil {
		t.Fatal(err)
	}

	if len(list) != 2 || list[0].ID != 1001 || list[0].Type != gymKey || list[1].DistanceM != 5000 {
		t.Fatalf("list = %+v", list)
	}

	q := testdump.LastRequest(t, *sent, http.MethodGet, "/activitylist-service/").Query
	for _, want := range []string{"limit=100", "start=0", "startDate=2000-01-01", "endDate=2000-01-02", "activityType=running", "search=Fixture+Run"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q lacks %q", q, want)
		}
	}

	if _, err := accountActions(account).ConnectActivities.Run(t.Context(), ConnectQuery{From: "01.01.2000"}); err == nil {
		t.Fatal("a bad date was accepted")
	}
}

// Connect has one filter for main types and one for sub types, and refuses a type in the wrong one.
func TestConnectActivitiesOfOneType(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]string{
		runningKey: "activityType=running&limit=20&start=0",
		gymKey:     "activitySubType=strength_training&limit=20&start=0",
	} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			account, sent := testdump.RecordedClient(t, "", nil)
			if _, err := accountActions(account).ConnectActivities.Run(t.Context(), ConnectQuery{Type: key}); err != nil {
				t.Fatal(err)
			}

			if got := testdump.LastRequest(t, *sent, http.MethodGet, "/activitylist-service/").Query; got != want {
				t.Errorf("query = %q, want %q", got, want)
			}
		})
	}

	account, _ := testdump.RecordedClient(t, "", nil)
	if _, err := accountActions(account).ConnectActivities.Run(t.Context(), ConnectQuery{Type: "no_such_type"}); refusal.KindOf(err) != refusal.Invalid {
		t.Errorf("an unknown type: %v", err)
	}
}

func TestConnectActivityDetail(t *testing.T) {
	t.Parallel()

	account, _ := testdump.RecordedClient(t, "", nil)

	d, err := accountActions(account).ConnectActivity.Run(t.Context(), 1001)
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

	account, _ := testdump.RecordedClient(t, "", func(req *http.Request) *http.Response {
		if strings.HasSuffix(req.URL.Path, "/weather") || strings.HasPrefix(req.URL.Path, "/gear-service/") {
			return &http.Response{StatusCode: http.StatusInternalServerError, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("down")), Request: req}
		}

		return nil
	})

	d, err := accountActions(account).ConnectActivity.Run(t.Context(), 1001)
	if err != nil {
		t.Fatal(err)
	}

	if d.Weather != nil || d.Gear != nil || len(d.Errors) != 2 || !strings.HasPrefix(d.Errors[0], "weather: ") || !strings.HasPrefix(d.Errors[1], "gear: ") {
		t.Fatalf("weather = %+v, gear = %+v, errors = %v", d.Weather, d.Gear, d.Errors)
	}
}

func TestConnectActivityNamesItsGear(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", func(req *http.Request) *http.Response {
		if !strings.HasPrefix(req.URL.Path, "/gear-service/") {
			return nil
		}

		gear := `[{"uuid":"g1","displayName":"Fixture Shoes","customMakeModel":"Fixture One"},{"uuid":"g2","displayName":"","customMakeModel":"Fixture Bike"}]`

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(gear)), Request: req}
	})

	d, err := accountActions(account).ConnectActivity.Run(t.Context(), 1001)
	if err != nil {
		t.Fatal(err)
	}

	if want := []UsedGear{{ID: "g1", Name: "Fixture Shoes"}, {ID: "g2", Name: "Fixture Bike"}}; !slices.Equal(d.Gear, want) {
		t.Fatalf("gear = %+v", d.Gear)
	}

	if q := testdump.LastRequest(t, *sent, http.MethodGet, "/gear-service/gear/filterGear").Query; q != "activityId=1001" {
		t.Fatalf("gear query %q", q)
	}
}

func TestUpdateActivitySendsOnlyChangedFields(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", nil)
	name, rpe := "Renamed", 8

	if _, err := accountActions(account).UpdateActivity.Run(t.Context(), 1001, ActivityChange{Name: &name, Type: runningKey, RPE: &rpe, Feel: "Weak"}); err != nil {
		t.Fatal(err)
	}

	var body map[string]any
	if err := json.Unmarshal([]byte(testdump.LastRequest(t, *sent, http.MethodPut, "/activity-service/activity/1001").Body), &body); err != nil {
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
		if _, err := accountActions(account).UpdateActivity.Run(t.Context(), 1001, ch); err == nil {
			t.Errorf("change %+v was accepted", ch)
		}
	}
}

func TestSetExercisesBody(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", nil)

	sets := []SetSpec{{Category: "bench_press", Exercise: "barbell_bench_press", Reps: 8, WeightKg: 42.5, DurationSec: 30}, {Type: "rest", DurationSec: 90}, {Reps: 12}}
	if _, err := accountActions(account).SetExercises.Run(t.Context(), 1001, sets); err != nil {
		t.Fatal(err)
	}

	body := testdump.LastRequest(t, *sent, http.MethodPut, "/activity-service/activity/1001/exerciseSets").Body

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

	if _, err := accountActions(account).SetExercises.Run(t.Context(), 1001, []SetSpec{{Type: "warmup"}}); err == nil {
		t.Fatal("an unknown set type was accepted")
	}
}

func TestDeleteActivityReadsBeforeDeleting(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", nil)

	act, err := accountActions(account).DeleteActivity.Run(t.Context(), 1001)
	if err != nil {
		t.Fatal(err)
	}

	if act.Name != "Fixture Strength" {
		t.Fatalf("deleted = %+v", act)
	}

	testdump.LastRequest(t, *sent, http.MethodDelete, "/activity-service/activity/1001")
}

func TestImportChecksFormatAndHeaders(t *testing.T) {
	t.Parallel()

	duplicate := false
	account, sent := testdump.RecordedClient(t, "", func(req *http.Request) *http.Response {
		if duplicate && strings.HasPrefix(req.URL.Path, "/upload-service/") {
			return &http.Response{StatusCode: http.StatusConflict, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}
		}

		return nil
	})

	gpx := []byte(`<?xml version="1.0"?><gpx version="1.1"><trk><name>t</name></trk></gpx>`)

	got, err := accountActions(account).Import.Run(t.Context(), `C:\tracks\ride.GPX`, gpx)
	if err != nil {
		t.Fatal(err)
	}

	if got.Format != "gpx" || len(got.Activities) != 1 || got.Activities[0] != 1002 {
		t.Fatalf("imported = %+v", got)
	}

	r := testdump.LastRequest(t, *sent, http.MethodPost, "/upload-service/upload/gpx")
	if r.Header.Get("NK") != "NT" || r.Header.Get("Origin") == "" || !strings.Contains(r.Body, `filename="ride.GPX"`) {
		t.Fatalf("upload headers %v, body %q", r.Header, r.Body[:min(len(r.Body), 200)])
	}

	duplicate = true

	got, err = accountActions(account).Import.Run(t.Context(), "ride.gpx", gpx)
	if err != nil || !got.Duplicate {
		t.Fatalf("duplicate = %+v, %v", got, err)
	}

	for name, data := range map[string][]byte{"ride.fit": gpx, "ride.tcx": gpx, "ride.kml": gpx, "ride.gpx": nil} {
		if _, err := accountActions(account).Import.Run(t.Context(), name, data); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestGearAndLink(t *testing.T) {
	t.Parallel()

	account, sent := testdump.RecordedClient(t, "", nil)

	gear, err := accountActions(account).Gear.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := Gear{ID: "g1", Name: "Fixture Shoes", Type: "Shoes", Status: "active", Make: "Fixture", Since: dayOne, MaxKm: 800, DistanceKm: 123.4, Activities: 17}
	if len(gear) != 1 || gear[0] != want {
		t.Fatalf("gear = %+v", gear)
	}

	if q := testdump.LastRequest(t, *sent, http.MethodGet, "/gear-service/gear/filterGear").Query; q != "userProfilePk=4242" {
		t.Fatalf("gear query %q", q)
	}

	if err := accountActions(account).LinkGear.Run(t.Context(), "g1", 1001, false); err != nil {
		t.Fatal(err)
	}

	testdump.LastRequest(t, *sent, http.MethodPut, "/gear-service/gear/link/g1/activity/1001")

	if err := accountActions(account).LinkGear.Run(t.Context(), "g1", 1001, true); err != nil {
		t.Fatal(err)
	}

	testdump.LastRequest(t, *sent, http.MethodPut, "/gear-service/gear/unlink/g1/activity/1001")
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

	account, _ := testdump.RecordedClient(t, "", func(req *http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}
	})
	actions := accountActions(account)

	_, read := actions.ConnectActivity.Run(t.Context(), 7)
	_, edit := actions.SetExercises.Run(t.Context(), 7, []SetSpec{{Reps: 5}})

	for name, err := range map[string]error{"read": read, "sets": edit} {
		if refusal.KindOf(err) != refusal.Missing || err.Error() != "no activity 7 in Garmin Connect" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
