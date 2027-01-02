package apps

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

// The list of apps is the file that a wrong write would hurt most. What is read is written
// with the same apps, and writing it again changes nothing.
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

		apps, err := parseAppsConfig(data)
		if err != nil {
			return
		}

		keep := func(_ App, fields []pbField) ([]pbField, error) { return fields, nil }

		written, err := rewriteApps(data, keep)
		if err != nil {
			t.Fatalf("a list that was read cannot be written: %v", err)
		}

		if got, err := parseAppsConfig(written); err != nil || !reflect.DeepEqual(got, apps) {
			t.Fatalf("written %+v, want %+v (%v)", got, apps, err)
		}

		if again, err := rewriteApps(written, keep); err != nil || !bytes.Equal(again, written) {
			t.Fatalf("another round wrote %x, want %x (%v)", again, written, err)
		}
	})
}
