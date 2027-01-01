package ciqstore

import (
	"encoding/json"
	"os"
	"testing"
)

// The page belongs to Garmin and can change any day.
func FuzzParse(f *testing.F) {
	page, err := os.ReadFile("testdata/settings-page.html")
	if err != nil {
		f.Fatal(err)
	}

	f.Add(page)

	f.Fuzz(func(t *testing.T, page []byte) {
		schema, err := parse(page)
		if err != nil {
			return
		}

		if _, err := json.Marshal(schema); err != nil {
			t.Fatalf("the form cannot be kept: %v", err)
		}
	})
}
