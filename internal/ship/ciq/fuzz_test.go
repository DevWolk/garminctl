package ciq

import (
	"bytes"
	"testing"
)

// A damaged settings file is refused, and one that is read can be written again.
func FuzzDecode(f *testing.F) {
	addFiles(f, "testdata/*.SET")

	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := Decode(data)
		if err != nil {
			return
		}

		written, err := Encode(value)
		if err != nil {
			t.Fatalf("what was read cannot be written: %v", err)
		}

		again, err := Decode(written)
		if err != nil {
			t.Fatalf("what was written cannot be read: %v", err)
		}

		if twice, err := Encode(again); err != nil || !bytes.Equal(twice, written) {
			t.Fatalf("the written file differs after another round: %v", err)
		}
	})
}
