package workouts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Account is the workout API protocol supplied by the shared Connect client.
type Account interface {
	GetJSON(context.Context, string, any) error
	SendJSON(context.Context, string, string, any, any) error
	// SendForm sends a form-encoded body and decodes the JSON answer.
	SendForm(context.Context, string, string, io.Reader, any) error
}

// Delivery borrows the caller's watch scope and pulls only workout messages.
// Queue routing, retry timing, acknowledgement and app-cache policy stay with
// Connect; the implementation must not acquire an already-held lease again.
type Delivery interface {
	DeviceXML(context.Context) (*deviceinfo.DeviceXML, error)
	PullQueued(context.Context) ([]PulledFile, error)
}

// Actions are the operations of the workouts feature, ready to call.
type Actions struct {
	FindExercises FindExercisesAction
	List          ListAction
	Get           GetAction
	Create        CreateAction
	Update        UpdateAction
	Delete        DeleteAction
	WriteLocal    WriteLocalAction
	Send          SendAction

	Month         MonthAction
	Week          WeekAction
	Schedule      ScheduleAction
	Reschedule    RescheduleAction
	Unschedule    UnscheduleAction
	SendScheduled SendScheduledAction

	ActivePlans ActivePlansAction
	SearchPlans SearchPlansAction
	PlanTasks   PlanTasksAction
	StartPlan   StartPlanAction
	RemovePlan  RemovePlanAction
}

// New builds the actions over one account. deliveryFor binds the queue to the
// watch session an action runs in. FindExercises, WriteLocal and
// Create.Preview use neither.
func New(account Account, deliveryFor func(*watchsession.Session) Delivery) Actions {
	return Actions{
		List:   ListAction{account},
		Get:    GetAction{account},
		Create: CreateAction{account},
		Update: UpdateAction{account},
		Delete: DeleteAction{account},
		Send:   SendAction{account, deliveryFor},

		Month:         MonthAction{account},
		Week:          WeekAction{account},
		Schedule:      ScheduleAction{account},
		Reschedule:    RescheduleAction{account},
		Unschedule:    UnscheduleAction{account},
		SendScheduled: SendScheduledAction{account},

		ActivePlans: ActivePlansAction{account},
		SearchPlans: SearchPlansAction{account},
		PlanTasks:   PlanTasksAction{account},
		StartPlan:   StartPlanAction{account},
		RemovePlan:  RemovePlanAction{account},
	}
}

// WriteLocalAction stages a type-5 workout without using Connect.
type WriteLocalAction struct{}

// Run retains required XML metadata and one unique NewFiles path per workout.
func (WriteLocalAction) Run(ctx context.Context, sess *watchsession.Session, spec *WorkoutSpec) (string, error) {
	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return "", err
	}

	data, err := spec.FIT(dx.UnitID, time.Now())
	if err != nil {
		return "", err
	}

	p := watchsession.PathNewFiles + "/" + watchsession.NewFileID() + ".FIT"
	if err := sess.WriteFile(ctx, p, data); err != nil {
		return "", err
	}

	return p, nil
}

// ListAction lists the account's workouts.
type ListAction struct{ client Account }

// Run returns the newest workouts, 50 without a limit.
func (a ListAction) Run(ctx context.Context, limit int) ([]CloudWorkout, error) {
	return listWorkouts(ctx, a.client, limit)
}

func listWorkouts(ctx context.Context, client Account, limit int) ([]CloudWorkout, error) {
	if limit <= 0 {
		limit = 50
	}

	var raw []map[string]any
	if err := client.GetJSON(ctx, fmt.Sprintf("/workout-service/workouts?start=0&limit=%d&myWorkoutsOnly=true", limit), &raw); err != nil {
		return nil, err
	}

	out := make([]CloudWorkout, 0, len(raw))
	for _, m := range raw {
		w := CloudWorkout{ID: int64(num(m["workoutId"])), Name: fmt.Sprint(m["workoutName"]), Duration: asInt(m, "estimatedDurationInSecs")}
		if st, ok := m["sportType"].(map[string]any); ok {
			w.Sport, _ = st["sportTypeKey"].(string)
		}

		if u, ok := m["updatedDate"].(string); ok && len(u) >= 10 {
			w.Updated = u[:10]
		}

		out = append(out, w)
	}

	return out, nil
}

// CreateAction saves a new workout in Garmin Connect.
type CreateAction struct{ client Account }

// Preview checks the workout and returns it as Garmin Connect will store it,
// without creating it.
func (CreateAction) Preview(spec *WorkoutSpec) (map[string]any, error) {
	return spec.ConnectJSON()
}

// Run creates the workout and returns its id.
func (a CreateAction) Run(ctx context.Context, spec *WorkoutSpec) (*CloudWorkout, error) {
	doc, err := spec.ConnectJSON()
	if err != nil {
		return nil, err
	}

	var resp map[string]any
	if err := a.client.SendJSON(ctx, http.MethodPost, "/workout-service/workout", doc, &resp); err != nil {
		return nil, err
	}

	w := &CloudWorkout{ID: int64(num(resp["workoutId"])), Name: spec.Name, Sport: spec.Sport, Duration: asInt(resp, "estimatedDurationInSecs")}
	if w.ID == 0 {
		return nil, errors.New("no workout id in the Garmin Connect answer")
	}

	return w, nil
}

// SendAction puts a Connect workout on the watch.
type SendAction struct {
	client      Account
	deliveryFor func(*watchsession.Session) Delivery
}

// Run queues the workout for the watch and pulls it. Garmin Connect refuses a
// queue message without a name, so an empty name is read from the workout.
func (a SendAction) Run(ctx context.Context, sess *watchsession.Session, id int64, name string) ([]PulledFile, error) {
	queue := a.deliveryFor(sess)

	dx, err := queue.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(name) == "" {
		if name, err = a.workoutName(ctx, id); err != nil {
			return nil, err
		}
	}

	body := []map[string]any{{"deviceId": dx.UnitID, "messageUrl": fmt.Sprintf("workout-service/workout/FIT/%d", id), "messageType": "workouts", "groupName": nil, "messageName": name, "priority": 1, "fileType": "FIT", "metaDataId": id}}
	if err := a.client.SendJSON(ctx, http.MethodPost, "/device-service/devicemessage/messages", body, nil); err != nil {
		return nil, err
	}

	pulled, err := queue.PullQueued(ctx)
	if err != nil {
		return nil, err
	}

	return pulled, nil
}

// workoutName reads the name Garmin Connect stores for a workout.
func (a SendAction) workoutName(ctx context.Context, id int64) (string, error) {
	var w struct {
		Name string `json:"workoutName"`
	}

	if err := a.client.GetJSON(ctx, fmt.Sprintf("/workout-service/workout/%d", id), &w); err != nil {
		return "", err
	}

	if strings.TrimSpace(w.Name) == "" {
		return "", fmt.Errorf("workout %d has no name in Garmin Connect", id)
	}

	return w.Name, nil
}

// DeleteAction deletes a workout from Garmin Connect.
type DeleteAction struct{ client Account }

// Preview returns the workout Run would delete.
func (a DeleteAction) Preview(ctx context.Context, id int64) (*CloudWorkout, error) {
	list, err := listWorkouts(ctx, a.client, 0)
	if err != nil {
		return nil, err
	}

	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}

	return nil, fmt.Errorf("no workout %d in Garmin Connect; take an id from workouts_list", id)
}

// Run deletes the workout. A copy on the watch stays until the watch syncs.
func (a DeleteAction) Run(ctx context.Context, id int64) error {
	return a.client.SendJSON(ctx, http.MethodDelete, fmt.Sprintf("/workout-service/workout/%d", id), nil, nil)
}

// GetAction reads one workout as Garmin Connect stores it.
type GetAction struct{ client Account }

// Run returns Connect's JSON of the workout.
func (a GetAction) Run(ctx context.Context, id int64) (map[string]any, error) {
	var doc map[string]any
	if err := a.client.GetJSON(ctx, fmt.Sprintf("/workout-service/workout/%d", id), &doc); err != nil {
		return nil, err
	}

	if doc == nil {
		return nil, fmt.Errorf("no workout %d in Garmin Connect", id)
	}

	return doc, nil
}

// UpdateAction replaces a workout in Garmin Connect, keeping its id, so the
// calendar entries that point at it stay.
type UpdateAction struct{ client Account }

// Run sends the whole workout built from spec under the existing id.
func (a UpdateAction) Run(ctx context.Context, id int64, spec *WorkoutSpec) (*CloudWorkout, error) {
	doc, err := spec.ConnectJSON()
	if err != nil {
		return nil, err
	}

	doc["workoutId"] = id

	if err := a.client.SendJSON(ctx, http.MethodPut, fmt.Sprintf("/workout-service/workout/%d", id), doc, nil); err != nil {
		return nil, err
	}

	return &CloudWorkout{ID: id, Name: spec.Name, Sport: spec.Sport, Duration: int(math.Round(num(doc["estimatedDurationInSecs"])))}, nil
}
