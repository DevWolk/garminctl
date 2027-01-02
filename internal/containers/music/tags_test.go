package music

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"
)

const (
	titleFrame  = "TIT2"
	artistFrame = "TPE1"
)

// id3v2 is a tag of version 2.3 with these frames, each an ID and the bytes of its text.
func id3v2(frames ...[2]string) []byte { return id3(3, "", frames...) }

// syncsafeBytes is a number in bytes of seven bits.
func syncsafeBytes(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

// id3 is a tag of version 2.3 or 2.4, which write the size of a frame in different ways.
func id3(version byte, extendedHeader string, frames ...[2]string) []byte {
	body, flags := []byte(extendedHeader), byte(0)
	if extendedHeader != "" {
		flags = 0x40
	}

	for _, f := range frames {
		size := binary.BigEndian.AppendUint32(nil, uint32(len(f[1])))
		if version == 4 {
			size = syncsafeBytes(len(f[1]))
		}

		body = append(body, f[0]...)
		body = append(body, size...)
		body = append(body, 0, 0)
		body = append(body, f[1]...)
	}

	return slices.Concat([]byte{'I', 'D', '3', version, 0, flags}, syncsafeBytes(len(body)), body)
}

// id3v1 is a tag at the end of a file; each field has 30 bytes.
func id3v1(title, artist, album string) []byte {
	tag := make([]byte, 128)
	copy(tag, "TAG")
	copy(tag[3:33], title)
	copy(tag[33:63], artist)
	copy(tag[63:93], album)

	return tag
}

func TestReadTags(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		data []byte
		want Tags
	}{
		"ISO 8859-1":              {id3v2([2]string{titleFrame, "\x00Caf\xe9"}, [2]string{artistFrame, "\x00Artist/Name"}, [2]string{"TALB", "\x00Album"}), Tags{"Café", "Artist/Name", "Album"}},
		"UTF-16, low byte first":  {id3v2([2]string{artistFrame, "\x01\xff\xfe\x1f\x04\x35\x04\x00\x00"}), Tags{Artist: "Пе"}},
		"UTF-16, high byte first": {id3v2([2]string{artistFrame, "\x01\xfe\xff\x04\x1f\x04\x35"}), Tags{Artist: "Пе"}},
		"UTF-16 without a mark":   {id3v2([2]string{artistFrame, "\x02\x04\x1f\x04\x35"}), Tags{Artist: "Пе"}},
		"UTF-8":                   {id3v2([2]string{artistFrame, "\x03Пе"}), Tags{Artist: "Пе"}},
		"not the UTF-8 it says":   {id3v2([2]string{artistFrame, "\x03Caf\xe9"}), Tags{Artist: "Café"}},
		"at the end, ISO 8859-1":  {id3v1("Caf\xe9 ", "Artist", "Album"), Tags{"Café", "Artist", "Album"}},
		"at the end, UTF-8":       {id3v1("Пе", "Artist", ""), Tags{Title: "Пе", Artist: "Artist"}},
		"at the end, a UTF-8 text that is cut inside a letter":   {id3v1("Song", "Океан Ельзи на лінії вогню", ""), Tags{Title: "Song", Artist: "Океан Ельзи на л"}},
		"at the end, an ISO 8859-1 text with a last accent":      {id3v1("Song", "The artists of the small caf\xe9", ""), Tags{Title: "Song", Artist: "The artists of the small café"}},
		"version 2.4, a text longer than seven bits of size say": {id3(4, "", [2]string{titleFrame, "\x03" + strings.Repeat("a", 200)}, [2]string{artistFrame, "\x03Пе"}), Tags{Title: strings.Repeat("a", 200), Artist: "Пе"}},
		"version 2.4 with an extended header":                    {id3(4, "\x00\x00\x00\x06\x01\x00", [2]string{artistFrame, "\x03Пе"}), Tags{Artist: "Пе"}},
		"version 2.3 with an extended header":                    {id3(3, "\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00", [2]string{artistFrame, "\x00Name"}), Tags{Artist: "Name"}},
		"the end fills what lacks":                               {append(id3v2([2]string{titleFrame, "\x00Song"}), id3v1("Other", "Artist", "Album")...), Tags{"Song", "Artist", "Album"}},
		"a text without its length":                              {id3v2([2]string{titleFrame, ""}), Tags{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := readTags(tt.data); got != tt.want {
				t.Errorf("%q, want %q", got, tt.want)
			}
		})
	}
}

func TestANameHasNoSeparators(t *testing.T) {
	t.Parallel()

	if got := safeName("Artist/Name", "x"); got != "Artist Name" {
		t.Fatalf("safeName: %q", got)
	}
}
