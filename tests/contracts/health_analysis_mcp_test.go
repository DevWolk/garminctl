package contracts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	loadTool    = "training_load"
	historyTool = "activity_history"
	volumeTool  = "training_volume"
)

func TestHealthAnalysisMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{
		historyTool:         "31c862c44aa1afb2b0df55b4f65af9e4649c1ffd5f68e5d7c19fea9cd4ea9931",
		"activity_compare":  "95a7e765d5e396021cc953762191bcc48a467025ec4e7877a12571621808b80d",
		"activity_similar":  "d0b763f292f37c9fa5e4cd2e027277c8f6ff79b349830d20e4a6aa451e7cb59a",
		volumeTool:          "60bd6e21fc818986fb911d808569e6eb0462c0dfe082d2b9f33f9d5cb4deca65",
		loadTool:            "f2e0989d597ed8cc8f74a1d49769f393f7d01dcfbc7a183e8c1919a823fea516",
		"activity_effort":   "8e9d9868aa7e715bf6c48efacfc1e8b784798b1272e38de0e32c5007ee802ac7",
		"strength_progress": "ef3e109c14f69d802db2c42eae075d9ad4798fc5a5a2947e0bc3329d1c693195",
	})
}

func TestHealthAnalysisMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, mode string
		hash                   string
	}{
		{name: "history", tool: historyTool, args: `{}`, hash: "e0f7d3d02be19d89be8dbf110d2ab53ab745445e6310e849413282348b53867f"},
		{name: "history connect", tool: historyTool, args: `{"connect":true}`, hash: "61c7d72b46d5fe7e469f580b06431f1f65c55805ae7e1e3a087b5e2cb5c7a019"},
		{name: "history filtered", tool: historyTool, args: `{"connect":true,"sport":"running","from":"2000-01-01","to":"2000-01-01"}`, hash: "79b80dcc1d9c7babf82763ac062afdf6e140349c89e5253988bec986ccfe4768"},
		{name: "history limited", tool: historyTool, args: `{"connect":true,"limit":1}`, hash: "67b445c4dff9b19ea9caadc172fc8670476af9e9d4e0d11971ca7183b49bb8cc"},
		{name: "history bad day", tool: historyTool, args: `{"from":"yesterday"}`, hash: "2cf8cb5ce3d9e484e58db1fcf62115bbf792b8c10c8b12f7eada91ee0ec0b1dc"},
		{name: "history connect fails", tool: historyTool, args: `{"connect":true}`, mode: "connect error", hash: "9d2993dc8da2cb110e45003d436be0c83df7c943215cc6a27babe42609a72e81"},
		{name: "compare", tool: "activity_compare", args: `{"files":["` + testdump.HealthActivity + `","connect:1000"]}`, hash: "0d92c345f17ecefa578eaf91453af5ab9e548aee1fb70fe79aea19a9b48a17ee"},
		{name: "compare missing", tool: "activity_compare", args: `{"files":["` + testdump.HealthActivity + `","gone.fit"]}`, hash: "5c6b92bbdda5a542cea99dc1d3402587b311f01480358a6cc4b5dfd7a192a094"},
		{name: "similar", tool: "activity_similar", args: `{"file":"connect:1000","connect":true}`, hash: "b32ea8b71d74f9ae5ad5423cc17ffea679fb270d3a04ea388f64cbe6e2ea2717"},
		{name: "volume range", tool: volumeTool, args: `{"period":"range","from":"2000-01-01","to":"2000-01-02","connect":true}`, hash: "9ee849f753530eada1db895e138891d4fbe1b2f2cc984011d9c9e8ce53674438"},
		{name: "volume month", tool: volumeTool, args: `{"period":"month","to":"2000-01-31","count":1,"connect":true}`, hash: "93fff53f3d6d3fdf953b14aececf1205c87aac3872d5ca7e831613c675330c1e"},
		{name: "volume bad period", tool: volumeTool, args: `{"period":"year"}`, hash: "17b96679fde27b83be6eab4db14b6c4f08957d9f84afabc8f00200d026441c3f"},
		{name: "effort", tool: "activity_effort", args: `{"file":"` + testdump.HealthActivity + `"}`, hash: "ad7cca54e5de57736bd24bbd23b7cdff6b3c6fe443cbe67a2282111490d81db3"},
		{name: "effort missing", tool: "activity_effort", args: `{"file":"gone.fit"}`, hash: "1c2d186af0f3516e554b8cfe10890f861c2f1b81f08d35ad07ea8e5af8cfbb38"},
		{name: "strength", tool: "strength_progress", args: `{"connect":true}`, hash: "33ebb969092202cef157774f0011fad3a28891c1dd458a7c9bd31725b7d46697"},
		{name: "strength watch only", tool: "strength_progress", args: `{}`, hash: "33ebb969092202cef157774f0011fad3a28891c1dd458a7c9bd31725b7d46697"},
		{name: "load without resting hr", tool: loadTool, args: `{}`, mode: "empty", hash: "07d3a80fd41f9dba9d606d551f0540492b14396f3061dd10e139b3d371e0bff0"},
		{name: "load with failed requests", tool: loadTool, args: `{}`, mode: "daily error", hash: "f3e7ba9c5d629f3625a551ce1036b4fedf9cdf921ceaed59feb3427837d63776"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, healthContractClient(t, test.mode), test.tool, test.args), test.hash)
		})
	}
}

// Two activities are on the watch. 31 more are in the cache, since the watch deleted
// their files.
func TestAnAssistantGetsTheNewestThirtyActivities(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	client := healthContractClient(t, "") // decodes the two and saves the cache

	files, err := filepath.Glob(filepath.Join(paths.Cache(), "activities-*.json"))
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
func TestHealthAnalysisMCPLoad(t *testing.T) { //nolint:paralleltest // isolates process cache paths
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

func TestHealthAnalysisMCPPrompts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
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
