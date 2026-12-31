package ciqstore

import (
	"bytes"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func schemaCacheTest(t *testing.T) (client *Client, logs *bytes.Buffer, calls *int) {
	t.Helper()

	page, err := os.ReadFile(settingsPageFixture)
	if err != nil {
		t.Fatal(err)
	}

	calls = new(int)
	client = New(storeTransport(func(req *http.Request) (*http.Response, error) {
		*calls++
		return storeResponse(req, http.StatusOK, string(page)), nil
	}), filepath.Join(t.TempDir(), "forms"))

	logs = new(bytes.Buffer)
	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return client, logs, calls
}

func TestSchemaCacheFailureWarnsAndRetainsFetchedSettings(t *testing.T) { //nolint:paralleltest // replaces the logger of the process
	c, logs, calls := schemaCacheTest(t)

	if err := os.WriteFile(c.forms, []byte("blocked directory"), 0o600); err != nil {
		t.Fatal(err)
	}

	schema, err := c.Load(t.Context(), testAppID, 12, testPartNumber)
	if err != nil || schema == nil || len(schema.Settings) != 17 {
		t.Fatalf("valid fetched schema discarded: %v, %v", schema, err)
	}

	if *calls != 1 || !strings.Contains(logs.String(), "settings schema cache write failed") || !strings.Contains(logs.String(), "error=") {
		t.Fatalf("cache failure was silent: calls=%d log=%s", *calls, logs)
	}

	if _, ok := schema.Get("left_bar"); !ok {
		t.Fatal("fetched schema lost its index")
	}

	if _, err := c.Load(t.Context(), testAppID, 12, testPartNumber); err != nil {
		t.Fatal(err)
	}

	if *calls != 2 {
		t.Fatal("failed persistence was treated as a cache hit")
	}
}

func TestSchemaCacheSuccessLoadsWithoutAnotherRequest(t *testing.T) { //nolint:paralleltest // replaces the logger of the process
	c, logs, calls := schemaCacheTest(t)

	first, err := c.Load(t.Context(), testAppID, 12, testPartNumber)
	if err != nil {
		t.Fatal(err)
	}

	second, err := c.Load(t.Context(), testAppID, 12, testPartNumber)
	if err != nil {
		t.Fatal(err)
	}

	if *calls != 1 || logs.Len() != 0 || len(second.Settings) != len(first.Settings) || second.AppID != first.AppID {
		t.Fatalf("successful cache did not round trip: calls=%d, log=%s", *calls, logs)
	}

	if _, ok := second.Get("left_bar"); !ok {
		t.Fatal("cached schema lost its index")
	}

	entries, err := os.ReadDir(c.forms)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache temporary files leaked: %v, %v", entries, err)
	}

	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("cache mode=%v", info.Mode())
	}
}
