package contracts

import (
	"context"
	"encoding/json"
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
	workoutSendTool  = "workout_send"
	workoutsListTool = "workouts_list"
)

const exerciseWorkoutJSON = `{"name":"Flow","sport":"yoga","steps":[{"exercise":"pose/downward facing dog","duration":"30s"},{"repeat":2,"steps":[{"exercise":"HIP_RAISE/CLAMS","duration":"20s"},{"type":"rest","duration":"10s"}]}]}`

func TestWorkoutsMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{workoutsListTool: "97e409aac08a41ffdb9cf810f8efd212612f04328edd015839907f5c4f63a431", workoutCreateTool: "12b7d9bea24b31d3b4fae6cfb8a57ea913071ab5b37c2cb2107033e36bac218e", workoutExercisesTool: "0ded70c8e903cdc81a35030cd4b04901effe3beb14487960c96321cca7783fa4", workoutSendTool: "d926e6bd5b25676ec1d36b80d34c182a93550db8d25a8a9e89bf03c7723cc64c", "workout_preview": "fc21b62a0f13fa49cd3889b333cbfd854bad263ec11319e1ec1cec1c1b3cf220", "workout_delete": "41bf3fe77889938109805cf3d92b8a0722e472f69a78deb120659d63d53aac33"})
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
		{name: "send", tool: workoutSendTool, args: `{"id":42}`, normalize: true, hash: "d8c5747f1cec9a966344196f2ab3f8fb1a21629c0f759cdd2ef8846889e5cd1a"},
		{name: "send failure", tool: workoutSendTool, args: `{"id":42}`, mode: contractQueueFailure, hash: "2576d86064c53f6c54fcdae41dc6ca4713506f81252174ede7d3723ca7e9da75"},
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
