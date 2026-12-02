package workouts

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// PlansAction reads and changes Garmin Connect training plans. Plans are
// returned as Connect sends them.
type PlansAction struct{ Client Account }

const plansPath = "/trainingplan-service/trainingplan"

// Active lists the plans active on date (YYYY-MM-DD).
func (a PlansAction) Active(ctx context.Context, date string) ([]any, error) {
	if _, err := parseDay(date); err != nil {
		return nil, err
	}

	var raw struct {
		Plans []any `json:"trainingPlanList"`
	}

	if err := a.Client.GetJSON(ctx, plansPath+"/active-plans?startDate="+date, &raw); err != nil {
		return nil, err
	}

	return nonNil(raw.Plans), nil
}

// Tasks returns the workouts of a plan.
func (a PlansAction) Tasks(ctx context.Context, planID int64) (any, error) {
	var raw any
	if err := a.Client.GetJSON(ctx, fmt.Sprintf("%s/tasks/%d?localeKey=en", plansPath, planID), &raw); err != nil {
		return nil, err
	}

	return raw, nil
}

// Search browses the plan catalogue. Connect takes the query in the URL and
// an empty form body, as its web app sends it.
func (a PlansAction) Search(ctx context.Context, start, limit int) ([]any, error) {
	q := url.Values{"start": {strconv.Itoa(max(start, 1))}, "limit": {strconv.Itoa(min(max(limit, 1), 100))}, "locale": {"en"}}

	var raw struct {
		Plans []any `json:"trainingPlanList"`
	}

	if err := a.Client.SendForm(ctx, http.MethodPost, plansPath+"/search?"+q.Encode(), strings.NewReader(""), &raw); err != nil {
		return nil, err
	}

	return nonNil(raw.Plans), nil
}

// Schedule starts a catalogue plan on date. Connect does this with a GET,
// which garminctl never repeats on its own.
func (a PlansAction) Schedule(ctx context.Context, planID int64, date string) (any, error) {
	if _, err := parseDay(date); err != nil {
		return nil, err
	}

	var raw any
	if err := a.Client.GetJSON(gc.WithoutRetry(ctx), fmt.Sprintf("%s/schedule/%d?startDate=%s", plansPath, planID, date), &raw); err != nil {
		return nil, err
	}

	return raw, nil
}

// Remove takes a scheduled plan off the calendar.
func (a PlansAction) Remove(ctx context.Context, planID int64) error {
	return a.Client.SendJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/trainingplan/%d", plansPath, planID), nil, nil)
}

func nonNil(v []any) []any {
	if v == nil {
		return []any{}
	}

	return v
}
