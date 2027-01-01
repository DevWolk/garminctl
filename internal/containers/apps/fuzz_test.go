package apps

import (
	"bytes"
	"os"
	"testing"
)

// The list of apps is the file that a wrong write would hurt most: what is read is
// written back byte for byte, or refused.
func FuzzParseAppsConfig(f *testing.F) {
	data, err := os.ReadFile(registryFixturePath)
	if err != nil {
		f.Fatal(err)
	}

	f.Add(data)

	f.Fuzz(func(t *testing.T, data []byte) {
		if _, err := parseQueue(data); err == nil {
			_, _ = parseRequestLayout(data)
		}

		if _, err := parseAppsConfig(data); err != nil {
			return
		}

		same, err := rewriteApps(data, func(_ App, fields []pbField) ([]pbField, error) { return fields, nil })
		if err == nil && !bytes.Equal(same, data) {
			t.Fatalf("an unchanged list was written as %x, want %x", same, data)
		}
	})
}
