package music

import (
	"encoding/binary"
	"slices"
	"testing"
)

const artistFrame = "TPE1"

// id3v2 is a tag with these frames, each an ID and the bytes of its text.
func id3v2(frames ...[2]string) []byte {
	var body []byte

	for _, f := range frames {
		body = append(body, f[0]...)
		body = binary.BigEndian.AppendUint32(body, uint32(len(f[1])))
		body = append(body, 0, 0)
		body = append(body, f[1]...)
	}

	size := len(body)

	return slices.Concat([]byte{'I', 'D', '3', 3, 0, 0, byte(size >> 21 & 0x7f), byte(size >> 14 & 0x7f), byte(size >> 7 & 0x7f), byte(size & 0x7f)}, body)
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
		"ISO 8859-1":                {id3v2([2]string{"TIT2", "\x00Caf\xe9"}, [2]string{artistFrame, "\x00Artist/Name"}, [2]string{"TALB", "\x00Album"}), Tags{"Café", "Artist/Name", "Album"}},
		"UTF-16, low byte first":    {id3v2([2]string{artistFrame, "\x01\xff\xfe\x1f\x04\x35\x04\x00\x00"}), Tags{Artist: "Пе"}},
		"UTF-16, high byte first":   {id3v2([2]string{artistFrame, "\x01\xfe\xff\x04\x1f\x04\x35"}), Tags{Artist: "Пе"}},
		"UTF-16 without a mark":     {id3v2([2]string{artistFrame, "\x02\x04\x1f\x04\x35"}), Tags{Artist: "Пе"}},
		"UTF-8":                     {id3v2([2]string{artistFrame, "\x03Пе"}), Tags{Artist: "Пе"}},
		"not the UTF-8 it says":     {id3v2([2]string{artistFrame, "\x03Caf\xe9"}), Tags{Artist: "Café"}},
		"at the end, ISO 8859-1":    {id3v1("Caf\xe9 ", "Artist", "Album"), Tags{"Café", "Artist", "Album"}},
		"at the end, UTF-8":         {id3v1("Пе", "Artist", ""), Tags{Title: "Пе", Artist: "Artist"}},
		"the end fills what lacks":  {append(id3v2([2]string{"TIT2", "\x00Song"}), id3v1("Other", "Artist", "Album")...), Tags{"Song", "Artist", "Album"}},
		"a text without its length": {id3v2([2]string{"TIT2", ""}), Tags{}},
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
