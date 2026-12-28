package app

import (
	"context"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// WorkoutActions builds the workouts feature's actions over the existing owners.
func WorkoutActions(runtime *process.Runtime, account *gc.Client) workouts.Actions {
	return workouts.New(account, workoutDelivery(runtime, account))
}

// workoutDelivery binds the Connect queue provider to the existing owners.
// Each result is used only while the supplied Session's lease remains held.
func workoutDelivery(runtime *process.Runtime, account *gc.Client) func(*watchsession.Session) workouts.Delivery {
	cloudFor := ConnectFor(runtime, account)
	return func(sess *watchsession.Session) workouts.Delivery { return workoutQueue{cloud: cloudFor(sess)} }
}

// workoutQueue narrows Connect delivery to the workouts consumer contract.
type workoutQueue struct{ cloud *connect.Cloud }

func (q workoutQueue) DeviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return q.cloud.DeviceXML(ctx)
}

func (q workoutQueue) PullQueued(ctx context.Context) ([]connect.PulledFile, error) {
	return q.cloud.PullQueued(ctx, "workouts")
}
