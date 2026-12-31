package workouts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Account is the workout API protocol supplied by the shared Connect client.
type Account interface {
	GetJSON(context.Context, string, any) error
	SendJSON(context.Context, string, string, any, any) error
	// PostForm posts an empty form and decodes the JSON answer.
	PostForm(context.Context, string, any) error
}

// Delivery pulls workout messages to one connection of the watch, which it borrows
// for each step. Queue routing, retry timing and acknowledgement stay with Connect.
type Delivery interface {
	DeviceXML(context.Context) (*deviceinfo.DeviceXML, error)
	// Deliver has Connect queue the workout with request and fetches it. queued
	// tells that request succeeded.
	Deliver(ctx context.Context, request func() error) (pulled []PulledFile, queued bool, err error)
}

// DeliveryFor binds the Connect queue to a connection of the watch.
type DeliveryFor func(watchsession.ConnectionEpoch) Delivery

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

// New builds the actions over one account and the watch. FindExercises, WriteLocal
// and Create.Preview use neither.
func New(account Account, watch *watchsession.Manager, deliveryFor DeliveryFor) Actions {
	return Actions{
		FindExercises: FindExercisesAction{},
		List:          ListAction{account},
		Get:           GetAction{account},
		Create:        CreateAction{account},
		Update:        UpdateAction{account},
		Delete:        DeleteAction{account},
		WriteLocal:    WriteLocalAction{},
		Send:          SendAction{client: account, watch: watch, deliveryFor: deliveryFor},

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
	if limit <= 0 {
		limit = 50
	}

	var raw []map[string]any
	if err := a.client.GetJSON(ctx, fmt.Sprintf("/workout-service/workouts?start=0&limit=%d&myWorkoutsOnly=true", limit), &raw); err != nil {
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
	watch       *watchsession.Manager
	deliveryFor DeliveryFor
}

// Run queues the workout for the watch and pulls it. Garmin Connect refuses a
// queue message without a name, so an empty name is read from the workout.
func (a SendAction) Run(ctx context.Context, id int64, name string) ([]PulledFile, error) {
	return a.watch.Job(ctx, func(ctx context.Context, epoch watchsession.ConnectionEpoch) ([]PulledFile, error) {
		return a.send(ctx, a.deliveryFor(epoch), id, name)
	})
}

func (a SendAction) send(ctx context.Context, queue Delivery, id int64, name string) ([]PulledFile, error) {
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

	pulled, queued, err := queue.Deliver(ctx, func() error {
		return a.client.SendJSON(ctx, http.MethodPost, "/device-service/devicemessage/messages", body, nil)
	})
	if queued && err != nil {
		err = fmt.Errorf("the workout is queued for the watch, but the delivery ended early: %w", err)
	}

	return pulled, err
}

// workoutName reads the name Garmin Connect stores for a workout.
func (a SendAction) workoutName(ctx context.Context, id int64) (string, error) {
	w, err := readWorkout(ctx, a.client, id)
	if err != nil {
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
	raw, err := readWorkout(ctx, a.client, id)
	if err != nil {
		return nil, err
	}

	return &CloudWorkout{ID: raw.ID, Name: raw.Name, Sport: raw.Sport.Key, Duration: int(math.Round(raw.Duration)), Updated: day(raw.Updated)}, nil
}

// Run deletes the workout. A copy on the watch stays until the watch syncs.
func (a DeleteAction) Run(ctx context.Context, id int64) error {
	err := a.client.SendJSON(ctx, http.MethodDelete, fmt.Sprintf("/workout-service/workout/%d", id), nil, nil)
	if refusal.KindOf(err) == refusal.Missing {
		return refusal.Missingf("no workout %d in Garmin Connect", id)
	}

	return err
}

// GetAction reads one workout from Garmin Connect.
type GetAction struct{ client Account }

// Run returns the workout as a short record.
func (a GetAction) Run(ctx context.Context, id int64) (*WorkoutRecord, error) {
	raw, err := readWorkout(ctx, a.client, id)
	if err != nil {
		return nil, err
	}

	return raw.record(), nil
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
