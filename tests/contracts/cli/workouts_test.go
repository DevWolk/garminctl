package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	workoutCreateCommand = "create"
	workoutSendCommand   = "send"
	workoutSendFlag      = "-send"
)

const (
	workoutsCommand  = "workouts"
	exercisesCommand = "exercises"
	catalogFlag      = "-catalog"
)

func TestWorkoutsCLIContracts(t *testing.T) { //nolint:paralleltest // isolates the account path and process HTTP transport
	for _, test := range []struct { //nolint:paralleltest // subtests replace process account paths and HTTP transport
		name                  string
		args                  []string
		mode                  string
		json, file, normalize bool
		code                  int
		hash                  string
	}{
		{name: "default workout text", hash: "5735e7b1f9bce3140c146f177c4314c1f6774fbc8422082633ce603977102e99"},
		{name: "workout JSON", json: true, hash: "051f1ce24c6300be428b710bcf7eaa17a55afd47d574c6705b7b5cf11788cb10"},
		{name: "empty JSON", json: true, mode: "empty", hash: "37517e5f3dc66819f61f5a7bb8ace1921282415f10551d2defa5c3eb0985b570"},
		{name: workoutCreateCommand, args: []string{workoutCreateCommand}, file: true, hash: "3de95b6ccf6782b11ed6b2d5655f267a023f99d380638bc4af8698884cd21b24"},
		{name: "create JSON flag", args: []string{workoutCreateCommand}, file: true, json: true, hash: "3de95b6ccf6782b11ed6b2d5655f267a023f99d380638bc4af8698884cd21b24"},
		{name: "local", args: []string{workoutCreateCommand, "-local", workoutSendFlag}, file: true, normalize: true, hash: "fa63f4701601d9a237d56809f3cfc3e5b1fc3db5c7a9ce4b8a2f09065480cfa5"},
		{name: "create and send", args: []string{workoutCreateCommand, workoutSendFlag}, file: true, normalize: true, hash: "ad8c9e800c0f8511847ab98f1a533b51aa30d1171b4375eb57ed9d229a1d8605"},
		{name: "partial create", args: []string{workoutCreateCommand, workoutSendFlag}, file: true, mode: "queue failure", code: 1, hash: "e6605ba52ee0061d4464f7665ff751ba73dcd1fa33160ed384364179eafc536f"},
		{name: workoutSendCommand, args: []string{workoutSendCommand, "42"}, normalize: true, hash: "0b94d4ec570b2e28299a91798415d6ba46138738d97b1c9853c2186bbfe0fdda"},
		{name: "remove", args: []string{"rm", "42"}, hash: "de8b0736958e703e0df953d048464b951380f372e90d2d480cd55f57b1d0af45"},
		{name: "remove JSON", args: []string{"rm", "42"}, json: true, hash: "05c7a58837a1be3a290cc6c7f45ccfb3083f5bd7795aa57876f8541394e2dc34"},
		{name: "remove without an id", args: []string{"rm"}, code: 2, hash: "e80cbf8a36a141f8e7790508e9163e0b616ee00243496e019d3d84e6eab319a0"},
		{name: "remove an id that is no number", args: []string{"rm", "x"}, code: 2, hash: "afe7aa8f847e6bf8cbef8e936c01d7d5aef43f841520042d0cf62e1dd5719d4f"},
		{name: "remove a missing workout", args: []string{"rm", "44"}, code: 1, hash: "b4053e12ace14a0cded94dd4124fd1e660402a0603d3a387cf4841b232ef1009"},
		{name: "missing send id", args: []string{workoutSendCommand}, code: 2, hash: "4069ec80028d721152141a16a4820c5c683badb991055e32911fe2a0135f36ae"},
		{name: "invalid id", args: []string{workoutSendCommand, "x"}, code: 2, hash: "afe7aa8f847e6bf8cbef8e936c01d7d5aef43f841520042d0cf62e1dd5719d4f"},
		{name: "exercises", args: []string{exercisesCommand, catalogFlag, "yoga", "downward", "dog"}, hash: "c0d93b7b2280f5a5688103308311b52471f467083e4e23460460971de8122b4b"},
		{name: "exercises JSON", args: []string{exercisesCommand, "neck", "tilts"}, json: true, hash: "21d41040ef67563073123e8ee8f2c8dbcceaa9c14fdff6fc85fbe6fde2e33fa5"},
		{name: "unknown exercise catalog", args: []string{exercisesCommand, catalogFlag, "running"}, code: 2, hash: "f53e6ef0feb4d8c06756a66d35fcaf00fe051693889d31bb29d914c0709110fc"},
		{name: "exercises by title", args: []string{exercisesCommand, "child's", "pose"}, hash: "bb04048bb820b38e27f9d311cd3c2b9842f92897a1a09e68fbc08fcbf964277e"},
		{name: "exercises short words", args: []string{exercisesCommand, catalogFlag, "strength", "v", "up"}, hash: "784e66a2d7c9f7d30eea499aa3bad33f5e836897ece70365fe1dfee2a93f9770"},
		{name: "exercises by muscle", args: []string{exercisesCommand, catalogFlag, "mobility", "-muscle", "shoulders", "shoulder"}, hash: "2e2a66e0a817066f7edd65b83d771506a08576347fc6826a09ad7b90bcc1f662"},
		{name: "unknown exercise muscle", args: []string{exercisesCommand, "-muscle", "wings"}, code: 2, hash: "2e5808ac6e2b4aa3caf6c300736956d9ac1c3a95392ec6985f795b90d2329a60"},
		{name: "unknown", args: []string{"other"}, code: 2, hash: "a53817c60c23d336ffe6f44a51db163beffb25456d9227a48778e53e83edeffe"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.WorkoutCLIEnvironment(t, test.mode)
			root := testdump.WorkoutRoot(t)

			args := append([]string(nil), test.args...)
			if test.file {
				p := filepath.Join(t.TempDir(), "workout.json")
				if err := os.WriteFile(p, []byte(testdump.WorkoutSpecJSON), 0o600); err != nil {
					t.Fatal(err)
				}

				args = append(args, p)
			}

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(append(argv, workoutsCommand), args...)

			var output, diagnostics bytes.Buffer

			err := run(argv, &output, &diagnostics)
			if exitCode(err) != test.code || diagnostics.Len() != 0 {
				t.Fatalf("code=%d error=%v diagnostics=%s", exitCode(err), err, &diagnostics)
			}

			data := output.Bytes()
			if err != nil {
				data = append(data, []byte("error: "+err.Error())...)
			}

			if test.normalize {
				data = testdump.NormalizePendingPath(t, data)
			}

			data = []byte(strings.ReplaceAll(string(data), root, "<root>"))
			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

func TestWorkoutsCLIWithoutAWatch(t *testing.T) { //nolint:paralleltest // isolates the account path and process HTTP transport
	spec := filepath.Join(t.TempDir(), "workout.json")
	if err := os.WriteFile(spec, []byte(testdump.WorkoutSpecJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name  string
		args  []string
		code  int
		saves []string // what reaches Garmin Connect
	}{
		{name: "Connect workouts"},
		{name: "remove", args: []string{"rm", "42"}, saves: []string{"DELETE /workout-service/workout/42"}},
		{name: workoutCreateCommand, args: []string{workoutCreateCommand, spec}, saves: []string{"POST /workout-service/workout"}},
		// A second try would leave two workouts in Garmin Connect.
		{name: "create and send", args: []string{workoutCreateCommand, workoutSendFlag, spec}, code: 1},
		{name: workoutSendCommand, args: []string{workoutSendCommand, "42"}, code: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			writes := testdump.WorkoutCLIEnvironment(t, "")

			var output, diagnostics bytes.Buffer

			args := append([]string{rootFlag, filepath.Join(t.TempDir(), "no-watch"), workoutsCommand}, test.args...)
			if err := run(args, &output, &diagnostics); exitCode(err) != test.code || diagnostics.Len() != 0 {
				t.Fatalf("error=%v diagnostics=%s", err, &diagnostics)
			}

			var saves []string

			for _, write := range writes() {
				request, _, _ := strings.Cut(write, " {") // the workout itself
				saves = append(saves, request)
			}

			if !slices.Equal(saves, test.saves) {
				t.Fatalf("requests = %q, want %q", saves, test.saves)
			}
		})
	}
}

func TestWorkoutExercisesCLINeedsNoWatch(t *testing.T) {
	t.Parallel()

	var output, diagnostics bytes.Buffer

	missing := filepath.Join(t.TempDir(), "no-watch")
	if err := run([]string{rootFlag, missing, workoutsCommand, exercisesCommand, "thread", "needle"}, &output, &diagnostics); err != nil || diagnostics.Len() != 0 {
		t.Fatalf("error=%v diagnostics=%s", err, &diagnostics)
	}

	if !strings.HasPrefix(output.String(), "POSE/THREAD_THE_NEEDLE ") {
		t.Fatalf("output = %q", &output)
	}
}

func TestAFileThatIsNoWorkoutIsAWrongValue(t *testing.T) { //nolint:paralleltest // isolates the account path and process HTTP transport
	testdump.WorkoutCLIEnvironment(t, "")

	broken, misspelled := filepath.Join(t.TempDir(), "broken.json"), filepath.Join(t.TempDir(), "misspelled.json")
	if err := errors.Join(
		os.WriteFile(broken, []byte("{"), 0o600),
		os.WriteFile(misspelled, []byte(`{"name":"x","sport":"strength","steps":[{"reps":5,"weight":20}]}`), 0o600),
	); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{workoutsCommand, workoutCreateCommand, broken}, {workoutsCommand, workoutCreateCommand, misspelled}, {"health", "sets", "1001", broken}} {
		if err := run(args, io.Discard, io.Discard); exitCode(err) != 2 {
			t.Errorf("%v: exit=%d error=%v", args, exitCode(err), err)
		}
	}
}

func TestACreatedWorkoutNamesItsExercises(t *testing.T) { //nolint:paralleltest // isolates the account path and process HTTP transport
	testdump.WorkoutCLIEnvironment(t, "")

	file := filepath.Join(t.TempDir(), "workout.json")
	if err := os.WriteFile(file, []byte(`{"name":"x","sport":"yoga","steps":[{"exercise":"POSE/CAT","duration":"30s"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run([]string{workoutsCommand, workoutCreateCommand, file}, &out, io.Discard); err != nil || !strings.Contains(out.String(), "\nexercise: POSE/CAT  Cat Pose  hips, abs, chest, lower back\n") {
		t.Fatalf("error=%v output=%s", err, &out)
	}
}
