package settings

import (
	"context"
	"fmt"
	"slices"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// maxPendingLines bounds the changes that are named: Garmin Connect sends whole groups
// of settings, most of which the watch has already.
const maxPendingLines = 10

// PendingChanges is what a settings-change file in GARMIN/NewFiles does to the watch.
type PendingChanges struct {
	Own   bool     // garminctl queued it
	Lines []string // one for each value that will differ, and how many there are beside them
}

// PendingChangesAction reads a settings-change file that waits for the unplug.
type PendingChangesAction struct {
	profile *fit.Profile
	store   *SnapshotStore
}

// Run compares the changes of file, which waits at path, with Settings.fit.
func (a PendingChangesAction) Run(ctx context.Context, sess *watchsession.Session, path string, file *fit.File) (*PendingChanges, error) {
	plans, err := a.store.plans()
	if err != nil {
		return nil, err
	}

	view, err := loadSettingsTask(ctx, sess, a.profile)
	if err != nil {
		return nil, err
	}

	out := &PendingChanges{Own: slices.ContainsFunc(plans, func(p AppliedPlan) bool { return p.Path == path })}
	same, unknown := 0, 0

	for _, m := range file.MessagesByNum(MesgSettingsChange) {
		rc := changeIn(m)

		f := viewField(view, rc)
		if f == nil || checkElement(f, rc.Change) != nil {
			unknown++
			continue
		}

		rc.Raw = signed(f.Base, rc.Raw)
		if sameRaw(previousRaw(view, rc), rc.Raw) {
			same++
			continue
		}

		out.Lines = append(out.Lines, a.line(view, rc, f))
	}

	if more := len(out.Lines) - maxPendingLines; more > 0 {
		out.Lines = append(out.Lines[:maxPendingLines], fmt.Sprintf("%d more get another value", more))
	}

	if unknown > 0 {
		out.Lines = append(out.Lines, fmt.Sprintf("%d cannot be compared with the settings on the watch", unknown))
	}

	if same > 0 {
		out.Lines = append(out.Lines, fmt.Sprintf("%d have the value already", same))
	}

	return out, nil
}

// signed returns the value of the slot for a field of base: a negative value travels
// as its two's complement.
func signed(base string, raw int64) int64 {
	if checkBaseRange(base, raw) != nil {
		return int64(int32(raw)) //nolint:gosec // the slot has 32 bits
	}

	return raw
}

// changeIn reads one message of a settings-change file, as buildChangeFile writes it.
func changeIn(m *fit.Message) ResolvedChange {
	number := func(field uint8) uint64 { n, _ := m.Value(field).(uint64); return n }

	rc := ResolvedChange{Index: int(number(1)), MesgNum: uint16(number(0)), FieldNum: uint8(number(2)), Raw: int64(number(4))} //nolint:gosec // the widths of the fields
	if element, ok := m.Value(3).(uint64); ok {
		rc.ArrayIndex = new(int(element)) //nolint:gosec // one byte
	}

	return rc
}

// line names the field as the settings list does, with its value now and then.
func (a PendingChangesAction) line(view *View, rc ResolvedChange, f *fit.NamedField) string {
	row := Row{MesgNum: rc.MesgNum, FieldNum: rc.FieldNum, Field: f.Name}
	view.Knowledge.annotate(&row)

	name := view.Knowledge.messageName(rc.MesgNum)
	if m := a.profile.Messages[rc.MesgNum]; m != nil {
		name = m.Name
	}

	if rc.Index > 0 {
		name += fmt.Sprintf("[%d]", rc.Index)
	}

	name += "." + row.Field
	if _, list := f.Raw.([]any); list {
		name += fmt.Sprintf("[%d]", *rc.ArrayIndex)
	}

	return fmt.Sprintf("%s: %v → %v", name, a.shown(view, rc, previousRaw(view, rc)), a.shown(view, rc, rc.Raw))
}

// shown is a raw value of the field of rc as the settings list shows it.
func (a PendingChangesAction) shown(view *View, rc ResolvedChange, raw any) any {
	if raw == nil {
		return "none"
	}

	if meaning := view.Knowledge.field(rc.MesgNum, rc.FieldNum).meaning(raw); meaning != "" {
		return meaning
	}

	if m := a.profile.Messages[rc.MesgNum]; m != nil && m.Fields[rc.FieldNum] != nil {
		return a.profile.Apply(m.Fields[rc.FieldNum], raw)
	}

	return raw
}
