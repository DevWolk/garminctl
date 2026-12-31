package health

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func act(file, sport string, start time.Time, sec, meters float64, avgHR, maxHR, ascent int) ActivitySummary {
	return ActivitySummary{File: file, Sport: sport, Start: start, Timer: sec, Elapsed: sec, Distance: meters, AvgHR: avgHR, MaxHR: maxHR, Ascent: ascent}
}

var analysisDay = time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)

func TestCompare(t *testing.T) {
	t.Parallel()

	a := act("a.fit", runningKey, analysisDay, 1800, 5000, 150, 170, 20)
	b := act("b.fit", runningKey, analysisDay.AddDate(0, 0, 2), 1890, 5000, 160, 175, 20)
	c := act("c.fit", runningKey, analysisDay.AddDate(0, 0, 4), 2400, 5000, 140, 168, 0)

	got := Compare([]ActivitySummary{a, b, c})

	levels := map[string]string{}
	for _, m := range got.Metrics {
		levels[m.Metric] = m.Level
	}

	want := map[string]string{"time": "large", "distance": "similar", "pace": "large", "avgHr": "moderate", "maxHr": "similar", "ascent": "similar"}
	for k, v := range want {
		if levels[k] != v {
			t.Errorf("%s = %q, want %q (%+v)", k, levels[k], v, got.Metrics)
		}
	}

	if ascent := got.Metrics[len(got.Metrics)-1]; !reflect.DeepEqual(ascent.Values, []*float64{new(20.0), new(20.0), nil}) {
		t.Errorf("ascent = %+v", ascent.Values)
	}

	var compared []string
	for _, m := range Compare([]ActivitySummary{a, act("d.fit", runningKey, analysisDay, 1800, 5000, 0, 0, 0)}).Metrics {
		compared = append(compared, m.Metric)
	}

	if want := []string{"time", "distance", "pace"}; !slices.Equal(compared, want) {
		t.Errorf("an activity without heart rate and ascent is compared by %v, want %v", compared, want)
	}
}

func TestFindSimilar(t *testing.T) {
	t.Parallel()

	target := act("t.fit", runningKey, analysisDay, 1800, 5000, 150, 170, 40)
	pool := []ActivitySummary{
		target,
		act("same.fit", runningKey, analysisDay, 1800, 5000, 150, 170, 40),
		act("close.fit", runningKey, analysisDay, 1980, 5400, 150, 170, 48),
		act("long.fit", runningKey, analysisDay, 3600, 10000, 150, 170, 40),
		act("walk.fit", "walking", analysisDay, 1800, 5000, 110, 120, 40),
	}

	got := FindSimilar(target, pool, 5)
	if len(got) != 2 || got[0].File != "same.fit" || got[0].Score != 1 || got[1].File != "close.fit" {
		t.Fatalf("similar = %+v", got)
	}
}

func TestVolumeISOWeeksIn53WeekYear(t *testing.T) {
	t.Parallel()

	// 2026 has 53 ISO weeks; 2027-01-03 is the Sunday of 2026-W53.
	acts := []ActivitySummary{
		act("w53.fit", runningKey, time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC), 3600, 10000, 150, 170, 0),
		act("w52.fit", runningKey, time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC), 1800, 5000, 150, 170, 0),
		act("w52b.fit", "walking", time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC), 1800, 3000, 100, 120, 0),
	}

	got, err := Volume(acts, PeriodWeek, time.Time{}, time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC), 2)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 2 || got[0].Label != "2026-W53" || got[1].Label != "2026-W52" || got[0].From != "2026-12-28" || got[0].To != "2027-01-03" {
		t.Fatalf("periods = %+v", got)
	}

	if got[0].Total.Count != 1 || got[1].Total.Count != 2 || got[1].Sports["walking"].DistanceM != 3000 {
		t.Fatalf("totals = %+v / %+v", got[0].Total, got[1])
	}

	if p := got[0].Change.DurationPct; p == nil || *p != 0 {
		t.Fatalf("change = %+v", got[0].Change)
	}

	if p := got[0].Change.DistancePct; p == nil || math.Abs(*p-25) > 0.01 {
		t.Fatalf("distance change = %v", *p)
	}
}

func TestVolumeMonthAndRange(t *testing.T) {
	t.Parallel()

	acts := []ActivitySummary{
		act("nov.fit", runningKey, time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC), 3600, 10000, 150, 170, 0),
		act("oct.fit", runningKey, time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC), 3600, 10000, 150, 170, 0),
	}

	got, err := Volume(acts, PeriodMonth, time.Time{}, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), 2)
	if err != nil || len(got) != 2 || got[0].Label != "2026-11" || got[0].Total.Count != 1 || got[1].Label != "2026-10" || got[1].Total.Count != 1 {
		t.Fatalf("months = %+v, %v", got, err)
	}

	got, err = Volume(acts, PeriodRange, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), 0)
	if err != nil || len(got) != 1 || got[0].Label != "2026-11-01..2026-11-30" || got[0].Total.Count != 1 || got[0].Change.CountPct == nil || *got[0].Change.CountPct != 0 {
		t.Fatalf("range = %+v, %v", got, err)
	}

	if _, err := Volume(acts, "year", time.Time{}, analysisDay, 1); err == nil {
		t.Fatal("an unknown period was accepted")
	}
}

func TestLoadModel(t *testing.T) {
	t.Parallel()

	in := LoadInputs{RestHR: 50, MaxHR: 200}
	hour := act("h.fit", runningKey, analysisDay, 3600, 10000, 176, 190, 0) // threshold 180: IF 126/130

	if tss := HRTSS(hour, LoadInputs{RestHR: 50, ThresholdHR: 180}); math.Abs(tss-93.94) > 0.01 {
		t.Fatalf("hrTSS = %.2f", tss)
	}

	acts := []ActivitySummary{hour, act("nohr.fit", "walking", analysisDay, 3600, 4000, 0, 0, 0)}

	m, err := Load(acts, in, analysisDay.AddDate(0, 0, 1), 2)
	if err != nil {
		t.Fatal(err)
	}

	if m.Inputs.ThresholdHR != 180 || m.WithoutHR != 1 || len(m.Days) != 2 {
		t.Fatalf("model = %+v", m)
	}

	d0, d1 := m.Days[0], m.Days[1]
	if d0.TSS != 93.94 || d0.CTL != round2(93.94/42) || d0.ATL != round2(93.94/7) || d1.TSS != 0 || d1.ATL >= d0.ATL || d1.TSB >= 0 {
		t.Fatalf("days = %+v", m.Days)
	}

	if _, err := Load(acts, LoadInputs{RestHR: 60, MaxHR: 60}, analysisDay, 1); err == nil {
		t.Fatal("a threshold below rest was accepted")
	}
}

func TestCardiacDrift(t *testing.T) {
	t.Parallel()

	var pts []TrackPoint

	for i := range 3601 {
		hr := 140
		if i > 1800 {
			hr = 154 // 10 % more heart rate for the same speed
		}

		pts = append(pts, TrackPoint{T: float64(i), Spd: new(3.0), HR: hr})
	}

	d, err := CardiacDrift(append(pts, TrackPoint{T: 3601, HR: 200})) // the last record has no speed
	if err != nil {
		t.Fatal(err)
	}

	if d.Level != "moderate" || math.Abs(d.Pct-9.09) > 0.05 {
		t.Fatalf("drift = %+v", d)
	}

	if _, err := CardiacDrift(pts[:1800]); err == nil {
		t.Fatal("a 30-minute effort was measured")
	}
}

func TestClimbs(t *testing.T) {
	t.Parallel()

	var pts []TrackPoint

	alt := 100.0

	for i := range 1200 {
		dist := float64(i) * 2 // 2 m/s
		if i >= 200 && i < 700 {
			alt += 2 * 0.06 // 6 % for 1000 m
		}

		pts = append(pts, TrackPoint{T: float64(i), Dist: new(dist), Alt: new(alt)})
	}

	got := Climbs(pts)
	if len(got) != 1 {
		t.Fatalf("climbs = %+v", got)
	}

	c := got[0]
	if c.GainM < 55 || c.GainM > 61 || c.GradePct < 5 || c.GradePct > 6.5 || c.VAM < 380 || c.VAM > 440 {
		t.Fatalf("climb = %+v", c)
	}

	if flat := Climbs(pts[:150]); len(flat) != 0 {
		t.Fatalf("flat climbs = %+v", flat)
	}
}

func TestStrengthProgress(t *testing.T) {
	t.Parallel()

	if e := E1RM(100, 5); math.Abs(e-116.67) > 0.01 || E1RM(100, 1) != 100 || E1RM(0, 5) != 0 {
		t.Fatalf("e1RM = %v", e)
	}

	const bench = "BENCH_PRESS/BARBELL_BENCH_PRESS"

	workouts := []StrengthWorkout{
		{Date: "2026-11-10", Source: "b.fit", Sets: []StrengthSet{{Exercise: bench, Reps: 8, WeightKg: 60}, {Exercise: bench, Reps: 8, WeightKg: 60}}},
		{Date: "2026-11-03", Source: "a.fit", Sets: []StrengthSet{{Exercise: bench, Reps: 6, WeightKg: 57.5}, {Exercise: "SQUAT/BARBELL_BACK_SQUAT", Reps: 5, WeightKg: 30}}},
	}

	got := StrengthProgress(workouts, "bench")
	if len(got) != 1 || len(got[0].Sessions) != 2 || got[0].Sessions[0].Date != "2026-11-03" {
		t.Fatalf("progress = %+v", got)
	}

	p := got[0]
	if p.BestE1RM != 76 || p.TrendPct == nil || p.NextKg != 62.5 {
		t.Fatalf("bench = %+v trend %v", p, *p.TrendPct)
	}

	squat := StrengthProgress(workouts, "squat")
	if len(squat) != 1 || squat[0].NextKg != 30 {
		t.Fatalf("squat = %+v", squat)
	}
}

// strengthFile is an activity: ten bench presses at 45 kg, a rest and the session.
func strengthFile(t *testing.T) []byte {
	t.Helper()

	cat, name, ok := fit.MustProfile().Exercise("BENCH_PRESS", "BARBELL_BENCH_PRESS")
	if !ok {
		t.Fatal("no bench press in the profile")
	}

	b := fit.NewBuilder(21217, true)
	fields := []fit.FieldDef{
		{Num: 0, Size: 4, BaseType: fit.BaseUint32},
		{Num: 3, Size: 2, BaseType: fit.BaseUint16},
		{Num: 4, Size: 2, BaseType: fit.BaseUint16},
		{Num: 5, Size: 1, BaseType: fit.BaseUint8},
		{Num: 7, Size: 2, BaseType: fit.BaseUint16},
		{Num: 8, Size: 2, BaseType: fit.BaseUint16},
	}

	for _, v := range []map[uint8]any{
		{0: 45000, 3: 10, 4: 45 * 16, 5: 1, 7: cat, 8: name},
		{0: 90000, 5: 0},
	} {
		if err := b.Write(225, fields, v); err != nil {
			t.Fatal(err)
		}
	}

	if err := b.Write(18, []fit.FieldDef{{Num: 2, Size: 4, BaseType: fit.BaseUint32}}, map[uint8]any{2: fit.Timestamp(analysisDay)}); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

// The first minute has no altitude, as when the watch still looks for satellites, and a
// record in between has no distance.
func TestAMissingAltitudeIsNoClimb(t *testing.T) {
	t.Parallel()

	var flat []TrackPoint

	for i := range 600 {
		p := TrackPoint{T: float64(i), Dist: new(3 * float64(i))}
		if i >= 60 {
			p.Alt = new(180.0)
		}

		flat = append(flat, p)
	}

	flat[300].Dist = nil

	if got := Climbs(flat); len(got) != 0 {
		t.Fatalf("climbs = %+v", got)
	}
}

func TestARecordKeepsAMeasuredZero(t *testing.T) {
	t.Parallel()

	record := func(fields ...fit.NamedField) *fit.NamedMessage { return &fit.NamedMessage{Fields: fields} }

	for want, message := range map[string]*fit.NamedMessage{
		`{"t":0}`: record(),
		`{"t":0,"spd":0,"alt":0,"dist":0,"cad":0}`: record(fit.NamedField{Name: "speed", Value: 0.0}, fit.NamedField{Name: "altitude", Value: 0.0}, fit.NamedField{Name: "distance", Value: 0.0}, fit.NamedField{Name: "cadence", Value: 0.0}),
	} {
		if got, err := json.Marshal(trackPoint(message, 0)); err != nil || string(got) != want {
			t.Errorf("point = %s, %v, want %s", got, err, want)
		}
	}
}

func TestAnActivityWithoutRecordsHasAnEmptyTrack(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.Root(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	if err := dev.Write(t.Context(), "GARMIN/Activity/gym.fit", strengthFile(t)); err != nil {
		t.Fatal(err)
	}

	for points, want := range map[int]string{10: `"points":[]`, 0: ""} {
		d, err := newActivityReader(fit.MustProfile(), watchsession.New(dev)).Activity(t.Context(), "gym.fit", points)
		if err != nil {
			t.Fatal(err)
		}

		data, err := json.Marshal(d)
		if err != nil || strings.Contains(string(data), "points") != (want != "") || !strings.Contains(string(data), want) {
			t.Errorf("%d points: %s, %v", points, data, err)
		}
	}
}

func TestStrengthSetsFromFIT(t *testing.T) {
	t.Parallel()

	f, err := fit.Decode(strengthFile(t))
	if err != nil {
		t.Fatal(err)
	}

	got := strengthSets(fit.MustProfile(), f)
	want := StrengthSet{Exercise: "BENCH_PRESS/BARBELL_BENCH_PRESS", Reps: 10, WeightKg: 45, DurationSec: 45}

	if len(got) != 1 || got[0] != want {
		t.Fatalf("sets = %+v", got)
	}

	for name, want := range map[string]string{"stretch90_90": "STRETCH_90_90", "45DegreePlank": "_45_DEGREE_PLANK"} {
		if got := upperSnake(name); got != want {
			t.Fatalf("upperSnake(%s) = %s, want %s", name, got, want)
		}
	}
}

// Connect's local start is the watch's zone at the time; the UTC start
// matches the watch file wherever the computer is.
func TestHistoryMergeUsesConnectUTC(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 11, 11, 15, 59, 0, 0, time.UTC)
	h := &ActivityHistory{Activities: []HistoryEntry{{ActivitySummary: act("w.fit", "walking", start, 978, 774, 60, 97, 0), Source: "watch"}}}

	h.MergeConnect([]ConnectActivity{{ID: 9, Type: "walking", Start: "2026-11-11 15:59:00", StartGMT: "2026-11-11 15:59:00", DurationSec: 978}})

	if h.Connect != 0 || len(h.Activities) != 1 || h.Activities[0].ConnectID != 9 {
		t.Fatalf("history = %+v", h)
	}

	if got := connectSummary(ConnectActivity{ID: 1, Start: "2026-11-11 16:59:00", StartGMT: "2026-11-11 15:59:00"}).Start; !got.Equal(start) {
		t.Fatalf("start = %v", got)
	}
}

func TestHistoryMergeAndFilter(t *testing.T) {
	t.Parallel()

	local := time.Date(2026, 11, 2, 8, 0, 0, 0, time.Local)
	h := &ActivityHistory{Activities: []HistoryEntry{{ActivitySummary: act("w.fit", runningKey, local, 1800, 5000, 150, 170, 0), Source: "watch"}}}

	h.MergeConnect([]ConnectActivity{
		{ID: 7, Type: runningKey, Start: "2026-11-02 08:01:00", DurationSec: 1800},
		{ID: 8, Type: gymKey, Start: "2026-11-01 18:00:00", DurationSec: 2400},
	})

	if h.Connect != 1 || len(h.Activities) != 2 || h.Activities[0].ConnectID != 7 || h.Activities[1].File != "connect:8" || h.Activities[1].Sport != "training" || !IsStrength(h.Activities[1].ActivitySummary) {
		t.Fatalf("history = %+v", h)
	}

	if got, missing := h.Find([]string{"CONNECT:8", "x.fit"}); len(got) != 1 || len(missing) != 1 {
		t.Fatalf("find = %v %v", got, missing)
	}

	h.filter(gymKey, time.Time{}, time.Time{}, 0)

	if len(h.Activities) != 1 {
		t.Fatalf("filtered = %+v", h.Activities)
	}

	if r := RestingHR([]DailyHealth{{RestingHR: new(50)}, {RestingHR: new(54)}, {}}); r != 52 {
		t.Fatalf("resting = %v", r)
	}
}

func TestDayRange(t *testing.T) {
	t.Parallel()

	from, to, err := DayRange("2026-11-01", "2026-11-03")
	if err != nil {
		t.Fatal(err)
	}

	if want := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local); !from.Equal(want) {
		t.Fatalf("from=%v want %v", from, want)
	}

	if want := time.Date(2026, 11, 4, 0, 0, 0, 0, time.Local); !to.Equal(want) {
		t.Fatalf("to=%v want %v", to, want)
	}

	if f, e, err := DayRange("", ""); err != nil || !f.IsZero() || !e.IsZero() {
		t.Fatalf("open range=%v %v %v", f, e, err)
	}

	for _, bad := range [][2]string{{"2026-11-03", "2026-11-01"}, {"11/01/2026", ""}, {"", "yesterday"}} {
		if _, _, err := DayRange(bad[0], bad[1]); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestAnActivityIsWithinTheDaysOfARange(t *testing.T) {
	t.Parallel()

	from, to, err := DayRange("2026-11-01", "2026-11-03")
	if err != nil {
		t.Fatal(err)
	}

	for start, want := range map[time.Time][3]bool{
		from.Add(-time.Second): {false, false, true},
		from:                   {true, true, true},
		to.Add(-time.Second):   {true, true, true},
		to:                     {false, true, false},
		{}:                     {false, false, false}, // a file that cannot be read
	} {
		a := ActivitySummary{Start: start}
		if got := [3]bool{a.within(from, to), a.within(from, time.Time{}), a.within(time.Time{}, to)}; got != want {
			t.Errorf("%v: %v, want %v", start, got, want)
		}
	}

	if !(ActivitySummary{}).within(time.Time{}, time.Time{}) {
		t.Error("without a range a file that cannot be read is left out")
	}
}

func TestStrengthReadsConnectSets(t *testing.T) {
	t.Parallel()

	access, sent := connectAccess(t, "", nil)
	a := StrengthAction{history: historyTask{account: func() AccountAccess { return access }}}
	start := time.Date(2026, 11, 2, 18, 0, 0, 0, time.UTC)
	h := &ActivityHistory{Activities: []HistoryEntry{
		{File: "a.fit", Sport: sportTraining, SubSport: subStrength, Start: start, Source: "journal", ConnectID: 1001},
		{File: "b.fit", Sport: sportTraining, SubSport: subStrength, Start: start.AddDate(0, 0, -2), Source: "journal"},
		{File: "c.fit", Sport: sportRunning, Start: start.AddDate(0, 0, -1), Source: "journal", ConnectID: 1000},
	}}

	got, err := a.report(t.Context(), h, "")
	if err != nil {
		t.Fatal(err)
	}

	if got.Workouts != 1 || got.WithoutSets != 1 || len(got.Exercises) != 1 || len(*sent) != 1 {
		t.Fatalf("report=%+v requests=%d", got, len(*sent))
	}

	if ex := got.Exercises[0]; ex.Exercise != "BENCH_PRESS/BARBELL_BENCH_PRESS" || ex.BestE1RM != 53.33 {
		t.Fatalf("exercise=%+v", ex)
	}
}

// Without a watch there is no file to blame.
func TestEffortNamesTheFileOnlyWhenItCannotBeRead(t *testing.T) {
	t.Parallel()

	failure := errors.New("no watch connected")
	a := EffortAction{watch: watchsession.NewManager(func(context.Context) (device.Device, error) { return nil, failure })}

	if _, err := a.Run(t.Context(), "RIDE.FIT"); err == nil || err.Error() != failure.Error() {
		t.Fatalf("error=%v", err)
	}
}
