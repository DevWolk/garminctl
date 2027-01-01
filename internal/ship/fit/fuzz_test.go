package fit

import (
	"bytes"
	"encoding/json"
	"testing"
)

// What a watch or a person hands over may be damaged in any way. A file that is read
// keeps its bytes when it is written again, and it can be shown.
func FuzzDecode(f *testing.F) {
	addFiles(f, "testdata/*")

	profile := MustProfile()

	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Decode(data)
		if err != nil {
			return
		}

		written := file.Encode()

		again, err := Decode(written)
		if err != nil || !bytes.Equal(again.Encode(), written) {
			t.Fatalf("the written file differs after another round: %v", err)
		}

		if _, err := json.Marshal(profile.Describe(file)); err != nil {
			t.Fatalf("the file cannot be shown: %v", err)
		}
	})
}
