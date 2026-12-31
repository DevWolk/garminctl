package workouts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Calendar item types that Connect returns.
const (
	ItemWorkout = "workout"
)

// CalendarItem is one entry of the Garmin Connect calendar: a scheduled
// workout, an activity, an event or a note.
type CalendarItem struct {
	Type      string `json:"itemType"`
	Date      string `json:"date"`
	ID        int64  `json:"id"`
	WorkoutID int64  `json:"workoutId,omitempty"`
	Title     string `json:"title,omitempty"`
}

// Calendar is the entries of one period, oldest first.
type Calendar struct {
	From  string         `json:"from"`
	To    string         `json:"to"`
	Items []CalendarItem `json:"items"`
}

// MonthAction reads a month of the Connect calendar.
type MonthAction struct{ client Account }

// Run returns the entries of a month; month is 1-12.
func (a MonthAction) Run(ctx context.Context, year, month int) (*Calendar, error) {
	return calendarMonth(ctx, a.client, year, month)
}

func calendarMonth(ctx context.Context, client Account, year, month int) (*Calendar, error) {
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		return nil, refusal.Invalidf("no month %04d-%02d", year, month)
	}

	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)

	// Connect counts months from 0.
	items, err := calendarItems(ctx, client, fmt.Sprintf("/calendar-service/year/%d/month/%d", year, month-1))
	if err != nil {
		return nil, err
	}

	return &Calendar{From: first.Format(time.DateOnly), To: first.AddDate(0, 1, -1).Format(time.DateOnly), Items: inPeriod(items, first, first.AddDate(0, 1, 0))}, nil
}

// WeekAction reads a week of the Connect calendar.
type WeekAction struct{ client Account }

// Run returns the seven days of the week that holds day, Monday first. It
// reads the month, or the two months, the week falls in.
func (a WeekAction) Run(ctx context.Context, day time.Time) (*Calendar, error) {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
	end := start.AddDate(0, 0, 7)

	week := &Calendar{From: start.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly), Items: []CalendarItem{}}

	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); m.Before(end); m = m.AddDate(0, 1, 0) {
		month, err := calendarMonth(ctx, a.client, m.Year(), int(m.Month()))
		if err != nil {
			return nil, err
		}

		week.Items = append(week.Items, inPeriod(month.Items, start, end)...)
	}

	return week, nil
}

func calendarItems(ctx context.Context, client Account, path string) ([]CalendarItem, error) {
	var raw struct {
		Items []struct {
			Type      string `json:"itemType"`
			Date      string `json:"date"`
			ID        int64  `json:"id"`
			WorkoutID *int64 `json:"workoutId"`
			Title     string `json:"title"`
		} `json:"calendarItems"`
	}

	if err := client.GetJSON(ctx, path, &raw); err != nil {
		return nil, err
	}

	out := make([]CalendarItem, 0, len(raw.Items))

	for _, it := range raw.Items {
		item := CalendarItem{Type: it.Type, Date: it.Date, ID: it.ID, Title: it.Title}
		if it.WorkoutID != nil {
			item.WorkoutID = *it.WorkoutID
		}

		out = append(out, item)
	}

	return out, nil
}

// inPeriod keeps the items dated in [from, to); the month answer carries the
// edges of the neighbouring weeks too.
func inPeriod(items []CalendarItem, from, to time.Time) []CalendarItem {
	out := []CalendarItem{}

	for _, it := range items {
		d, err := time.Parse(time.DateOnly, it.Date)
		if err != nil || d.Before(from) || !d.Before(to) {
			continue
		}

		out = append(out, it)
	}

	return out
}

// Scheduled is a workout on a calendar day. ScheduleID is also the id of the
// entry in the calendar.
type Scheduled struct {
	ScheduleID int64  `json:"scheduleId"`
	WorkoutID  int64  `json:"workoutId"`
	Date       string `json:"date"`
	Title      string `json:"title,omitempty"`
	Existing   bool   `json:"existing,omitempty"`
}

// ScheduleAction puts a workout on a calendar day.
type ScheduleAction struct{ client Account }

// Run puts a workout on a day. Connect adds a second entry when the workout
// is already there, so the day is read first and an existing entry is returned
// with Existing set.
func (a ScheduleAction) Run(ctx context.Context, workoutID int64, date string) (*Scheduled, error) {
	day, err := parseDay(date)
	if err != nil {
		return nil, err
	}

	cal, err := calendarMonth(ctx, a.client, day.Year(), int(day.Month()))
	if err != nil {
		return nil, err
	}

	for _, it := range cal.Items {
		if it.Type == ItemWorkout && it.WorkoutID == workoutID && it.Date == date {
			return &Scheduled{ScheduleID: it.ID, WorkoutID: workoutID, Date: date, Title: it.Title, Existing: true}, nil
		}
	}

	var resp struct {
		ID   int64  `json:"workoutScheduleId"`
		Date string `json:"calendarDate"`
	}

	if err := a.client.SendJSON(ctx, http.MethodPost, fmt.Sprintf("/workout-service/schedule/%d", workoutID), map[string]string{"date": date}, &resp); err != nil {
		return nil, err
	}

	if resp.ID == 0 {
		return nil, errors.New("no schedule id in the Garmin Connect answer")
	}

	return &Scheduled{ScheduleID: resp.ID, WorkoutID: workoutID, Date: date}, nil
}

// UnscheduleAction takes a workout off the calendar.
type UnscheduleAction struct{ client Account }

// Preview returns the calendar entry Run would remove.
func (a UnscheduleAction) Preview(ctx context.Context, scheduleID int64) (*Scheduled, error) {
	raw, err := scheduleEntry(ctx, a.client, scheduleID)
	if err != nil {
		return nil, err
	}

	out := &Scheduled{ScheduleID: scheduleID}
	out.Date, _ = raw["calendarDate"].(string)

	if w, ok := raw["workout"].(map[string]any); ok {
		out.WorkoutID = int64(num(w["workoutId"]))
		out.Title, _ = w["workoutName"].(string)
	}

	return out, nil
}

// Run removes a calendar entry; the workout stays in the library.
func (a UnscheduleAction) Run(ctx context.Context, scheduleID int64) error {
	return a.client.SendJSON(ctx, http.MethodDelete, fmt.Sprintf("/workout-service/schedule/%d", scheduleID), nil, nil)
}

// RescheduleAction moves a calendar entry of a workout.
type RescheduleAction struct{ client Account }

// Run moves the entry to another day, keeping its id. Connect takes the entry
// back with the new date and only the workout's id.
func (a RescheduleAction) Run(ctx context.Context, scheduleID int64, date string) (*Scheduled, error) {
	if _, err := parseDay(date); err != nil {
		return nil, err
	}

	raw, err := scheduleEntry(ctx, a.client, scheduleID)
	if err != nil {
		return nil, err
	}

	w, ok := raw["workout"].(map[string]any)
	if !ok || num(w["workoutId"]) == 0 {
		return nil, refusal.Missingf("calendar entry %d has no workout", scheduleID)
	}

	workoutID := int64(num(w["workoutId"]))
	title, _ := w["workoutName"].(string)

	raw["calendarDate"] = date
	raw["workout"] = map[string]any{"workoutId": workoutID}

	if err := a.client.SendJSON(ctx, http.MethodPut, fmt.Sprintf("/workout-service/schedule/%d", scheduleID), raw, nil); err != nil {
		return nil, err
	}

	return &Scheduled{ScheduleID: scheduleID, WorkoutID: workoutID, Date: date, Title: title}, nil
}

// SendScheduledAction asks Connect to queue the scheduled workouts for the
// account's watches; cloud_sync then downloads them.
type SendScheduledAction struct{ client Account }

// Run asks for the queue.
func (a SendScheduledAction) Run(ctx context.Context) error {
	return a.client.SendJSON(ctx, http.MethodPut, "/workout-service/schedule/sendtodevices", nil, nil)
}

func scheduleEntry(ctx context.Context, client Account, scheduleID int64) (map[string]any, error) {
	var raw map[string]any
	if err := client.GetJSON(ctx, fmt.Sprintf("/workout-service/schedule/%d", scheduleID), &raw); err != nil {
		return nil, err
	}

	if raw == nil {
		return nil, refusal.Missingf("no calendar entry %d", scheduleID)
	}

	return raw, nil
}

// num reads a number of a decoded answer; a missing or null one is 0.
func num(v any) float64 {
	n, _ := v.(float64)

	return n
}

// parseDay checks a YYYY-MM-DD date.
func parseDay(date string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return d, refusal.Invalidf("date %q is not YYYY-MM-DD", date)
	}

	return d, nil
}
