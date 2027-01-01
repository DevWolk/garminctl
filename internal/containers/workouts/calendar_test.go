package workouts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// fakeAccount answers Connect paths with canned JSON and records each call.
type fakeAccount struct {
	answers map[string]string // "METHOD path" → JSON
	calls   []string
	sent    map[string]any // "METHOD path" → decoded body
}

func newFakeAccount(answers map[string]string) *fakeAccount {
	return &fakeAccount{answers: answers, sent: map[string]any{}}
}

func (f *fakeAccount) answer(key string, out any) error {
	f.calls = append(f.calls, key)

	body, ok := f.answers[key]
	if !ok {
		return fmt.Errorf("unexpected request %s", key)
	}

	if out == nil || body == "" {
		return nil
	}

	return json.Unmarshal([]byte(body), out)
}

func (f *fakeAccount) GetJSON(_ context.Context, path string, out any) error {
	return f.answer(http.MethodGet+" "+path, out)
}

func (f *fakeAccount) SendJSON(_ context.Context, method, path string, in, out any) error {
	key := method + " " + path

	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}

		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}

		f.sent[key] = v
	}

	return f.answer(key, out)
}

func (f *fakeAccount) PostForm(_ context.Context, path string, out any) error {
	return f.answer(http.MethodPost+" "+path, out)
}

// december2026 holds a workout on the 1st, an activity and a workout on the
// 30th, and the first days of January as the month view shows them.
const decemberPath = "GET /calendar-service/year/2026/month/11"

const december2026 = `{"calendarItems":[
  {"itemType":"workout","date":"2026-12-01","id":501,"workoutId":42,"title":"Intervals"},
  {"itemType":"activity","date":"2026-12-30","id":7001,"title":"Morning run"},
  {"itemType":"workout","date":"2026-12-30","id":502,"workoutId":43,"title":"Long run"},
  {"itemType":"workout","date":"2027-01-02","id":503,"workoutId":44}]}`

func TestCalendarMonthKeepsItsOwnDays(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{decemberPath: december2026})

	cal, err := (MonthAction{acct}).Run(t.Context(), 2026, 12)
	if err != nil {
		t.Fatal(err)
	}

	if cal.From != "2026-12-01" || cal.To != "2026-12-31" || len(cal.Items) != 3 {
		t.Fatalf("month = %+v", cal)
	}

	if cal.Items[0].WorkoutID != 42 || cal.Items[1].WorkoutID != 0 || cal.Items[1].Type != "activity" {
		t.Fatalf("items = %+v", cal.Items)
	}

	if _, err := (MonthAction{acct}).Run(t.Context(), 2026, 13); err == nil {
		t.Fatal("month 13 accepted")
	}
}

func TestCalendarWeekSpansTwoMonths(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{
		decemberPath: december2026,
		"GET /calendar-service/year/2027/month/0": `{"calendarItems":[{"itemType":"workout","date":"2027-01-02","id":503,"workoutId":44},{"itemType":"workout","date":"2027-01-04","id":504,"workoutId":45}]}`,
	})

	week, err := (WeekAction{acct}).Run(t.Context(), time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	if week.From != "2026-12-28" || week.To != "2027-01-03" {
		t.Fatalf("week = %s..%s, want Monday 2026-12-28 to Sunday 2027-01-03", week.From, week.To)
	}

	var ids []int64
	for _, it := range week.Items {
		ids = append(ids, it.ID)
	}

	// 503 appears in both month answers but belongs to January only.
	if !slices.Equal(ids, []int64{7001, 502, 503}) {
		t.Fatalf("week items = %v", ids)
	}
}

func TestScheduleReturnsAnEntryAlreadyThere(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{decemberPath: december2026})

	got, err := (ScheduleAction{acct}).Run(t.Context(), 43, "2026-12-30")
	if err != nil {
		t.Fatal(err)
	}

	if !got.Existing || got.ScheduleID != 502 || got.Title != "Long run" {
		t.Fatalf("schedule = %+v", got)
	}

	if len(acct.calls) != 1 {
		t.Fatalf("calls = %v, want only the month read", acct.calls)
	}
}

func TestScheduleAddsAnEntry(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{
		decemberPath:                        december2026,
		"POST /workout-service/schedule/42": `{"workoutScheduleId":9001,"calendarDate":"2026-12-30"}`,
	})

	got, err := (ScheduleAction{acct}).Run(t.Context(), 42, "2026-12-30")
	if err != nil {
		t.Fatal(err)
	}

	if got.Existing || got.ScheduleID != 9001 || got.Date != "2026-12-30" {
		t.Fatalf("schedule = %+v", got)
	}

	if body, ok := acct.sent["POST /workout-service/schedule/42"].(map[string]any); !ok || body["date"] != "2026-12-30" {
		t.Fatalf("schedule body = %v", acct.sent)
	}

	if _, err := (ScheduleAction{acct}).Run(t.Context(), 42, "30.12.2026"); err == nil {
		t.Fatal("a date that is not YYYY-MM-DD was accepted")
	}
}

func TestRescheduleSendsTheEntryBack(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{
		"GET /workout-service/schedule/9001": `{"workoutScheduleId":9001,"calendarDate":"2026-12-30","ownerId":1,"workout":{"workoutId":42,"workoutName":"Intervals","workoutSegments":[]}}`,
		"PUT /workout-service/schedule/9001": ``,
	})

	got, err := (RescheduleAction{acct}).Run(t.Context(), 9001, "2027-01-05")
	if err != nil {
		t.Fatal(err)
	}

	if got.WorkoutID != 42 || got.Date != "2027-01-05" || got.Title != "Intervals" {
		t.Fatalf("reschedule = %+v", got)
	}

	body, ok := acct.sent["PUT /workout-service/schedule/9001"].(map[string]any)
	if !ok || body["calendarDate"] != "2027-01-05" || body["ownerId"] != 1.0 {
		t.Fatalf("PUT body = %v", body)
	}

	if w, ok := body["workout"].(map[string]any); !ok || len(w) != 1 || w["workoutId"] != 42.0 {
		t.Fatalf("PUT workout = %v, want only the id", body["workout"])
	}
}

func TestUnscheduleAndSend(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{
		"DELETE /workout-service/schedule/9001":       ``,
		"PUT /workout-service/schedule/sendtodevices": ``,
	})

	if err := (UnscheduleAction{acct}).Run(t.Context(), 9001); err != nil {
		t.Fatal(err)
	}

	if err := (SendScheduledAction{acct}).Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(acct.calls, []string{"DELETE /workout-service/schedule/9001", "PUT /workout-service/schedule/sendtodevices"}) {
		t.Fatalf("calls = %v", acct.calls)
	}
}

// scheduledPlanJSON has the shape Connect answers a plan start with: the
// owner, empty fields and every task of the plan.
const scheduledPlanJSON = `{"trainingPlanId":70,"name":"5K","description":"5K for beginners ","ownerDisplayName":"owner","ownerId":1,` +
	`"parentPlanId":7,"planPhases":null,"trainingPlanCategory":"STATIC","durationInWeeks":12,"avgWeeklyWorkouts":3,` +
	`"startDate":"2027-01-04T00:00:00.0","endDate":"2027-03-28T00:00:00.0","trainingType":{"typeId":2,"typeKey":"Running"},` +
	`"trainingSubType":{"subTypeKey":"5k"},"trainingLevel":{"levelKey":"Beginner"},"trainingVersion":{"versionName":"HeartRate"},` +
	`"trainingStatus":{"statusKey":"Scheduled"},"taskList":[{"taskNote":{"note":"Rest"},"taskWorkout":null},` +
	`{"taskNote":null,"taskWorkout":{"workoutId":42,"workoutName":"W01D2-Easy Run"}}]}`

func TestPlans(t *testing.T) {
	t.Parallel()

	acct := newFakeAccount(map[string]string{
		"GET /trainingplan-service/trainingplan/active-plans?startDate=2026-12-02":   `{"trainingPlanList":null}`,
		"POST /trainingplan-service/trainingplan/search?limit=100&locale=en&start=1": `{"trainingPlanList":[{"trainingPlanId":7}]}`,
		"GET /trainingplan-service/trainingplan/tasks/7?localeKey=en":                `{"taskList":[]}`,
		"GET /trainingplan-service/trainingplan/schedule/7?startDate=2027-01-04":     scheduledPlanJSON,
		"DELETE /trainingplan-service/trainingplan/trainingplan/70":                  ``,
	})

	a := New(acct, nil, nil)

	active, err := a.ActivePlans.Run(t.Context(), "2026-12-02")
	if err != nil || active == nil || len(active) != 0 {
		t.Fatalf("active = %v, %v; want an empty list", active, err)
	}

	found, err := a.SearchPlans.Run(t.Context(), 0, 500)
	if err != nil || len(found) != 1 {
		t.Fatalf("search = %v, %v", found, err)
	}

	if _, err := a.PlanTasks.Run(t.Context(), 7); err != nil {
		t.Fatal(err)
	}

	plan, err := a.StartPlan.Run(t.Context(), 7, "2027-01-04")
	if err != nil {
		t.Fatal(err)
	}

	want := Plan{
		ID: 70, Name: "5K", Description: "5K for beginners", Sport: "running", Goal: "5k", Level: "Beginner", Method: "HeartRate",
		Category: "STATIC", Weeks: 12, WeeklyWorkouts: 3, Status: "Scheduled", Start: "2027-01-04", End: "2027-03-28", Workouts: 1,
	}
	if plan != want {
		t.Fatalf("scheduled plan = %+v\nwant %+v", plan, want)
	}

	if err := a.RemovePlan.Run(t.Context(), 70); err != nil {
		t.Fatal(err)
	}

	if _, err := a.StartPlan.Run(t.Context(), 7, "tomorrow"); err == nil {
		t.Fatal("a date that is not YYYY-MM-DD was accepted")
	}

	if n := len(acct.calls); n != 5 {
		t.Fatalf("calls = %v, want 5", acct.calls)
	}
}

// The plan starts after today, so Connect does not list it among the active ones.
func TestRemovePlanPreviewNamesAPlanThatHasNotStarted(t *testing.T) {
	t.Parallel()

	remove := New(newFakeAccount(map[string]string{
		"GET /trainingplan-service/trainingplan/plans?limit=50": `{"trainingPlanList":[{"trainingPlanId":69,"name":"10K"},` +
			`{"trainingPlanId":70,"parentPlanId":7,"name":"5K","startDate":"2100-01-04T00:00:00.0","endDate":"2100-03-28T00:00:00.0"}]}`,
	}), nil, nil).RemovePlan

	plan, err := remove.Preview(t.Context(), 70)
	if want := (Plan{ID: 70, Name: "5K", Start: "2100-01-04", End: "2100-03-28"}); err != nil || *plan != want {
		t.Fatalf("plan = %+v, %v; want %+v", plan, err, want)
	}

	if plan, err := remove.Preview(t.Context(), 7); refusal.KindOf(err) != refusal.Missing {
		t.Fatalf("a catalogue plan = %+v, %v; want a refusal", plan, err)
	}
}
