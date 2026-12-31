package settings

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func loadSettingsTask(ctx context.Context, sess *watchsession.Session, profile *fit.Profile) (*View, error) {
	b, err := sess.ReadThrough(ctx, PathSettings, true)
	if err != nil {
		return nil, err
	}

	f, err := fit.Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", PathSettings, err)
	}

	return &View{Path: PathSettings, Messages: profile.Describe(f), Knowledge: DefaultKnowledge()}, nil
}

var errDataScreens = refusal.Invalidf("data screens belong to an activity profile; change them on the watch or in Garmin Connect")

// Resolve maps a change onto message and field numbers using the profile
// and, when available, the current settings for the previous value.
func Resolve(profile *fit.Profile, c Change, view *View) (ResolvedChange, error) {
	rc := ResolvedChange{Change: c}
	if err := validateChangeIndices(c); err != nil {
		return rc, err
	}

	known := names{profile, defaultKnowledge()}

	var err error
	if rc.MesgNum, err = known.message(c.Mesg); err != nil {
		return rc, err
	}

	if rc.MesgNum == mesgDataScreen {
		return rc, errDataScreens
	}

	if rc.FieldNum, err = known.field(rc.MesgNum, c.Field); err != nil {
		return rc, err
	}

	var fp *fit.FieldProfile
	if mp := profile.Messages[rc.MesgNum]; mp != nil {
		fp = mp.Fields[rc.FieldNum]
	}

	if err := checkElement(viewField(view, rc), c); err != nil {
		return rc, err
	}

	value := c.Value
	if number, ok := known.notes.field(rc.MesgNum, rc.FieldNum).number(fmt.Sprint(value)); ok {
		value = number
	}

	if rc.Raw, err = rawValue(profile, fp, targetBase(view, rc, fp), value); err != nil {
		return rc, fmt.Errorf("field %s.%s: %w", c.Mesg, c.Field, err)
	}

	if view != nil {
		rc.Previous = previousValue(view, rc)
		rc.AlreadySet = sameRaw(previousRaw(view, rc), rc.Raw)
	}

	return rc, nil
}

// checkElement refuses a change that names no value of the field: a list without the
// index of one, and an index behind the last value.
func checkElement(f *fit.NamedField, c Change) error {
	if f == nil {
		return nil // the watch has no such field yet
	}

	values := 1
	list, isList := f.Raw.([]any)

	if isList {
		values = len(list)
	}

	switch {
	case isList && c.ArrayIndex == nil:
		return fmt.Errorf("%s.%s holds a list of %d values; give the index of the one to change, 0 to %d", c.Mesg, c.Field, values, values-1)
	case c.ArrayIndex != nil && *c.ArrayIndex >= values:
		return fmt.Errorf("%s.%s has no index %d; the last one is %d", c.Mesg, c.Field, *c.ArrayIndex, values-1)
	}

	return nil
}

// targetBase returns the base type name of the field the change targets:
// the definition in the current settings when the field is there, otherwise
// the profile's, otherwise "".
func targetBase(view *View, rc ResolvedChange, fp *fit.FieldProfile) string {
	if f := viewField(view, rc); f != nil {
		return f.Base
	}

	if fp != nil {
		return fp.BaseType
	}

	return ""
}

// checkBaseRange refuses an integer outside the range of an integer base
// type; float, string and unknown base types are not checked here.
func checkBaseRange(base string, raw int64) error {
	bt, ok := fit.BaseTypeByName(base)
	if !ok {
		return nil
	}

	if bt == fit.BaseFloat32 || bt == fit.BaseFloat64 || bt == fit.BaseString {
		return nil
	}

	return bt.CheckInteger(raw)
}

// rawValue turns the value of a change into the unscaled integer the change file
// carries in its 32-bit value slot.
func rawValue(profile *fit.Profile, fp *fit.FieldProfile, base string, value any) (int64, error) {
	if base == "string" {
		return 0, errors.New("string values cannot be sent as a settings change")
	}

	v, err := profile.ParseValue(fp, value)
	if err != nil {
		return 0, err
	}

	raw, err := toInt64(v)
	if err != nil {
		return 0, err
	}

	if raw < math.MinInt32 || raw > math.MaxUint32 {
		return 0, fmt.Errorf("value %d does not fit the 32-bit slot of a settings change", raw)
	}

	return raw, checkBaseRange(base, raw)
}

// viewField returns the field the change targets in the settings view.
func viewField(view *View, rc ResolvedChange) *fit.NamedField {
	if view == nil {
		return nil
	}

	m, ok := view.Message(strconv.Itoa(int(rc.MesgNum)), rc.Index)
	if !ok {
		return nil
	}

	f, ok := m.FieldByName(strconv.Itoa(int(rc.FieldNum)))
	if !ok {
		return nil
	}

	return f
}

// previousValue reads the field's current value from the settings view.
func previousValue(view *View, rc ResolvedChange) any {
	f := viewField(view, rc)
	if f == nil {
		return nil
	}

	if arr, isArr := f.Raw.([]any); isArr && rc.ArrayIndex != nil && *rc.ArrayIndex < len(arr) {
		return arr[*rc.ArrayIndex]
	}

	return f.Value
}

// previousRaw reads the field's current unscaled value from the settings
// view: the array element for an array change, otherwise the field's raw value.
func previousRaw(view *View, rc ResolvedChange) any {
	f := viewField(view, rc)
	if f == nil {
		return nil
	}

	if arr, isArr := f.Raw.([]any); isArr {
		if rc.ArrayIndex == nil || *rc.ArrayIndex >= len(arr) {
			return nil
		}

		return arr[*rc.ArrayIndex]
	}

	return f.Raw
}

// sameRaw reports whether a decoded raw value is the integer a change sends.
// Invalid (nil), string, float and array values never match.
func sameRaw(prev any, raw int64) bool {
	switch prev.(type) {
	case int64, uint64:
		n, err := toInt64(prev)
		return err == nil && n == raw
	}

	return false
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case int64:
		return x, nil
	case int:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case uint64:
		if x > math.MaxInt64 {
			return 0, fmt.Errorf("value %d is too large", x)
		}

		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case bool:
		if x {
			return 1, nil
		}

		return 0, nil
	case float64:
		if x != math.Trunc(x) || x < -0x1p63 || x >= 0x1p63 {
			return 0, fmt.Errorf("finite int64 value expected, got %v", x)
		}

		return int64(x), nil
	}

	return 0, fmt.Errorf("integer expected, got %T", v)
}

func validateChangeIndices(c Change) error {
	if c.Index < 0 || c.Index > math.MaxUint16 {
		return refusal.Invalidf("message index %d does not fit the settings-change slot", c.Index)
	}

	if c.ArrayIndex != nil && (*c.ArrayIndex < 0 || *c.ArrayIndex > math.MaxUint8) {
		return refusal.Invalidf("array index %d does not fit the settings-change slot", *c.ArrayIndex)
	}

	return nil
}

// ParseChangeSpec parses "mesg.field=value", "mesg[idx].field=value" or
// "mesg.field[arr]=value" as used on the command line.
func ParseChangeSpec(spec string) (Change, error) {
	left, value, ok := strings.Cut(spec, "=")
	if !ok {
		return Change{}, refusal.Invalidf("expected mesg.field=value, got %q", spec)
	}

	mesg, field, ok := strings.Cut(left, ".")
	if !ok {
		return Change{}, refusal.Invalidf("expected mesg.field, got %q", left)
	}

	c := Change{Mesg: mesg, Field: field, Value: value}
	if i := strings.Index(c.Mesg, "["); i >= 0 && strings.HasSuffix(c.Mesg, "]") {
		n, err := strconv.Atoi(c.Mesg[i+1 : len(c.Mesg)-1])
		if err != nil {
			return Change{}, refusal.Invalidf("bad message index in %q", left)
		}

		c.Index = n
		c.Mesg = c.Mesg[:i]
	}

	if i := strings.Index(c.Field, "["); i >= 0 && strings.HasSuffix(c.Field, "]") {
		n, err := strconv.Atoi(c.Field[i+1 : len(c.Field)-1])
		if err != nil {
			return Change{}, refusal.Invalidf("bad array index in %q", left)
		}

		c.ArrayIndex = &n
		c.Field = c.Field[:i]
	}

	if err := validateChangeIndices(c); err != nil {
		return Change{}, err
	}

	return c, nil
}

func enumOptions(p *fit.Profile, typeName string) []string {
	vals, ok := p.Types[typeName]
	if !ok || len(vals) == 0 || len(vals) > 64 {
		return nil
	}

	type kv struct {
		v int64
		n string
	}

	var list []kv
	for v, n := range vals {
		list = append(list, kv{v, n})
	}

	sort.Slice(list, func(i, j int) bool { return list[i].v < list[j].v })

	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.n
	}

	return out
}
