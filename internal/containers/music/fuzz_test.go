package music

import (
	"testing"
	"unicode/utf8"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// The tags of a file of the user name its folder and go into an answer.
func FuzzReadTags(f *testing.F) {
	f.Add(testdump.MusicPayload())
	f.Add([]byte("ID3\x03\x00\x00\x00\x00\x00\x11TPE1\x00\x00\x00\x07\x00\x00\x01\xff\xfe\x1f\x04\x35\x04"))

	f.Fuzz(func(t *testing.T, data []byte) {
		if tags := readTags(data); !utf8.ValidString(tags.Artist + tags.Album + tags.Title) {
			t.Fatalf("tags = %q", tags)
		}
	})
}
