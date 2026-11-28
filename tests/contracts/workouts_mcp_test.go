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
const exerciseWorkoutJSON = `{"name":"Flow","sport":"yoga","steps":[{"exercise":"pose/downward facing dog","duration":"30s"},{"repeat":2,"steps":[{"exercise":"HIP_RAISE/CLAMS","duration":"20s"},{"type":"rest","duration":"10s"}]}]}`

func TestWorkoutsMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{"workouts_list": "97e409aac08a41ffdb9cf810f8efd212612f04328edd015839907f5c4f63a431", workoutCreateTool: "9ceba683a207e9ebec50a7fd35591418eff736cc6081c8733a877efe123bf229", workoutExercisesTool: "4711d0c7caa46c9ca901088315088ecb412afbf015577f5e317c2f4c78661861", "workout_send": "d926e6bd5b25676ec1d36b80d34c182a93550db8d25a8a9e89bf03c7723cc64c"})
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
		{name: "exercises", tool: workoutExercisesTool, args: `{"query":"downward dog","catalog":"yoga"}`, hash: "8821311ef3a17d776919c7ec8b02efe7e6b0b205776856404d035ce9d6cc9a04"},
		{name: "truncated exercises", tool: workoutExercisesTool, args: `{}`, hash: "c2622a69be0e03f7bb91080bed20aed57b97e7dfc8bd3def074809d14c36408e"},
		{name: "unknown exercise catalog", tool: workoutExercisesTool, args: `{"catalog":"running"}`, hash: "4004f065853bb50108d3b6dcfb063f5cbd7be984e7028da38943cbde13377713"},
		{name: "local with exercises", tool: workoutCreateTool, args: `{"spec":` + exerciseWorkoutJSON + `,"local":true}`, normalize: true, hash: "1d66571feab4b4d7337d64c835219b13130eb0dbaacdec66c963370ede23586b"},
		{name: "unknown exercise", tool: workoutCreateTool, args: `{"spec":{"name":"x","sport":"yoga","steps":[{"exercise":"POSE/FLYING_DOG","duration":"30s"}]}}`, hash: "9bdbf6ca5e431fdded6cb1a6cbdfa21a1f66802ed7edc85a68171298469f9121"},
		{name: "exercises by title", tool: workoutExercisesTool, args: `{"query":"child's pose"}`, hash: "5346f72c06eac402d90b8ba2d30faf7686474ed56d4a9fd8d404d3118646d609"},
		{name: "exercises after an offset", tool: workoutExercisesTool, args: `{"catalog":"yoga","offset":200}`, hash: "a97be828397e1f42ee9a658a8085292ae9d88710466c8b3a7923ee5e5a4ffd10"},
		{name: "exercises short-word query", tool: workoutExercisesTool, args: `{"query":"v up","catalog":"strength"}`, hash: "a8de48521eabd8b86167a50af2fe8ba363e0792834c69384152fa313ee2446c9"},
		{name: "negative exercise offset", tool: workoutExercisesTool, args: `{"offset":-1}`, hash: "6aeb8a1facf26225ecfb83ed529d2d9c483da16a1d61faf226592e655aaf08b4"},
		{name: "create with exercises", tool: workoutCreateTool, args: `{"spec":` + exerciseWorkoutJSON + `}`, normalize: true, hash: "dacf71ed98cea9d1004869890ef580b2fa1c05deb9435dd9840da1a05849b670"},
		{name: "exercise without a category", tool: workoutCreateTool, args: `{"spec":{"name":"x","sport":"strength","steps":[{"exercise":"deadlift","duration":"30s"}]}}`, hash: "2cf9d3ce5b0d1199b25eeda52a5ba48abc6cb70c17712054ffb9501fe5db1ff0"},
		{name: "exercise in a running workout", tool: workoutCreateTool, args: `{"spec":{"name":"x","sport":"running","steps":[{"exercise":"POSE/CAT","duration":"30s"}]}}`, hash: "b30efec4b104f6eb141b594f54aa4f838c69295fc49e9a81fffe73574fa5e544"},
		{name: "send", tool: "workout_send", args: `{"id":42}`, normalize: true, hash: "d8c5747f1cec9a966344196f2ab3f8fb1a21629c0f759cdd2ef8846889e5cd1a"},
		{name: "send failure", tool: "workout_send", args: `{"id":42}`, mode: contractQueueFailure, hash: "2576d86064c53f6c54fcdae41dc6ca4713506f81252174ede7d3723ca7e9da75"},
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
