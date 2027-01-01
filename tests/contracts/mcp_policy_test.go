package contracts

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func policyClient(t *testing.T, tools string, readOnly bool) *mcp.ClientSession {
	t.Helper()
	host := contractHost(t)

	policy, err := app.ParseToolPolicy(tools, readOnly)
	if err != nil {
		t.Fatal(err)
	}

	root := testdump.Root(t)

	return newMCPPolicyClient(t, host, func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, policy)
}

func toolNames(t *testing.T, client *mcp.ClientSession) []string {
	t.Helper()

	res, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}

	slices.Sort(names)

	return names
}

func promptNames(t *testing.T, client *mcp.ClientSession) []string {
	t.Helper()

	res, err := client.ListPrompts(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, p := range res.Prompts {
		names = append(names, p.Name)
	}

	slices.Sort(names)

	return names
}

func resourceURIs(t *testing.T, client *mcp.ClientSession) []string {
	t.Helper()

	res, err := client.ListResources(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	var uris []string
	for _, r := range res.Resources {
		uris = append(uris, r.URI)
	}

	slices.Sort(uris)

	return uris
}

func TestMCPToolProfilesLimitTools(t *testing.T) {
	t.Parallel()

	client := policyClient(t, "workouts, settings", false)

	want := []string{
		"watch_data_screens", "watch_set_settings", settingsReadTool, "watch_settings_diff", "watch_settings_schema", "watch_settings_snapshot", "watch_settings_verify",
		"workout_create", workoutDeleteTool, "workout_exercises", "workout_preview", workoutSendTool, workoutsListTool,
		workoutCalendarTool, "workout_get", "workout_reschedule", workoutScheduleTool, "workout_send_scheduled", workoutUnscheduleTool, workoutUpdateTool,
		trainingPlanRemoveTool, "training_plan_schedule", "training_plan_search", "training_plan_tasks", "training_plans",
	}
	slices.Sort(want)

	if got := toolNames(t, client); !slices.Equal(got, want) {
		t.Fatalf("tools=%v want %v", got, want)
	}

	if got := promptNames(t, client); !slices.Equal(got, []string{"build_workout", "change_watch_setting"}) {
		t.Fatalf("prompts=%v", got)
	}

	if got := resourceURIs(t, client); len(got) != 0 {
		t.Fatalf("resources of features that are off: %v", got)
	}

	instructions := client.InitializeResult().Instructions
	if !strings.Contains(instructions, "watch_settings_verify") || strings.Contains(instructions, "cloud_sync") || strings.Contains(instructions, "watch_install_update") {
		t.Fatalf("instructions do not follow the tools:\n%s", instructions)
	}
}

func TestMCPReadOnlyDropsWrites(t *testing.T) {
	t.Parallel()

	client := policyClient(t, "", true)

	res, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]bool{}

	for _, tool := range res.Tools {
		names[tool.Name] = true

		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s changes something but is offered read-only", tool.Name)
		}
	}

	for _, name := range []string{"watch_settings", watchInfoTool, activitiesTool, "workout_preview", "cloud_messages", "watch_software"} {
		if !names[name] {
			t.Errorf("read-only server lacks %s", name)
		}
	}

	// Only the analysis prompts keep all their tools in read-only mode.
	if got := promptNames(t, client); !slices.Equal(got, []string{"activity_deep_dive", "compare_recent", "health_summary", "readiness_check", "training_review"}) {
		t.Fatalf("prompts=%v", got)
	}

	if got := resourceURIs(t, client); !slices.Equal(got, []string{"garminctl://health/today", "garminctl://watch/summary"}) {
		t.Fatalf("resources=%v", got)
	}

	instructions := client.InitializeResult().Instructions
	if strings.Contains(instructions, "confirm=true") || strings.Contains(instructions, "watch_set_settings") {
		t.Fatalf("instructions name tools that are off:\n%s", instructions)
	}
}

// toolTakes reports whether one of the tools has the property in its input.
func toolTakes(t *testing.T, tools []*mcp.Tool, property string) bool {
	t.Helper()

	return slices.ContainsFunc(tools, func(tool *mcp.Tool) bool {
		var schema struct {
			Properties map[string]any `json:"properties"`
		}

		if err := json.Unmarshal(mustJSON(t, tool.InputSchema), &schema); err != nil {
			t.Fatal(err)
		}

		_, ok := schema.Properties[property]

		return ok
	})
}

func TestInstructionsFollowTheTools(t *testing.T) {
	t.Parallel()

	everything := toolNames(t, policyClient(t, "", false))
	word := regexp.MustCompile("[a-z]+(_[a-z]+)+")

	for _, profile := range append([]string{""}, app.ToolProfiles...) {
		for _, readOnly := range []bool{false, true} {
			t.Run(fmt.Sprintf("-tools=%s -read-only=%v", profile, readOnly), func(t *testing.T) {
				t.Parallel()

				client := policyClient(t, profile, readOnly)
				offered := toolNames(t, client)
				instructions := client.InitializeResult().Instructions

				for _, name := range word.FindAllString(instructions, -1) {
					if slices.Contains(everything, name) && !slices.Contains(offered, name) {
						t.Errorf("the instructions name %s, which is off", name)
					}
				}

				res, err := client.ListTools(t.Context(), nil)
				if err != nil {
					t.Fatal(err)
				}

				if got, want := strings.Contains(instructions, "confirm=true"), toolTakes(t, res.Tools, "confirm"); got != want {
					t.Errorf("the instructions explain a confirmation: %v, a tool takes one: %v", got, want)
				}

				if got, want := strings.Contains(instructions, "base64"), toolTakes(t, res.Tools, "data"); got != want {
					t.Errorf("the instructions explain a file: %v, a tool takes one: %v", got, want)
				}
			})
		}
	}
}

func TestInstructionsNameWhatNeedsNoWatch(t *testing.T) {
	t.Parallel()

	for profile, want := range map[string]string{
		"activities": "Gear, the activities in Garmin Connect and the training analysis are available without a watch.",
		"health":     "Health data and goals are kept in Garmin Connect and available without a watch.",
		"music":      "",
	} {
		t.Run(profile, func(t *testing.T) {
			t.Parallel()

			instructions := policyClient(t, profile, false).InitializeResult().Instructions
			if got := regexp.MustCompile("(?m)^.*without a watch.*$").FindString(instructions); got != want {
				t.Errorf("without a watch: %q, want %q", got, want)
			}
		})
	}
}

// Garmin Connect gives a started plan another id than the catalogue plan has.
func TestInstructionsSayWhichPlanFitsATool(t *testing.T) {
	t.Parallel()

	instructions := policyClient(t, "workouts", false).InitializeResult().Instructions

	want := []string{
		"- training_plans or training_plan_search trainingPlanId for training_plan_tasks;",
		"- training_plan_search trainingPlanId for training_plan_schedule;",
		"- training_plans trainingPlanId for training_plan_remove, never the one from training_plan_search;",
	}
	if got := regexp.MustCompile("(?m)^.*training_plan.*$").FindAllString(instructions, -1); !slices.Equal(got, want) {
		t.Errorf("training plans: %q, want %q", got, want)
	}
}

func TestMCPToolProfileUnknown(t *testing.T) {
	t.Parallel()

	if _, err := app.ParseToolPolicy("settings,alarms", false); err == nil || !strings.Contains(err.Error(), "alarms") {
		t.Fatalf("unknown profile error=%v", err)
	}

	p, err := app.ParseToolPolicy(" Workouts,settings,workouts ", true)
	if err != nil || p.String() != "tools=settings,workouts read-only" {
		t.Fatalf("policy=%q error=%v", p.String(), err)
	}

	if (mcpx.Policy{}).String() != "" {
		t.Fatal("the default policy has a name")
	}
}

func TestMCPPromptsAndResources(t *testing.T) {
	t.Parallel()

	client := newMCPContractClient(t)

	got, err := client.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "change_watch_setting", Arguments: map[string]string{"request": "turn the backlight down"}})
	if err != nil {
		t.Fatal(err)
	}

	text, ok := got.Messages[0].Content.(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "turn the backlight down") || !strings.Contains(text.Text, "dryRun=true") {
		t.Fatalf("prompt=%+v", got.Messages[0].Content)
	}

	res, err := client.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "garminctl://watch/summary"})
	if err != nil {
		t.Fatal(err)
	}

	var summary map[string]any
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &summary); err != nil || res.Contents[0].MIMEType != "application/json" {
		t.Fatalf("summary=%s error=%v", res.Contents[0].Text, err)
	}

	info, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: watchInfoTool})
	if err != nil || info.IsError {
		t.Fatalf("watch_info=%+v error=%v", info, err)
	}

	want, err := json.Marshal(info.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	gotJSON, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}

	var a, b any
	if json.Unmarshal(want, &a) != nil || json.Unmarshal(gotJSON, &b) != nil || string(mustJSON(t, a)) != string(mustJSON(t, b)) {
		t.Fatalf("summary resource differs from watch_info:\n%s\n%s", gotJSON, want)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestMCPFileInputs(t *testing.T) {
	t.Parallel()

	client := newMCPContractClient(t)

	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{tool: "music_add", args: map[string]any{musicNameKey: "a.mp3", "data": ""}, want: "empty"},
		{tool: "music_add", args: map[string]any{musicNameKey: "a.mp3", "data": "not base64!"}, want: "base64"},
		{tool: "watch_install_app", args: map[string]any{"data": "AAAA"}, want: ".PRG"},
		{tool: "music_remove", args: map[string]any{"path": "Music/../GARMIN/Settings/Settings.fit"}, want: "plain path"},
	} {
		res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err != nil {
			t.Fatal(err)
		}

		text := ""

		if len(res.Content) > 0 {
			if c, ok := res.Content[0].(*mcp.TextContent); ok {
				text = c.Text
			}
		}

		if !res.IsError || !strings.Contains(text, tc.want) {
			t.Errorf("%s %v: error=%v text=%q, want %q", tc.tool, tc.args, res.IsError, text, tc.want)
		}
	}
}
