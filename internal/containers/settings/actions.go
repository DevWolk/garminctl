// Package settings reads, describes and queues watch settings changes.
package settings

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Actions are the operations of the settings feature, ready to call.
type Actions struct {
	Read    ReadAction
	Screens ScreensAction
	Schema  SchemaAction
	Apply   ApplyAction
	Verify  VerifyAction
	Pending PendingChangesAction

	Snapshot      SnapshotAction
	ListSnapshots ListSnapshotsAction
	Diff          DiffAction
}

// New builds the actions. The profile names FIT fields; store keeps snapshots
// and the applied plans Verify checks. Diff borrows watch when it compares with it.
func New(profile *fit.Profile, store *SnapshotStore, watch *watchsession.Manager) Actions {
	return Actions{
		Read:    ReadAction{profile},
		Screens: ScreensAction{profile},
		Schema:  SchemaAction{profile},
		Apply:   ApplyAction{profile: profile, plans: store},
		Verify:  VerifyAction{profile: profile, store: store},
		Pending: PendingChangesAction{profile: profile, store: store},

		Snapshot:      SnapshotAction{store},
		ListSnapshots: ListSnapshotsAction{store},
		Diff:          DiffAction{profile: profile, store: store, watch: watch},
	}
}

// ReadAction reads the watch settings, all or those that match a query.
type ReadAction struct{ profile *fit.Profile }

// Run reads the cached FIT bytes and returns the rows whose names, value, units,
// note or options contain query. Without a query it returns every row, and leaves
// out those without a name or a value unless hidden asks for them. A message, named
// or numbered as Resolve takes it, limits the rows to its own.
func (a ReadAction) Run(ctx context.Context, sess *watchsession.Session, message, query string, hidden bool) ([]Row, error) {
	view, err := loadSettingsTask(ctx, sess, a.profile)
	if err != nil {
		return nil, err
	}

	rows := findRows(view.Rows(), query)

	if message != "" {
		num, err := names{a.profile, view.Knowledge}.message(message)
		if err != nil {
			return nil, err
		}

		rows = slices.DeleteFunc(rows, func(r Row) bool { return r.MesgNum != num })
	}

	if query == "" && !hidden {
		rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Hidden })
	}

	return rows, nil
}

// ApplyAction resolves edits and queues one new FIT file per invocation.
type ApplyAction struct {
	profile *fit.Profile
	plans   *SnapshotStore
}

// SchemaAction describes one message through the supplied FIT profile.
type SchemaAction struct{ profile *fit.Profile }

// Run writes a settings-change file to GARMIN/NewFiles and records the plan for
// VerifyAction to check after the watch applies it.
func (a ApplyAction) Run(ctx context.Context, sess *watchsession.Session, changes []Change) (*ApplyResult, error) {
	return a.run(ctx, sess, changes, false)
}

// Preview resolves and encodes the changes as Run does and returns the same
// result, but writes nothing to the watch.
func (a ApplyAction) Preview(ctx context.Context, sess *watchsession.Session, changes []Change) (*ApplyResult, error) {
	return a.run(ctx, sess, changes, true)
}

func (a ApplyAction) run(ctx context.Context, sess *watchsession.Session, changes []Change, dryRun bool) (*ApplyResult, error) {
	if len(changes) == 0 {
		return nil, refusal.Invalidf("no changes given")
	}

	view, err := loadSettingsTask(ctx, sess, a.profile)
	if err != nil {
		return nil, err
	}

	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	if dx.SoftwareVersion < 0 || dx.SoftwareVersion > math.MaxUint16 {
		return nil, fmt.Errorf("software version %d in GarminDevice.xml is out of range", dx.SoftwareVersion)
	}

	var resolved []ResolvedChange

	for _, c := range changes {
		rc, err := Resolve(a.profile, c, view)
		if err != nil {
			return nil, refusal.Invalidf("%w", err)
		}

		resolved = append(resolved, rc)
	}

	data, err := BuildChangeFile(resolved, dx.UnitID, uint16(dx.SoftwareVersion), time.Now())
	if err != nil {
		return nil, err
	}

	if dryRun {
		note := "Dry run: nothing was written to the watch." + a.managedWarning(resolved)
		return &ApplyResult{DryRun: true, Bytes: len(data), Changes: resolved, Note: note}, nil
	}

	name := fmt.Sprintf("%s/%s.FIT", PathNewFiles, watchsession.NewFileID())
	if err := sess.WriteFile(ctx, name, data); err != nil {
		return nil, device.Named("write", name, err)
	}

	note := "Unplug the watch to apply the settings." + a.managedWarning(resolved)

	if err := a.plans.AddPlan(AppliedPlan{Path: name, Applied: time.Now().UTC(), Changes: resolved}); err != nil {
		note += " The change could not be recorded for a later check: " + err.Error()
	}

	return &ApplyResult{Path: name, Bytes: len(data), Changes: resolved, Note: note}, nil
}

// managedWarning names the changed fields that a Garmin Connect sync may
// overwrite, as a sentence to append to a note, or "" when there are none.
func (a ApplyAction) managedWarning(resolved []ResolvedChange) string {
	known := names{a.profile, defaultKnowledge()}

	var managed []string

	for _, rc := range resolved {
		if known.notes.ManagedByConnect(rc.MesgNum, rc.FieldNum) {
			mesg, field := known.of(rc.MesgNum, rc.FieldNum)
			managed = append(managed, mesg+"."+field)
		}
	}

	if len(managed) == 0 {
		return ""
	}

	return " Warning: Garmin Connect may overwrite " + strings.Join(managed, ", ") + " during sync. Set the same values in Garmin Connect to keep them."
}

// Run lists the fields of a message: the documented ones and those that
// device_settings.json names.
func (a SchemaAction) Run(mesg string) ([]SchemaField, error) {
	known := names{a.profile, defaultKnowledge()}

	num, err := known.message(mesg)
	if err != nil {
		return nil, err
	}

	if num == mesgDataScreen {
		return nil, errDataScreens // nobody can change them
	}

	var (
		out        []SchemaField
		documented map[uint8]*fit.FieldProfile
	)

	if mp := a.profile.Messages[num]; mp != nil {
		documented = mp.Fields
	}

	for n := range math.MaxUint8 + 1 {
		note := known.notes.field(num, uint8(n))

		if f := documented[uint8(n)]; f != nil {
			out = append(out, SchemaField{Num: f.Num, Name: f.Name, Type: f.Type, Base: f.BaseType, Array: f.Array, Units: f.Units, Options: enumOptions(a.profile, f.Type)})
		} else if note.Name != "" {
			out = append(out, SchemaField{Num: uint8(n), Name: note.Name, Options: note.options(), Note: note.Note, Confidence: note.Confidence})
		}
	}

	if out == nil {
		return nil, refusal.Invalidf("no field of message %q has a known name", mesg)
	}

	return out, nil
}
