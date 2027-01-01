package workouts

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

const plansPath = "/trainingplan-service/trainingplan"

// Plan is a training plan with the fields a person chooses by. Connect's own
// record repeats the owner and dozens of empty fields.
type Plan struct {
	ID             int64   `json:"trainingPlanId"`
	Name           string  `json:"name"`
	Description    string  `json:"description,omitempty"`
	Sport          string  `json:"sport,omitempty"`  // running, cycling and so on
	Goal           string  `json:"goal,omitempty"`   // 5k, half marathon and so on
	Level          string  `json:"level,omitempty"`  // Beginner, Intermediate, Advanced
	Method         string  `json:"method,omitempty"` // HeartRate, Time, Pace and so on
	Category       string  `json:"category,omitempty"`
	Weeks          int     `json:"weeks,omitempty"`
	WeeklyWorkouts float64 `json:"weeklyWorkouts,omitempty"`
	Status         string  `json:"status,omitempty"`
	Start          string  `json:"start,omitempty"` // YYYY-MM-DD
	End            string  `json:"end,omitempty"`
	// Workouts counts the scheduled workouts; set only for a plan just started.
	Workouts int `json:"workouts,omitempty"`
}

type rawPlan struct {
	ID             int64   `json:"trainingPlanId"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Category       string  `json:"trainingPlanCategory"`
	Weeks          int     `json:"durationInWeeks"`
	WeeklyWorkouts float64 `json:"avgWeeklyWorkouts"`
	StartDate      string  `json:"startDate"`
	EndDate        string  `json:"endDate"`
	Type           struct {
		Key string `json:"typeKey"`
	} `json:"trainingType"`
	SubType struct {
		Key string `json:"subTypeKey"`
	} `json:"trainingSubType"`
	Level struct {
		Key string `json:"levelKey"`
	} `json:"trainingLevel"`
	Version struct {
		Name string `json:"versionName"`
	} `json:"trainingVersion"`
	Status struct {
		Key string `json:"statusKey"`
	} `json:"trainingStatus"`
	Tasks []struct {
		Workout *struct{} `json:"taskWorkout"`
	} `json:"taskList"`
}

func (r rawPlan) plan() Plan {
	p := Plan{
		ID: r.ID, Name: r.Name, Description: strings.TrimSpace(r.Description), Sport: strings.ToLower(r.Type.Key),
		Goal: r.SubType.Key, Level: r.Level.Key, Method: r.Version.Name, Category: r.Category, Weeks: r.Weeks,
		WeeklyWorkouts: r.WeeklyWorkouts, Status: r.Status.Key, Start: gc.Day(r.StartDate), End: gc.Day(r.EndDate),
	}

	for _, t := range r.Tasks {
		if t.Workout != nil {
			p.Workouts++
		}
	}

	return p
}

func plans(raw []rawPlan) []Plan {
	out := make([]Plan, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.plan())
	}

	return out
}

// ActivePlansAction lists the training plans active on a day.
type ActivePlansAction struct{ client Account }

// Run lists the plans active on date (YYYY-MM-DD).
func (a ActivePlansAction) Run(ctx context.Context, date string) ([]Plan, error) {
	if _, err := parseDay(date); err != nil {
		return nil, err
	}

	var raw struct {
		Plans []rawPlan `json:"trainingPlanList"`
	}

	if err := a.client.GetJSON(ctx, plansPath+"/active-plans?startDate="+date, &raw); err != nil {
		return nil, err
	}

	return plans(raw.Plans), nil
}

// PlanTasksAction lists the workouts of a training plan.
type PlanTasksAction struct{ client Account }

// Run returns the workouts as Connect sends them.
func (a PlanTasksAction) Run(ctx context.Context, planID int64) (any, error) {
	var raw any
	if err := a.client.GetJSON(ctx, fmt.Sprintf("%s/tasks/%d?localeKey=en", plansPath, planID), &raw); err != nil {
		return nil, err
	}

	return raw, nil
}

// SearchPlansAction browses Connect's catalogue of training plans.
type SearchPlansAction struct{ client Account }

// Run returns one page of the catalogue. Connect takes the query in the URL
// and an empty form body, as its web app sends it.
func (a SearchPlansAction) Run(ctx context.Context, start, limit int) ([]Plan, error) {
	q := url.Values{"start": {strconv.Itoa(max(start, 1))}, "limit": {strconv.Itoa(min(max(limit, 1), 100))}, "locale": {"en"}}

	var raw struct {
		Plans []rawPlan `json:"trainingPlanList"`
	}

	if err := a.client.PostForm(ctx, plansPath+"/search?"+q.Encode(), &raw); err != nil {
		return nil, err
	}

	return plans(raw.Plans), nil
}

// StartPlanAction starts a catalogue plan.
type StartPlanAction struct{ client Account }

// Run starts the plan on date. Connect does this with a GET, which garminctl
// never repeats on its own.
func (a StartPlanAction) Run(ctx context.Context, planID int64, date string) (Plan, error) {
	if _, err := parseDay(date); err != nil {
		return Plan{}, err
	}

	var raw rawPlan
	if err := a.client.GetJSON(gc.WithoutRetry(ctx), fmt.Sprintf("%s/schedule/%d?startDate=%s", plansPath, planID, date), &raw); err != nil {
		return Plan{}, err
	}

	return raw.plan(), nil
}

// RemovePlanAction ends a started plan.
type RemovePlanAction struct{ client Account }

// Preview returns the plan Run would remove. It may start after today, so this looks
// through the plans of the account, not the active ones: as many as Connect's own page of
// plans asks for.
func (a RemovePlanAction) Preview(ctx context.Context, planID int64) (*Plan, error) {
	var raw struct {
		Plans []rawPlan `json:"trainingPlanList"`
	}

	if err := a.client.GetJSON(ctx, plansPath+"/plans?limit=50", &raw); err != nil {
		return nil, err
	}

	for _, r := range raw.Plans {
		if r.ID == planID {
			plan := r.plan()
			return &plan, nil
		}
	}

	return nil, refusal.Missingf("no training plan %d in the Garmin Connect calendar; a started plan has its own id, not the one of the catalogue", planID)
}

// Run takes the plan off the calendar.
func (a RemovePlanAction) Run(ctx context.Context, planID int64) error {
	return a.client.SendJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/trainingplan/%d", plansPath, planID), nil, nil)
}
