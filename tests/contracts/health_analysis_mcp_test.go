package contracts

import (
	"encoding/json"
	"slices"
	"testing"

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
		historyTool:         "edffec83652b338500f87d2a7a92f019a5a7283111abe0c7fe72e58a78a3add4",
		"activity_compare":  "ae49f539271794c99156e91a1f09c60cba3c054b64375bc50a12edb0394ca544",
		"activity_similar":  "c82124cd921f0ef735bf09133d46daaf6984fd7dcac2060439eb40118c4e4965",
		volumeTool:          "60bd6e21fc818986fb911d808569e6eb0462c0dfe082d2b9f33f9d5cb4deca65",
		loadTool:            "f2e0989d597ed8cc8f74a1d49769f393f7d01dcfbc7a183e8c1919a823fea516",
		"activity_effort":   "bafcb90945979690f9161afea311744a8a686c28b981dd3f9da8cadc621265ab",
		"strength_progress": "ef3e109c14f69d802db2c42eae075d9ad4798fc5a5a2947e0bc3329d1c693195",
	})
}

func TestHealthAnalysisMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, mode string
		hash                   string
	}{
		{name: "history", tool: historyTool, args: `{}`, hash: "dfd36abfaddce3d3260a28d05db0b00f0d4e899792b5c8a79bbb5ee153748b23"},
		{name: "history connect", tool: historyTool, args: `{"connect":true}`, hash: "d4f3755bf9c054f10e32ff7d22d555b8988dec9b5aea9b3f52cafc075ec5910c"},
		{name: "history filtered", tool: historyTool, args: `{"connect":true,"sport":"running","from":"2000-01-01","to":"2000-01-01"}`, hash: "7d641b939e798c114152bbd9133650b934f1c9bfc12bb5715ca62b178d607428"},
		{name: "history bad day", tool: historyTool, args: `{"from":"yesterday"}`, hash: "2cf8cb5ce3d9e484e58db1fcf62115bbf792b8c10c8b12f7eada91ee0ec0b1dc"},
		{name: "history connect fails", tool: historyTool, args: `{"connect":true}`, mode: "connect error", hash: "80594a1250b9ce47d82eb4a0506e3be416d7e584a75e865ddfe4effb213e101e"},
		{name: "compare", tool: "activity_compare", args: `{"files":["` + testdump.HealthActivity + `","connect:1000"]}`, hash: "e937a3d149a800aa23ab97060933d69f815c90c00652bb3bafb7701b1f6c8639"},
		{name: "compare missing", tool: "activity_compare", args: `{"files":["` + testdump.HealthActivity + `","gone.fit"]}`, hash: "5c6b92bbdda5a542cea99dc1d3402587b311f01480358a6cc4b5dfd7a192a094"},
		{name: "similar", tool: "activity_similar", args: `{"file":"connect:1000","connect":true}`, hash: "e25b8771a187463bf310687974f15e49322a2737a5e19b9ee462e82e0bf6de39"},
		{name: "volume range", tool: volumeTool, args: `{"period":"range","from":"2000-01-01","to":"2000-01-02","connect":true}`, hash: "9ee849f753530eada1db895e138891d4fbe1b2f2cc984011d9c9e8ce53674438"},
		{name: "volume month", tool: volumeTool, args: `{"period":"month","to":"2000-01-31","count":1,"connect":true}`, hash: "93fff53f3d6d3fdf953b14aececf1205c87aac3872d5ca7e831613c675330c1e"},
		{name: "volume bad period", tool: volumeTool, args: `{"period":"year"}`, hash: "17b96679fde27b83be6eab4db14b6c4f08957d9f84afabc8f00200d026441c3f"},
		{name: "effort", tool: "activity_effort", args: `{"file":"` + testdump.HealthActivity + `"}`, hash: "4200f71d759b14f864f88160dad9750b9cf5de59c6c73db800752a6873ba2b0b"},
		{name: "effort missing", tool: "activity_effort", args: `{"file":"gone.fit"}`, hash: "1c2d186af0f3516e554b8cfe10890f861c2f1b81f08d35ad07ea8e5af8cfbb38"},
		{name: "strength", tool: "strength_progress", args: `{"connect":true}`, hash: "33ebb969092202cef157774f0011fad3a28891c1dd458a7c9bd31725b7d46697"},
		{name: "strength watch only", tool: "strength_progress", args: `{}`, hash: "33ebb969092202cef157774f0011fad3a28891c1dd458a7c9bd31725b7d46697"},
		{name: "load without resting hr", tool: loadTool, args: `{}`, mode: "daily error", hash: "07d3a80fd41f9dba9d606d551f0540492b14396f3061dd10e139b3d371e0bff0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, healthContractClient(t, test.mode), test.tool, test.args), test.hash)
		})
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
