package workouts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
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

// CalendarAction reads the Connect calendar.
type CalendarAction struct{ Client Account }

// Month returns the entries of a month; month is 1-12.
func (a CalendarAction) Month(ctx context.Context, year, month int) (*Calendar, error) {
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		return nil, fmt.Errorf("no month %04d-%02d", year, month)
	}

	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)

	// Connect counts months from 0.
	items, err := a.items(ctx, fmt.Sprintf("/calendar-service/year/%d/month/%d", year, month-1))
	if err != nil {
		return nil, err
	}

	return &Calendar{From: first.Format(time.DateOnly), To: first.AddDate(0, 1, -1).Format(time.DateOnly), Items: inPeriod(items, first, first.AddDate(0, 1, 0))}, nil
}

// Week returns the seven days of the week that holds day, Monday first. It
// reads the month, or the two months, the week falls in.
func (a CalendarAction) Week(ctx context.Context, day time.Time) (*Calendar, error) {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
	end := start.AddDate(0, 0, 7)

	week := &Calendar{From: start.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly), Items: []CalendarItem{}}

	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); m.Before(end); m = m.AddDate(0, 1, 0) {
		month, err := a.Month(ctx, m.Year(), int(m.Month()))
		if err != nil {
			return nil, err
		}

		week.Items = append(week.Items, inPeriod(month.Items, start, end)...)
	}

	return week, nil
}

func (a CalendarAction) items(ctx context.Context, path string) ([]CalendarItem, error) {
	var raw struct {
		Items []struct {
			Type      string `json:"itemType"`
			Date      string `json:"date"`
			ID        int64  `json:"id"`
			WorkoutID *int64 `json:"workoutId"`
			Title     string `json:"title"`
		} `json:"calendarItems"`
	}

	if err := a.Client.GetJSON(ctx, path, &raw); err != nil {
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

// ScheduleAction puts workouts on calendar days and moves or removes them.
type ScheduleAction struct{ Client Account }

// Schedule puts a workout on a day. Connect adds a second entry when the
// workout is already there, so the day is read first and an existing entry is
// returned with Existing set.
func (a ScheduleAction) Schedule(ctx context.Context, workoutID int64, date string) (*Scheduled, error) {
	day, err := parseDay(date)
	if err != nil {
		return nil, err
	}

	cal, err := CalendarAction(a).Month(ctx, day.Year(), int(day.Month()))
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

	if err := a.Client.SendJSON(ctx, http.MethodPost, fmt.Sprintf("/workout-service/schedule/%d", workoutID), map[string]string{"date": date}, &resp); err != nil {
		return nil, err
	}

	if resp.ID == 0 {
		return nil, errors.New("no schedule id in the Garmin Connect answer")
	}

	return &Scheduled{ScheduleID: resp.ID, WorkoutID: workoutID, Date: date}, nil
}

// Get reads one calendar entry of a workout.
func (a ScheduleAction) Get(ctx context.Context, scheduleID int64) (*Scheduled, error) {
	raw, err := a.entry(ctx, scheduleID)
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

// Unschedule removes a calendar entry; the workout stays in the library.
func (a ScheduleAction) Unschedule(ctx context.Context, scheduleID int64) error {
	return a.Client.SendJSON(ctx, http.MethodDelete, fmt.Sprintf("/workout-service/schedule/%d", scheduleID), nil, nil)
}

// Reschedule moves a calendar entry to another day, keeping its id. Connect
// takes the entry back with the new date and only the workout's id.
func (a ScheduleAction) Reschedule(ctx context.Context, scheduleID int64, date string) (*Scheduled, error) {
	if _, err := parseDay(date); err != nil {
		return nil, err
	}

	raw, err := a.entry(ctx, scheduleID)
	if err != nil {
		return nil, err
	}

	w, ok := raw["workout"].(map[string]any)
	if !ok || num(w["workoutId"]) == 0 {
		return nil, fmt.Errorf("calendar entry %d has no workout", scheduleID)
	}

	workoutID := int64(num(w["workoutId"]))
	title, _ := w["workoutName"].(string)

	raw["calendarDate"] = date
	raw["workout"] = map[string]any{"workoutId": workoutID}

	if err := a.Client.SendJSON(ctx, http.MethodPut, fmt.Sprintf("/workout-service/schedule/%d", scheduleID), raw, nil); err != nil {
		return nil, err
	}

	return &Scheduled{ScheduleID: scheduleID, WorkoutID: workoutID, Date: date, Title: title}, nil
}

// SendToDevices asks Connect to queue the scheduled workouts for the
// account's watches; cloud_sync then downloads them.
func (a ScheduleAction) SendToDevices(ctx context.Context) error {
	return a.Client.SendJSON(ctx, http.MethodPut, "/workout-service/schedule/sendtodevices", nil, nil)
}

func (a ScheduleAction) entry(ctx context.Context, scheduleID int64) (map[string]any, error) {
	var raw map[string]any
	if err := a.Client.GetJSON(ctx, fmt.Sprintf("/workout-service/schedule/%d", scheduleID), &raw); err != nil {
		return nil, err
	}

	if raw == nil {
		return nil, fmt.Errorf("no calendar entry %d", scheduleID)
	}

	return raw, nil
}

// parseDay checks a YYYY-MM-DD date.
func parseDay(date string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return d, fmt.Errorf("date %q is not YYYY-MM-DD", date)
	}

	return d, nil
}
