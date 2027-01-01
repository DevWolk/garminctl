package contracts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	loadTool     = "training_load"
	historyTool  = "activity_history"
	volumeTool   = "training_volume"
	compareTool  = "activity_compare"
	strengthTool = "strength_progress"
)

func TestHealthAnalysisMCPToolContracts(t *testing.T) {
	t.Parallel()

	checkToolContracts(t, map[string]string{
		historyTool:        "36ac30cb8a3f3f92f8d827c6a711e1cabf9db72d9cfe5b4506ac35460195df1e",
		compareTool:        "2361659f8ca3db28eecb43f37575a9de7f6f071c2366cda9585b9361114a7887",
		"activity_similar": "179cf1ede1250e32cbea92eb38fdbcba795c03464936466395fdad99fd15957c",
		volumeTool:         "a05f406bc303ee072ee79feff9c5db47434f968ecc11751e526f50971164ad9f",
		loadTool:           "e455f54ec0ac078a32632129568135d9f3e659c5aebca78f0398457095573f39",
		"activity_effort":  "8e9d9868aa7e715bf6c48efacfc1e8b784798b1272e38de0e32c5007ee802ac7",
		strengthTool:       "2f117068deca3aa72a7ceeee3490d298ee8a90cae1b58c2b4a0bbff2f4edba8a",
	})
}

func TestHealthAnalysisMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, tool, args, mode string
		hash                   string
	}{
		{name: "history", tool: historyTool, args: `{}`, hash: "32407965d5d7eff56e8207fb739249067dde0ba2cccf4fbf0f7890358b4b3708"},
		{name: "history connect", tool: historyTool, args: `{"connect":true}`, hash: "02a099aa2eae3b10a1a21f4473c45341d3bc5a1da8a3785a4a609c6349bf84c8"},
		{name: "history filtered", tool: historyTool, args: `{"connect":true,"sport":"running","from":"2000-01-01","to":"2000-01-01"}`, hash: "d6a06960042316043c0b5dc58c7b8afa4321072df11e61190c9c3cbd80a5a9aa"},
		{name: "history limited", tool: historyTool, args: `{"connect":true,"limit":1}`, hash: "bc96e917a00ba502edc3e998c44a49d1a9a53952de515f56751882ffb333ab43"},
		{name: "history bad day", tool: historyTool, args: `{"from":"yesterday"}`, hash: "2cf8cb5ce3d9e484e58db1fcf62115bbf792b8c10c8b12f7eada91ee0ec0b1dc"},
		{name: "history connect fails", tool: historyTool, args: `{"connect":true}`, mode: "connect error", hash: "e40e2488d7e6ad830478c388cf2354743647b9159eaa8e1a754df63fac6cdb77"},
		{name: "compare", tool: compareTool, args: `{"files":["` + testdump.HealthActivity + `","connect:1000"]}`, hash: "a0cce66575ff5e6a8ff9138ab2a8649fc609417df68e4bb9d839edfd5d5fd5b0"},
		{name: "compare missing", tool: compareTool, args: `{"files":["` + testdump.HealthActivity + `","gone.fit"]}`, hash: "5c6b92bbdda5a542cea99dc1d3402587b311f01480358a6cc4b5dfd7a192a094"},
		{name: "similar", tool: "activity_similar", args: `{"file":"connect:1000","connect":true}`, hash: "c5517a067e8fc4e5a7100d6d8b114691bc69d728fa501c72fbff443b6113c5dc"},
		{name: "volume range", tool: volumeTool, args: `{"period":"range","from":"2000-01-01","to":"2000-01-02","connect":true}`, hash: "86d2d6386c5a7dc9c91c4de35cc693b3ff1b60c0787a09be9d986fd29c6017c4"},
		{name: "volume month", tool: volumeTool, args: `{"period":"month","to":"2000-01-31","count":1,"connect":true}`, hash: "60c48b75b4807fa22652208fe738da2f20078d3c1b9953de334b5cfd143be00a"},
		{name: "volume bad period", tool: volumeTool, args: `{"period":"year"}`, hash: "17b96679fde27b83be6eab4db14b6c4f08957d9f84afabc8f00200d026441c3f"},
		{name: "effort", tool: "activity_effort", args: `{"file":"` + testdump.HealthActivity + `"}`, hash: "ad7cca54e5de57736bd24bbd23b7cdff6b3c6fe443cbe67a2282111490d81db3"},
		{name: "effort missing", tool: "activity_effort", args: `{"file":"gone.fit"}`, hash: "1c2d186af0f3516e554b8cfe10890f861c2f1b81f08d35ad07ea8e5af8cfbb38"},
		{name: "strength", tool: strengthTool, args: `{"connect":true}`, hash: "237410a4ffaf98d7e3d6185d95dfe43e4540c6a989ffcfbd4e10295cb612fbbe"},
		{name: "strength watch only", tool: strengthTool, args: `{}`, hash: "0a6982fbeb7be6c01c31f6a778901c734cb28d6f3e7daa20b1c4ae4d6d1a5122"},
		{name: "load without resting hr", tool: loadTool, args: `{}`, mode: "empty", hash: "07d3a80fd41f9dba9d606d551f0540492b14396f3061dd10e139b3d371e0bff0"},
		{name: "load with failed requests", tool: loadTool, args: `{}`, mode: "daily error", hash: "f3e7ba9c5d629f3625a551ce1036b4fedf9cdf921ceaed59feb3427837d63776"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			testdump.CheckDigest(t, callHealthTool(t, healthContractClient(t, test.mode), test.tool, test.args), test.hash)
		})
	}
}

// The prompts about training are asked with the watch on the wrist, and these are the
// tools they name.
func TestTheAnalysesAnswerWithoutTheWatch(t *testing.T) {
	t.Parallel()

	host, _ := healthHost(t, "")

	files, err := filepath.Glob(filepath.Join(host.Cache, "activities-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("caches = %q, %v", files, err)
	}

	read := time.Date(2026, time.December, 30, 19, 46, 0, 0, time.Local)
	if err := os.Chtimes(files[0], read, read); err != nil {
		t.Fatal(err)
	}

	client := newMCPContractClientWithOpener(t, host, noWatch)

	for tool, args := range map[string]map[string]any{
		historyTool:        nil,
		compareTool:        {"files": []string{testdump.HealthActivity, "connect:1000"}},
		"activity_similar": {"file": testdump.HealthActivity},
		volumeTool:         nil,
		loadTool:           nil,
		strengthTool:       nil,
	} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			type coverage struct{ BasedOn, Errors []string }

			var got coverage
			callSettingsTool(t, client, tool, args, &got)

			want := coverage{
				BasedOn: []string{"summaries kept on this computer (watch last read 2026-12-30 19:46)", "Garmin Connect"},
				Errors:  []string{"watch: no watch connected"},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%+v, want %+v", got, want)
			}
		})
	}
}

// Two activities are on the watch. 31 more are in the cache, since the watch deleted
// their files.
func TestAnAssistantGetsTheNewestThirtyActivities(t *testing.T) {
	t.Parallel()

	client, folder := healthContractClientAndCache(t, "") // decodes the two and saves the cache

	files, err := filepath.Glob(filepath.Join(folder, "activities-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("caches = %q, %v", files, err)
	}

	var cache struct {
		Entries map[string]any `json:"entries"`
	}

	data, err := os.ReadFile(files[0])
	if err := errors.Join(err, json.Unmarshal(data, &cache)); err != nil {
		t.Fatal(err)
	}

	for i := range 31 {
		name := fmt.Sprintf("kept-%02d.fit", i)
		cache.Entries[name] = map[string]any{"file": name, "sport": "running", "start": time.Date(1999, time.December, 1+i, 0, 0, 0, 0, time.UTC)}
	}

	if data, err = json.Marshal(cache); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(files[0], data, 0o600); err != nil {
		t.Fatal(err)
	}

	var got struct {
		Activities []struct{ File string }
		Total      int
	}
	callSettingsTool(t, client, historyTool, nil, &got)

	// The file that cannot be decoded has no start, so it comes last.
	if len(got.Activities) != 30 || got.Total != 33 || got.Activities[29].File != "kept-02.fit" {
		t.Fatalf("%d of %d activities, the last %+v", len(got.Activities), got.Total, got.Activities[len(got.Activities)-1])
	}
}

// The load model ends today, so its days are checked by shape.
func TestHealthAnalysisMCPLoad(t *testing.T) {
	t.Parallel()

	var result struct {
		StructuredContent struct {
			Scale  string `json:"scale"`
			Inputs struct {
				RestHR     float64 `json:"restHr"`
				MaxHR      float64 `json:"maxHr"`
				Threshold  float64 `json:"thresholdHr"`
				RestSource string  `json:"restSource"`
				MaxSource  string  `json:"maxSource"`
			} `json:"inputs"`
			Days []struct {
				Date string `json:"date"`
			} `json:"days"`
		} `json:"structuredContent"`
		IsError bool `json:"isError"`
	}

	if err := json.Unmarshal(callHealthTool(t, healthContractClient(t, ""), loadTool, `{"days":5,"connect":true}`), &result); err != nil {
		t.Fatal(err)
	}

	got := result.StructuredContent
	if result.IsError || len(got.Days) != 5 || got.Scale == "" {
		t.Fatalf("load=%+v", result)
	}

	if got.Inputs.RestHR != 55 || got.Inputs.RestSource != "Garmin Connect, last 7 days" || got.Inputs.MaxHR != 172 || got.Inputs.MaxSource != "highest in an activity" || got.Inputs.Threshold != 155 {
		t.Fatalf("inputs=%+v", got.Inputs)
	}
}

func TestHealthAnalysisMCPPrompts(t *testing.T) {
	t.Parallel()

	client := newMCPContractClient(t)

	res, err := client.ListPrompts(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, p := range res.Prompts {
		names = append(names, p.Name)
	}

	for _, want := range []string{"training_review", "readiness_check", "activity_deep_dive", "compare_recent", "health_summary"} {
		if !slices.Contains(names, want) {
			t.Fatalf("prompt %s missing from %v", want, names)
		}
	}

	got, err := client.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "training_review", Arguments: map[string]string{"weeks": "6"}})
	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}

	testdump.CheckDigest(t, data, "dbc74d43171a24ce2a925911e3901c663a0435b54e6626ba437b37b669ed055e")
}
