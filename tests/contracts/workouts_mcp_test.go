package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const contractQueueFailure = "queue failure"

const ackFailureMode = "ack failure"

const workoutCreateTool = "workout_create"

const workoutExercisesTool = "workout_exercises"

// exerciseWorkoutJSON names exercises in a top-level step and a repeat group.
const (
	workoutSendTool        = "workout_send"
	workoutsListTool       = "workouts_list"
	workoutCalendarTool    = "workout_calendar"
	trainingPlanRemoveTool = "training_plan_remove"
	workoutScheduleTool    = "workout_schedule"
	workoutUnscheduleTool  = "workout_unschedule"
	workoutUpdateTool      = "workout_update"
	workoutDeleteTool      = "workout_delete"

	workoutID = `{"id":42}`
)

const exerciseWorkoutJSON = `{"name":"Flow","sport":"yoga","steps":[{"exercise":"pose/downward facing dog","duration":"30s"},{"repeat":2,"steps":[{"exercise":"HIP_RAISE/CLAMS","duration":"20s"},{"type":"rest","duration":"10s"}]}]}`

func TestWorkoutsMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{workoutsListTool: "97e409aac08a41ffdb9cf810f8efd212612f04328edd015839907f5c4f63a431", workoutCreateTool: "c6783938449ae64b7e47cfaf40dd7ddf0e992a67831d3c6f1190ef23faf0a81e", workoutExercisesTool: "0ded70c8e903cdc81a35030cd4b04901effe3beb14487960c96321cca7783fa4", workoutSendTool: "3617948a18437008b671081c0b7107015262915fcc91decfb5adc14e5612491b", "workout_preview": "79eecd2fd485129353d8b3b5431f5e1cc2d3614dbfef4ab24eb722077208ad6a", workoutDeleteTool: "41bf3fe77889938109805cf3d92b8a0722e472f69a78deb120659d63d53aac33"})
}

func TestWorkoutsCalendarMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{
		"workout_get": "4b8482409fd815c8909bd4b8d1a5c48db2792d1b5382bcd8977fed08aed9cf84", workoutUpdateTool: "6806d903cb0a7a6176354cc2b1c3a6b61f0c289e7f5490035dd2056c08491dce", workoutCalendarTool: "f537e8a9a6763d798b15bc2b8c37e7906d4f5fe35d1122bbf9e32331967dd817", workoutScheduleTool: "9e444e91fa6cf3f0bd71a3918437823ff73eb432837a7dc60bf07d61a82feb20", "workout_reschedule": "1e00360bbf4c6eaf40dd2ad2f1bb7ae38bbff626d002ce400bb3717ea9c15c95", workoutUnscheduleTool: "d64752e4cb1147b975d0f925f197b63276b519440a7c2150a1f3ee5b59f11f00", "workout_send_scheduled": "a6f8a29d6f2a0373b4f6089b66cbb7eacf0cba9290a0f7e06b1f398f0843579c",
		"training_plans": "adba1a0d6086fc3f9e5843d3df00051dadfc49604876537432aa2a51901e21b1", "training_plan_tasks": "9c340560156d7ecc7de1a4b45adafea6d372dbd6437986b0131e059ac8fc9910", "training_plan_search": "04f542b98d01d9f04c5d22a31fca4b08db938e5bc8cca8fa8473292702ab6678", "training_plan_schedule": "f3e7188f3f81302f1ae2cad298a1a98b95200b45261cd40138cff6bde28495a7", trainingPlanRemoveTool: "e02bf0b5b7070fd5ecf582c663c536e5fa864b1d21673ab390f0dcfed20b604b",
	})
}

func TestWorkoutsMCPContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	for _, test := range []struct { //nolint:paralleltest // cases use isolated process account paths and transports.
		name, tool, args, mode string
		normalize              bool
		hash                   string
	}{
		{name: "workout library", tool: "workouts_list", args: `{}`, hash: "f9bbdf5d67b34dd9a3e62ae081a71c0952910186aa7cb13081e3aa6959a428e1"},
		{name: "empty workouts", tool: "workouts_list", args: `{}`, mode: emptyFixtureMode, hash: "8638c9341225a8f59bbb7e823296497a0748bbe970d9ce4f74aafb72d10c315b"},
		{name: "create", tool: workoutCreateTool, args: `{"spec":` + testdump.WorkoutSpecJSON + `}`, normalize: true, hash: "95944d8a0ace56116a5f2e954d022352db175c17e1b8c7927fd4bbcc40f7dd99"},
		{name: "local", tool: workoutCreateTool, args: `{"spec":` + testdump.WorkoutSpecJSON + `,"local":true}`, normalize: true, hash: "b76fee8348c1a7f6d6c4c2a2b3c146dcfd5feed2472b1549b034ed0b530b38db"},
		{name: "partial create", tool: workoutCreateTool, args: `{"spec":` + testdump.WorkoutSpecJSON + `}`, mode: contractQueueFailure, hash: "3dfef41c179fda15ed2260a287c9fe093d1698b6781ce3dfdac72586e774b3b6"},
		{name: "invalid create", tool: workoutCreateTool, args: `{"spec":{"name":"","sport":"running","steps":[]}}`, hash: "c6a8ac10ada4398ff9a8b1577d891802efdfbfed62102a9939c26dd85cf58ae2"},
		{name: "zero id", tool: workoutCreateTool, args: `{"spec":` + testdump.WorkoutSpecJSON + `}`, mode: "zero", hash: "895bfe78c313d25e70440a9bba470561733690470772f27ca29ca14cfcf1b1b7"},
		{name: "exercises", tool: workoutExercisesTool, args: `{"query":"downward dog","catalog":"yoga"}`, hash: "3c2904ce2a0cdf888e274afaa3b10346bf9f30f2e5b7ee534131cbae7d22655a"},
		{name: "truncated exercises", tool: workoutExercisesTool, args: `{}`, hash: "f8c12212594a8b1c460daa368b7030389be9c964938fa0faae147590cd430a64"},
		{name: "unknown exercise catalog", tool: workoutExercisesTool, args: `{"catalog":"running"}`, hash: "4004f065853bb50108d3b6dcfb063f5cbd7be984e7028da38943cbde13377713"},
		{name: "local with exercises", tool: workoutCreateTool, args: `{"spec":` + exerciseWorkoutJSON + `,"local":true}`, normalize: true, hash: "74bec649d1ab5823633e41540f416fcd23c70a2ba4ac13ad13bc1a67507d5069"},
		{name: "unknown exercise", tool: workoutCreateTool, args: `{"spec":{"name":"x","sport":"yoga","steps":[{"exercise":"POSE/FLYING_DOG","duration":"30s"}]}}`, hash: "9bdbf6ca5e431fdded6cb1a6cbdfa21a1f66802ed7edc85a68171298469f9121"},
		{name: "exercises by title", tool: workoutExercisesTool, args: `{"query":"child's pose"}`, hash: "0e9f25137fe87f1924e5e654f2f298e7015993739dd781f7663fc9baf7b8da0d"},
		{name: "exercises after an offset", tool: workoutExercisesTool, args: `{"catalog":"yoga","offset":200}`, hash: "b8490a76768fa083637a44a8faed5a0db643f3f0cadbf22c506bea7e149d59e7"},
		{name: "exercises short-word query", tool: workoutExercisesTool, args: `{"query":"v up","catalog":"strength"}`, hash: "fe613cf2670fb7ced9f15988ea27da474e724d7be7974edd0277b1d1460b9948"},
		{name: "negative exercise offset", tool: workoutExercisesTool, args: `{"offset":-1}`, hash: "6aeb8a1facf26225ecfb83ed529d2d9c483da16a1d61faf226592e655aaf08b4"},
		{name: "create with exercises", tool: workoutCreateTool, args: `{"spec":` + exerciseWorkoutJSON + `}`, normalize: true, hash: "ca835cf861996acb13c90921e7167bb8fad1ea7adab7a327b0fc1bb839250048"},
		{name: "exercise without a category", tool: workoutCreateTool, args: `{"spec":{"name":"x","sport":"strength","steps":[{"exercise":"deadlift","duration":"30s"}]}}`, hash: "2cf9d3ce5b0d1199b25eeda52a5ba48abc6cb70c17712054ffb9501fe5db1ff0"},
		{name: "exercise in a running workout", tool: workoutCreateTool, args: `{"spec":{"name":"x","sport":"running","steps":[{"exercise":"POSE/CAT","duration":"30s"}]}}`, hash: "b1895ef56add237cccbacab8c7ff53095240832fe83c8343bdaeac847a122fa7"},
		{name: "exercises by muscle", tool: workoutExercisesTool, args: `{"catalog":"mobility","muscle":"Lower back","query":"cat"}`, hash: "6a230a7f3eed7b597b17972423c3bcda7fdb7b12545caf4378c26f9edeb17a02"},
		{name: "unknown exercise muscle", tool: workoutExercisesTool, args: `{"muscle":"wings"}`, hash: "54c715df1532a9ae497a07c95bebad51267cde88a9706f237a3e99cd413ff3c1"},
		{name: "local mobility workout with exercises", tool: workoutCreateTool, args: `{"spec":{"name":"Flow","sport":"mobility","steps":[{"exercise":"POSE/CHILDS","name":"Breathe into the back","duration":"30s"},{"type":"rest","name":"Switch side","duration":"10s"}]},"local":true}`, normalize: true, hash: "cb7d52c00688d6d72a1e765ea6c839b726655a2d55708737c16b705670202a1a"},
		{name: "send", tool: workoutSendTool, args: workoutID, normalize: true, hash: "d8c5747f1cec9a966344196f2ab3f8fb1a21629c0f759cdd2ef8846889e5cd1a"},
		{name: "send failure", tool: workoutSendTool, args: workoutID, mode: contractQueueFailure, hash: "2576d86064c53f6c54fcdae41dc6ca4713506f81252174ede7d3723ca7e9da75"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.WorkoutCLIEnvironment(t, test.mode)
			root := testdump.WorkoutRoot(t)
			client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: json.RawMessage(test.args)})
			if err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}

			if test.normalize {
				data = testdump.NormalizePendingPath(t, data)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

func TestWorkoutsCalendarMCPContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	for _, test := range []struct { //nolint:paralleltest // cases use isolated process account paths and transports.
		name, tool, args, hash string
	}{
		{name: "get", tool: "workout_get", args: workoutID, hash: "9fa88dd6b910650c8293274d69334fcf4b31e6d1101ae41509ad6810ca2c2584"},
		{name: "update", tool: workoutUpdateTool, args: `{"id":42,"spec":` + testdump.WorkoutSpecJSON + `}`, hash: "d8d321a2e8bc640d7dc53de8c81cea3fa211d322c8463e7188475619e8723d60"},
		{name: "update walking", tool: workoutUpdateTool, args: `{"id":42,"spec":{"name":"Walk","sport":"walking","steps":[{"duration":"30m"}]}}`, hash: "40be7a7d45d303e85d6ab4b3302e770b55429bbc5ef51c162a731d07946b1d5b"},
		{name: "delete preview", tool: workoutDeleteTool, args: workoutID, hash: "5e1967c649763c41e6c9b3fb9d288814837df742ff55e6c321781582ee1dfadf"},
		{name: "delete confirmed", tool: workoutDeleteTool, args: `{"id":42,"confirm":true}`, hash: "a6e4735f2b32f5a228b283f1baf7ddc0e29477461629b5fa4e41dbc12f5875bf"},
		{name: "month", tool: workoutCalendarTool, args: `{"month":"2000-01"}`, hash: "d86206b633bffe47b054e6e9130ea31316a2893a22c8f5b7854ff00b5168e340"},
		{name: "week", tool: workoutCalendarTool, args: `{"week":"2000-01-05"}`, hash: "7a5de1d60796269e5804b5925ad743ee29091327cab78d13a13fb375b9492f35"},
		{name: "month and week", tool: workoutCalendarTool, args: `{"month":"2000-01","week":"2000-01-05"}`, hash: "2fa2db76b92678cd45c7f55064cefccf40772e38a6478b67ed8357acc30d4322"},
		{name: "schedule", tool: workoutScheduleTool, args: `{"id":42,"date":"2000-01-05"}`, hash: "281778c9cec5603853c4c8186cbbabf74db0ad171f8378375685bdfdfef86495"},
		{name: "schedule again", tool: workoutScheduleTool, args: `{"id":42,"date":"2000-01-03"}`, hash: "8784bb4bd7ef11a1062b890e0a5406de23bc56bbf5b1f749c89efbb218ab99b7"},
		{name: "reschedule", tool: "workout_reschedule", args: `{"scheduleId":9001,"date":"2000-01-06"}`, hash: "a17f67fc3c4d5c7edf828b53e7a670e268011e29b0ba1b8347951c957486ba27"},
		{name: "unschedule preview", tool: workoutUnscheduleTool, args: `{"scheduleId":9001}`, hash: "c618691ae847cb2d651b7f821f519c341587228ea821859aa587eae043b42790"},
		{name: "unschedule", tool: workoutUnscheduleTool, args: `{"scheduleId":9001,"confirm":true}`, hash: "9c22146be49436555f6962027ef75f45a6473ff73c83b88911ce57c09b9d307b"},
		{name: "send scheduled", tool: "workout_send_scheduled", args: `{}`, hash: "f0b0aef57157e8f38a268cd12ac3a4e6f3981afcdf4fc6285543aa59c7245f0a"},
		{name: "plans", tool: "training_plans", args: `{"date":"2000-01-05"}`, hash: "b508a1d6ec1d14323d579711937014ce777f4836dd699c3d9c3c554e1e661e51"},
		{name: "plan tasks", tool: "training_plan_tasks", args: `{"planId":70}`, hash: "b82910955a5e327c9a77a66b5680e45f8036da782a98b311f6f191f7c3539601"},
		{name: "plan search", tool: "training_plan_search", args: `{}`, hash: "ee79ac18dc61f2774d6958738a702621b123f4cdcb00c18047c52167e6706c66"},
		{name: "plan schedule", tool: "training_plan_schedule", args: `{"planId":7,"date":"2000-01-10"}`, hash: "d8cdf268a993cb82f1cd62c63ce1590934ca829400a5045732ab0a9f9bac3f44"},
		{name: "plan remove preview", tool: trainingPlanRemoveTool, args: `{"planId":70}`, hash: "737709fc91111cfc83c9627c694476b84277a16fcd4c3606400fec7708c6233d"},
		{name: "plan remove", tool: trainingPlanRemoveTool, args: `{"planId":70,"confirm":true}`, hash: "c073e95a066a4eb0395bbd271870ca317f7762133fe5485648670020687ed552"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.WorkoutCLIEnvironment(t, "")
			// Connect-only tools must not need the watch.
			client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return nil, errNoWatch })

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: json.RawMessage(test.args)})
			if err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

// TestWorkoutMCPWrites follows a record from workout_get back through
// workout_update, and a delete through its preview.
func TestWorkoutMCPWrites(t *testing.T) { //nolint:paralleltest // isolates the account path and process HTTP transport
	writes := testdump.WorkoutCLIEnvironment(t, "")
	client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return nil, errNoWatch })

	call := func(tool string, args map[string]any) map[string]any {
		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}

		content, ok := result.StructuredContent.(map[string]any)
		if !ok {
			t.Fatalf("%s: %+v", tool, result.StructuredContent)
		}

		return content
	}

	record, ok := call("workout_get", map[string]any{"id": 42})["workout"].(map[string]any)
	if !ok {
		t.Fatal("no workout")
	}

	call(workoutUpdateTool, map[string]any{"id": 42, "spec": map[string]any{"name": record["name"], "sport": record["sport"], "description": record["description"], "steps": record["steps"]}})
	call(workoutDeleteTool, map[string]any{"id": 42})
	call(workoutDeleteTool, map[string]any{"id": 42, "confirm": true})

	testdump.CheckDigest(t, []byte(strings.Join(writes(), "\n")), "cab6c2f01ae8a6ff4852cc298bcf8113a8343fdbd60999a72f159b8a58e039cd")
}

var errNoWatch = errors.New("no watch connected")
