package contracts

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDeleteToolDeletesOnlyAfterConfirm(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process-wide account paths
	const path = "GARMIN/NewFiles/pending.fit"

	root := testdump.Root(t)
	file := filepath.Join(root, filepath.FromSlash(path))

	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o750), os.WriteFile(file, []byte("pending"), 0o600)); err != nil {
		t.Fatal(err)
	}

	isolateContractAccount(t)
	client := newMCPContractClientForRoot(t, root)

	preview, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: watchDeleteTool, Arguments: map[string]any{watchPathKey: path}})
	if err != nil || preview.IsError {
		t.Fatalf("delete preview failed: %+v, %v", preview, err)
	}

	if _, err := os.Stat(file); err != nil {
		t.Fatalf("delete without confirm removed the file: %v", err)
	}

	deleted, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: watchDeleteTool, Arguments: map[string]any{watchPathKey: path, confirmKey: true}})
	if err != nil || deleted.IsError {
		t.Fatalf("delete tool failed: %+v, %v", deleted, err)
	}

	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed delete kept the file: %v", err)
	}
}

func TestDeleteToolRefusesWhatTheWatchMaintains(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process-wide account paths
	root := testdump.Root(t)
	isolateContractAccount(t)
	client := newMCPContractClientForRoot(t, root)

	// The fixture's activity folder is empty, so a transport would delete it.
	for _, path := range []string{"GARMIN/Settings/Settings.fit", "GARMIN/Activity"} {
		for _, confirm := range []bool{false, true} {
			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: watchDeleteTool, Arguments: map[string]any{watchPathKey: path, confirmKey: confirm}})
			if err != nil || !result.IsError {
				t.Errorf("%s with confirm=%t was accepted: %+v, %v", path, confirm, result, err)
			}
		}

		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("%s was deleted: %v", path, err)
		}
	}
}
