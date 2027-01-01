package settings

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// maxPendingLines bounds the changes that are named: Garmin Connect sends whole groups
// of settings, most of which the watch has already.
const maxPendingLines = 10

// Garmin Connect names an alarm by the time it was created, which the watch keeps in the
// field "created" of the alarm, and leaves out the index.
const (
	mesgAlarm          = 222
	alarmCreated       = "5"
	changeAlarmCreated = 11
)

// PendingChangesAction compares the settings-change files that wait for the unplug with
// the watch.
type PendingChangesAction struct {
	profile *fit.Profile
	store   *SnapshotStore
}

// Run reads what the files are compared with: Settings.fit and garminctl's record of its
// own changes.
func (a PendingChangesAction) Run(ctx context.Context, sess *watchsession.Session) (*PendingChanges, error) {
	plans, err := a.store.Plans()
	if err != nil {
		return nil, fmt.Errorf("garminctl's record of its changes: %w", err)
	}

	view, err := loadSettingsTask(ctx, sess, a.profile)
	if err != nil {
		return nil, err
	}

	return &PendingChanges{profile: a.profile, plans: plans, view: view, queued: map[place]any{}}, nil
}

// PendingChanges takes the waiting files one after another.
type PendingChanges struct {
	profile *fit.Profile
	plans   []AppliedPlan
	view    *View
	queued  map[place]any // what the files before leave there
}

// place is where a change goes. A field that is no list has the element 0.
type place struct {
	mesg    uint16
	index   int
	field   uint8
	element int
}

// File says what the file at path does to the watch after the files before it, and
// whether garminctl queued it: a line for each of the first ten values that will differ,
// and how many there are of the rest.
func (p *PendingChanges) File(path string, file *fit.File) (lines []string, own bool) {
	own = slices.ContainsFunc(p.plans, func(plan AppliedPlan) bool { return plan.Path == path })
	same, unknown, other := 0, 0, 0

	for _, m := range file.Messages() {
		switch m.Def.GlobalNum {
		case 0, 49: // file_id and file_creator
			continue
		case MesgSettingsChange:
		default:
			other++
			continue
		}

		line, compared := p.change(m, own)

		switch {
		case !compared:
			unknown++
		case line == "":
			same++
		default:
			lines = append(lines, line)
		}
	}

	if more := len(lines) - maxPendingLines; more > 0 {
		lines = append(lines[:maxPendingLines], fmt.Sprintf("%d more get another value", more))
	}

	if unknown > 0 {
		lines = append(lines, fmt.Sprintf("%d cannot be compared with the settings on the watch", unknown))
	}

	if same > 0 {
		lines = append(lines, fmt.Sprintf("%d have the value already", same))
	}

	if other > 0 {
		lines = append(lines, fmt.Sprintf("%d of another kind, which garminctl does not read", other))
	}

	return lines, own
}

// change names the field as the settings list does, with its value before and after the
// change; the line is empty when they are the same. A field the watch does not have yet
// is compared only in garminctl's own files: Garmin Connect sends many of them.
func (p *PendingChanges) change(m *fit.Message, own bool) (line string, compared bool) {
	rc, bits := p.read(m)

	f := viewField(p.view, rc)
	if f == nil && !own || checkElement(f, rc.Change) != nil {
		return "", false
	}

	after, ok := slotValue(targetBase(p.view, rc, p.field(rc)), bits)
	if !ok {
		return "", false
	}

	at := place{mesg: rc.MesgNum, index: rc.Index, field: rc.FieldNum}
	if rc.ArrayIndex != nil {
		at.element = *rc.ArrayIndex
	}

	before, queued := p.queued[at]
	if !queued {
		before = previousRaw(p.view, rc)
	}

	p.queued[at] = after

	if before == after {
		return "", true
	}

	return fmt.Sprintf("%s: %v → %v", p.name(at, f), p.shown(rc, before), p.shown(rc, after)), true
}

// read returns where one change goes, and the 32 bits of its value.
func (p *PendingChanges) read(m *fit.Message) (ResolvedChange, uint32) {
	number := func(field uint8) uint64 { n, _ := m.Value(field).(uint64); return n }

	rc := ResolvedChange{Index: int(number(1)), MesgNum: uint16(number(0)), FieldNum: uint8(number(2))} //nolint:gosec // the widths of the fields
	if element, ok := m.Value(3).(uint64); ok {
		rc.ArrayIndex = new(int(element)) //nolint:gosec // one byte
	}

	if created := m.Value(changeAlarmCreated); created != nil {
		rc.Index = p.alarm(created)
	}

	bits := ^uint32(0) // the bits of -1 are those of "no value"
	if value, ok := m.Value(4).(uint64); ok {
		bits = uint32(value) //nolint:gosec // the width of the field
	}

	return rc, bits
}

// alarm returns the index of the alarm created at this time, -1 when the watch has none.
func (p *PendingChanges) alarm(created any) int {
	for _, m := range p.view.Messages {
		if f, ok := m.FieldByName(alarmCreated); ok && m.Num == mesgAlarm && f.Raw == created {
			return m.Index
		}
	}

	return -1
}

// slotValue reads the bits of a change as a field of base holds them; nil is its "no
// value". Nobody knows the base of a field that the profile and the watch do not have. The
// slot is not made for strings, fractions and wider numbers.
func slotValue(base string, bits uint32) (value any, ok bool) {
	if base == "" {
		return uint64(bits), true
	}

	bt, known := fit.BaseTypeByName(base)

	size := bt.Size()
	if !known || bt == fit.BaseString || bt == fit.BaseFloat32 || size > 4 {
		return nil, false
	}

	f := fit.Field{Def: fit.FieldDef{BaseType: bt}, Raw: binary.BigEndian.AppendUint32(nil, bits)[4-size:]}

	return f.Value(true), true
}

// field is nil when the profile does not have it.
func (p *PendingChanges) field(rc ResolvedChange) *fit.FieldProfile {
	if m := p.profile.Messages[rc.MesgNum]; m != nil {
		return m.Fields[rc.FieldNum]
	}

	return nil
}

// name is that of the settings list; f is nil when the watch does not have the field yet.
func (p *PendingChanges) name(at place, f *fit.NamedField) string {
	row := Row{MesgNum: at.mesg, FieldNum: at.field}
	name := p.view.Knowledge.messageName(at.mesg)

	if m := p.profile.Messages[at.mesg]; m != nil {
		name = m.Name
		if field := m.Fields[at.field]; field != nil {
			row.Field = field.Name
		}
	}

	p.view.Knowledge.annotate(&row)

	if at.index > 0 {
		name += fmt.Sprintf("[%d]", at.index)
	}

	name += "." + row.Field

	if f != nil {
		if _, list := f.Raw.([]any); list {
			name += fmt.Sprintf("[%d]", at.element)
		}
	}

	return name
}

// shown is a raw value of the field of rc as the settings list shows it.
func (p *PendingChanges) shown(rc ResolvedChange, raw any) any {
	if raw == nil {
		return "none"
	}

	if meaning := p.view.Knowledge.field(rc.MesgNum, rc.FieldNum).meaning(raw); meaning != "" {
		return meaning
	}

	if f := p.field(rc); f != nil {
		return p.profile.Apply(f, raw)
	}

	return raw
}
