package settings

import (
	"math"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// names finds messages and fields by what reading calls them: the FIT name, the
// name in device_settings.json, or mesgN and fieldN. The number alone works too.
type names struct {
	profile *fit.Profile
	notes   *Knowledge
}

func (n names) message(ref string) (uint16, error) {
	if num, err := strconv.Atoi(strings.TrimPrefix(ref, "mesg")); err == nil {
		if num < 0 || num > math.MaxUint16 {
			return 0, refusal.Invalidf("message number %d is out of range", num)
		}

		return uint16(num), nil
	}

	if m, ok := n.profile.MessageByName(ref); ok {
		return m.Num, nil
	}

	for key, note := range n.notes.Messages {
		if note.Name == ref {
			num, err := strconv.ParseUint(key, 10, 16)
			return uint16(num), err
		}
	}

	return 0, refusal.Invalidf("unknown message %q", ref)
}

func (n names) field(mesg uint16, ref string) (uint8, error) {
	if num, err := strconv.Atoi(strings.TrimPrefix(ref, "field")); err == nil {
		if num < 0 || num > math.MaxUint8 {
			return 0, refusal.Invalidf("field number %d is out of range", num)
		}

		return uint8(num), nil
	}

	if m := n.profile.Messages[mesg]; m != nil {
		if f, ok := m.FieldByName(ref); ok {
			return f.Num, nil
		}
	}

	for num := range math.MaxUint8 + 1 {
		if name := n.notes.field(mesg, uint8(num)).Name; name != "" && name == ref {
			return uint8(num), nil
		}
	}

	return 0, refusal.Invalidf("message %d has no field %q", mesg, ref)
}
