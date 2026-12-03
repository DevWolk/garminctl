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
		historyTool:         "cafa1c446c2654347ffcec857ef19f3bbfa27694b69456365e36d463b948aeac",
		"activity_compare":  "ae49f539271794c99156e91a1f09c60cba3c054b64375bc50a12edb0394ca544",
		"activity_similar":  "52ddec759e46e1bee4900e2a087a69e5c1ecc4bb887d07df86643f4859f250bc",
		volumeTool:          "3afcd1d894d92ed6b918ba315f0c387373c4ebec9db5c82ab83cb0bd77aaac01",
		loadTool:            "5515157121a65d2adb53488a21fd5869fa3f15cb066df4c35b139801755bdf79",
		"activity_effort":   "bafcb90945979690f9161afea311744a8a686c28b981dd3f9da8cadc621265ab",
		"strength_progress": "c71d398635e25a9d0eb9a12f24bc1ab1de3e93457e146a8d0a824257a2159e53",
	})
}

func TestHealthAnalysisMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, mode string
		hash                   string
	}{
		{name: "history", tool: historyTool, args: `{}`, hash: "dfd36abfaddce3d3260a28d05db0b00f0d4e899792b5c8a79bbb5ee153748b23"},
		{name: "history connect", tool: historyTool, args: `{"connect":true}`, hash: "294d49998be408cd71be8f9d6cc2026cc250d6de2d3b88054c8f9968011d2f09"},
		{name: "history filtered", tool: historyTool, args: `{"connect":true,"sport":"running","from":"2000-01-01","to":"2000-01-01"}`, hash: "23a273df23734b5cdba31b4b0482883324f8c20a4e8f861e85664864fa37765d"},
		{name: "history bad day", tool: historyTool, args: `{"from":"yesterday"}`, hash: "2cf8cb5ce3d9e484e58db1fcf62115bbf792b8c10c8b12f7eada91ee0ec0b1dc"},
		{name: "history connect fails", tool: historyTool, args: `{"connect":true}`, mode: "connect error", hash: "80594a1250b9ce47d82eb4a0506e3be416d7e584a75e865ddfe4effb213e101e"},
		{name: "compare", tool: "activity_compare", args: `{"files":["` + testdump.HealthActivity + `","connect:1000"]}`, hash: "ddf5c924a81e92e19b8308da6a51b7c75b14ec2d00311ab418d4facd09fbf101"},
		{name: "compare missing", tool: "activity_compare", args: `{"files":["` + testdump.HealthActivity + `","gone.fit"]}`, hash: "48069be7e04a2c64b7c034299452e7975ff7162d3536969c6b608bd99644b568"},
		{name: "similar", tool: "activity_similar", args: `{"file":"connect:1000","connect":true}`, hash: "022ccf5689693f3f7221793e3e73887869d75292986acbc1093350cdb21bf244"},
		{name: "volume range", tool: volumeTool, args: `{"period":"range","from":"2000-01-01","to":"2000-01-02","connect":true}`, hash: "2f173308256991d263f81af8831c26b9835dfa0b071697edb111e6a6fe91ba13"},
		{name: "volume month", tool: volumeTool, args: `{"period":"month","to":"2000-01-31","count":1,"connect":true}`, hash: "877aeef3a01c522802a16f18f2e89837179b36ca147aa9620b2759e511b79c02"},
		{name: "volume bad period", tool: volumeTool, args: `{"period":"year"}`, hash: "17b96679fde27b83be6eab4db14b6c4f08957d9f84afabc8f00200d026441c3f"},
		{name: "effort", tool: "activity_effort", args: `{"file":"` + testdump.HealthActivity + `"}`, hash: "4200f71d759b14f864f88160dad9750b9cf5de59c6c73db800752a6873ba2b0b"},
		{name: "effort missing", tool: "activity_effort", args: `{"file":"gone.fit"}`, hash: "1c2d186af0f3516e554b8cfe10890f861c2f1b81f08d35ad07ea8e5af8cfbb38"},
		{name: "strength", tool: "strength_progress", args: `{"connect":true}`, hash: "33ebb969092202cef157774f0011fad3a28891c1dd458a7c9bd31725b7d46697"},
		{name: "strength watch only", tool: "strength_progress", args: `{}`, hash: "33ebb969092202cef157774f0011fad3a28891c1dd458a7c9bd31725b7d46697"},
		{name: "load without resting hr", tool: loadTool, args: `{}`, mode: "daily error", hash: "07d3a80fd41f9dba9d606d551f0540492b14396f3061dd10e139b3d371e0bff0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, test.mode, test.tool, test.args), test.hash)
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

	if err := json.Unmarshal(callHealthTool(t, "", loadTool, `{"days":5,"connect":true}`), &result); err != nil {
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
