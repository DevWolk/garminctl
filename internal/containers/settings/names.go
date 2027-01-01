package settings

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// names finds messages and fields by what reading calls them: the FIT name, the
// name in device_settings.json, or mesgN and fieldN. The number alone works too. It also
// says what reading calls a number, and shows a value as reading does.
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

// of is what reading calls a message and one of its fields.
func (n names) of(mesg uint16, field uint8) (message, name string) {
	message = n.notes.messageName(mesg)
	if m := n.profile.Messages[mesg]; m != nil {
		message = m.Name
	}

	if f := n.documented(mesg, field); f != nil {
		return message, f.Name
	}

	return message, cmp.Or(n.notes.field(mesg, field).Name, "field"+strconv.Itoa(int(field)))
}

// shown is the raw value of a field by its meaning, as true or false, or with its scale.
// nil stays nil: the field has no value.
func (n names) shown(mesg uint16, field uint8, raw any) any {
	if raw == nil {
		return nil
	}

	if meaning := n.notes.field(mesg, field).meaning(raw); meaning != "" {
		return meaning
	}

	f := n.documented(mesg, field)
	if f == nil {
		return raw
	}

	if on, err := toInt64(raw); err == nil && f.Type == "bool" {
		return on != 0
	}

	return n.profile.Apply(f, raw)
}

// documented is nil when the FIT profile does not have the field.
func (n names) documented(mesg uint16, field uint8) *fit.FieldProfile {
	if m := n.profile.Messages[mesg]; m != nil {
		return m.Fields[field]
	}

	return nil
}
