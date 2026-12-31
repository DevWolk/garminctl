package contracts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
)

func TestCloudStatusSchemaAndAnnotations(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	tools, err := newMCPContractClient(t).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, tool := range tools.Tools {
		if tool.Name != "cloud_status" {
			continue
		}

		data, err := json.Marshal(map[string]any{"output": tool.OutputSchema, "annotations": tool.Annotations})
		if err != nil {
			t.Fatal(err)
		}

		const want = "ac3a1bb2e7f8afab498f31832163aa80952b5ef9439a7499f9b67a50219b49f9"
		if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != want {
			t.Fatalf("cloud_status contract changed: SHA256=%s JSON=%s", got, data)
		}

		return
	}

	t.Fatal("cloud_status tool is missing")
}
