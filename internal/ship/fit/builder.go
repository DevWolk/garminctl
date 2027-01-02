package fit

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"
)

// Epoch is 1989-12-31T00:00:00Z, the origin of FIT timestamps.
var Epoch = time.Date(1989, 12, 31, 0, 0, 0, 0, time.UTC)

// Timestamp converts t to a FIT timestamp. Times outside the uint32 range
// of the format (1989-12-31 to 2126-02-07) are clamped to its ends.
func Timestamp(t time.Time) uint32 {
	secs := t.Unix() - Epoch.Unix()
	secs = max(0, min(secs, math.MaxUint32))

	return uint32(secs)
}

// TimestampTime converts a FIT timestamp to time.Time.
func TimestampTime(ts uint32) time.Time {
	return Epoch.Add(time.Duration(ts) * time.Second)
}

// MaxString is the longest text a FIT string field holds: 255 bytes with the
// closing NUL.
const MaxString = 254

// CutString cuts s to at most maxBytes bytes on a character boundary.
func CutString(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}

	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return s[:cut]
}

// Builder constructs a FIT file using local message slot 0 and emits a
// definition record whenever the layout changes.
type Builder struct {
	file      *File
	bigEndian bool
	lastSig   string
	lastDef   *Definition
}

// NewBuilder starts a file of a profile version, ProfileVersion for one of garminctl, whose
// numbers have the byte order bigEndian says.
func NewBuilder(profileVersion uint16, bigEndian bool) *Builder {
	return &Builder{
		file:      &File{ProtocolVersion: 0x10, ProfileVersion: profileVersion},
		bigEndian: bigEndian,
	}
}

// Write appends a data record. values maps field numbers to values; fields
// absent from values are written as invalid.
func (b *Builder) Write(globalNum uint16, fields []FieldDef, values map[uint8]any) error {
	if len(fields) > math.MaxUint8 {
		return fmt.Errorf("message %d: %d fields, a definition holds at most %d", globalNum, len(fields), math.MaxUint8)
	}

	sig := fmt.Sprintf("%d:%v", globalNum, fields)

	def := b.lastDef
	if def == nil || sig != b.lastSig {
		def = &Definition{LocalNum: 0, BigEndian: b.bigEndian, GlobalNum: globalNum, Fields: fields}
		b.lastSig = sig
		b.lastDef = def
		b.file.Records = append(b.file.Records, Record{Kind: RecDefinition, Def: def})
	}

	m := &Message{Def: def}
	for _, fd := range fields {
		f := Field{Def: fd, Raw: make([]byte, fd.Size)}

		if fd.BaseType != BaseString {
			inv := fd.BaseType.invalidBytes(b.bigEndian)
			for i := 0; i+len(inv) <= len(f.Raw); i += len(inv) {
				copy(f.Raw[i:], inv)
			}
		}

		if err := f.SetValue(values[fd.Num], b.bigEndian); err != nil {
			return fmt.Errorf("message %d: %w", globalNum, err)
		}

		m.Fields = append(m.Fields, f)
	}

	b.file.Records = append(b.file.Records, Record{Kind: RecData, Msg: m})

	return nil
}

// Bytes encodes the file built so far.
func (b *Builder) Bytes() []byte { return b.file.Encode() }
