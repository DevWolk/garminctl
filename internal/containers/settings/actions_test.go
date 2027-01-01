package settings

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type actionDevice struct {
	device.Device
	reads map[string]int
}

func (d *actionDevice) Read(ctx context.Context, path string) ([]byte, error) {
	d.reads[path]++
	return d.Device.Read(ctx, path)
}

func actionFixture(t *testing.T) (*watchsession.Session, *actionDevice) {
	t.Helper()

	d, err := device.NewDirFS(testdump.Root(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	if err := d.Mkdir(t.Context(), watchsession.PathNewFiles); err != nil {
		t.Fatal(err)
	}

	counter := &actionDevice{Device: d, reads: map[string]int{}}

	return watchsession.New(counter), counter
}

func TestActionsShareSessionCacheAndInvalidateAfterApply(t *testing.T) {
	t.Parallel()
	sess, d := actionFixture(t)
	profile := fit.MustProfile()

	read := New(profile, nil, nil).Read
	for range 2 {
		if rows, err := read.Run(t.Context(), sess, "", "", true); err != nil || len(rows) == 0 {
			t.Fatalf("read=%+v error=%v", rows, err)
		}
	}

	if d.reads[PathSettings] != 1 {
		t.Fatalf("repeated read missed shared cache: %v", d.reads)
	}

	fields, err := New(profile, nil, nil).Schema.Run("deviceSettings")
	if err != nil || len(fields) == 0 {
		t.Fatalf("schema=%v error=%v", fields, err)
	}

	result, err := New(profile, &SnapshotStore{Dir: t.TempDir()}, nil).Apply.Run(t.Context(), sess, []Change{{Mesg: "2", Field: "58", Value: 1500}})
	if err != nil || len(result.Changes) != 1 {
		t.Fatalf("apply=%+v error=%v", result, err)
	}

	if d.reads[PathSettings] != 1 {
		t.Fatalf("apply bypassed shared cache: %v", d.reads)
	}

	if _, err := read.Run(t.Context(), sess, "", "", true); err != nil {
		t.Fatal(err)
	}

	if d.reads[PathSettings] != 2 {
		t.Fatalf("write failed to invalidate read cache: %v", d.reads)
	}
}

func TestApplyPreservesRequiredXMLAndExistingNewFiles(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, missing string }{
		{name: "metadata", missing: watchsession.PathDeviceXML},
		{name: "queue directory", missing: watchsession.PathNewFiles},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sess, d := actionFixture(t)
			if err := d.Delete(t.Context(), test.missing); err != nil {
				t.Fatal(err)
			}

			result, err := New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil).Apply.Run(t.Context(), sess, []Change{{Mesg: "2", Field: "58", Value: 1500}})
			if result != nil || !errors.Is(err, device.ErrNotFound) {
				t.Fatalf("missing %s changed policy: result=%+v error=%v", test.missing, result, err)
			}
		})
	}
}

func TestPlanWritesNothingAndMarksValuesAlreadySet(t *testing.T) {
	t.Parallel()

	sess, d := actionFixture(t)
	profile := fit.MustProfile()

	view, err := loadSettings(t.Context(), sess, profile)
	if err != nil {
		t.Fatal(err)
	}

	current := undocumentedScalars(t, view, 1)[0]

	result, err := New(profile, &SnapshotStore{Dir: t.TempDir()}, nil).Apply.Preview(t.Context(), sess, []Change{
		{Mesg: "2", Field: current.field, Value: current.raw},
		{Mesg: "2", Field: current.field, Value: current.raw + 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	if !result.DryRun || result.Path != "" || result.Bytes == 0 || len(result.Changes) != 2 {
		t.Fatalf("plan result = %+v", result)
	}

	if !result.Changes[0].AlreadySet || result.Changes[1].AlreadySet {
		t.Fatalf("alreadySet = %v, %v; want true, false", result.Changes[0].AlreadySet, result.Changes[1].AlreadySet)
	}

	entries, err := d.List(t.Context(), watchsession.PathNewFiles)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatalf("dry run wrote %d files to %s", len(entries), watchsession.PathNewFiles)
	}
}

// The page sends the numbers of a field; people know it by its name.
func TestTheWarningAboutGarminConnectNamesTheFields(t *testing.T) {
	t.Parallel()

	sess, _ := actionFixture(t)

	result, err := New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil).Apply.Preview(t.Context(), sess, []Change{
		{Mesg: "2", Field: "4", Value: "hour24"}, {Mesg: "deviceSettings", Field: "backlightMode", Value: "off"}, {Mesg: "2", Field: "87", Value: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := "Dry run: nothing was written to the watch. Warning: Garmin Connect may overwrite deviceSettings.timeMode, deviceSettings.sleepDoNotDisturb during sync. Set the same values in Garmin Connect to keep them."
	if result.Note != want {
		t.Fatalf("note = %q", result.Note)
	}
}

// scalarField is an undocumented deviceSettings field with an integer value,
// which a change addresses by number and sends unscaled.
type scalarField struct {
	field string
	raw   int64
}

// undocumentedScalars returns n undocumented deviceSettings fields whose raw
// value is an integer below 200, so raw+1 fits the same byte.
func undocumentedScalars(t *testing.T, view *View, n int) []scalarField {
	t.Helper()

	var out []scalarField

	for _, r := range view.rows(fit.MustProfile()) {
		raw, ok := r.Raw.(int64)
		if !ok {
			if u, isUint := r.Raw.(uint64); isUint && u < 200 {
				raw, ok = int64(u), true
			}
		}

		if r.MesgNum != 2 || r.Known || !ok || raw < 0 || raw >= 200 {
			continue
		}

		out = append(out, scalarField{field: strconv.Itoa(int(r.FieldNum)), raw: raw})
		if len(out) == n {
			return out
		}
	}

	t.Fatalf("fixture has fewer than %d undocumented integer deviceSettings fields", n)

	return nil
}

func TestSameRawMatchesOnlyEqualIntegers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		prev any
		raw  int64
		want bool
	}{
		{name: "signed", prev: int64(-3), raw: -3, want: true},
		{name: "unsigned", prev: uint64(7), raw: 7, want: true},
		{name: "different", prev: uint64(7), raw: 8},
		{name: "invalid", prev: nil, raw: 0},
		{name: "float", prev: 7.0, raw: 7},
		{name: "string", prev: "7", raw: 7},
		{name: "array", prev: []any{uint64(7)}, raw: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := sameRaw(test.prev, test.raw); got != test.want {
				t.Fatalf("sameRaw(%v, %d) = %v; want %v", test.prev, test.raw, got, test.want)
			}
		})
	}
}

func TestAHiddenRowIsShownOnlyToWhoAsksForIt(t *testing.T) {
	t.Parallel()

	const unnamed = "unknown220" // deviceSettings, no name and no meaning

	sess, _ := actionFixture(t)
	read := New(fit.MustProfile(), nil, nil).Read

	for _, tt := range []struct {
		query  string
		hidden bool
		want   bool
	}{{want: false}, {hidden: true, want: true}, {query: unnamed, want: true}} {
		rows, err := read.Run(t.Context(), sess, "", tt.query, tt.hidden)
		if err != nil {
			t.Fatal(err)
		}

		if got := slices.ContainsFunc(rows, func(r Row) bool { return r.Field == unnamed }); got != tt.want {
			t.Errorf("query=%q hidden=%t: row shown=%t", tt.query, tt.hidden, got)
		}
	}
}

func TestReadKeepsTheRowsOfOneMessage(t *testing.T) {
	t.Parallel()

	sess, _ := actionFixture(t)
	read := New(fit.MustProfile(), nil, nil).Read

	all, err := read.Run(t.Context(), sess, "", "", true)
	if err != nil {
		t.Fatal(err)
	}

	want := slices.DeleteFunc(all, func(r Row) bool { return r.MesgNum != 222 })
	if len(want) == 0 {
		t.Fatal("the fixture has no alarm")
	}

	for _, message := range []string{alarm, "222", "mesg222"} {
		if rows, err := read.Run(t.Context(), sess, message, "", true); err != nil || !reflect.DeepEqual(rows, want) {
			t.Errorf("%s: %+v, %v", message, rows, err)
		}
	}

	if rows, err := read.Run(t.Context(), sess, "alarms", "", true); refusal.KindOf(err) != refusal.Invalid {
		t.Errorf("a message nobody knows: %+v, %v", rows, err)
	}
}

func TestSchemaDescribesAMessageThatOnlyTheNotesKnow(t *testing.T) {
	t.Parallel()

	schema := New(fit.MustProfile(), nil, nil).Schema

	fields, err := schema.Run(alarm)
	if err != nil {
		t.Fatal(err)
	}

	want := SchemaField{Num: 2, Name: enabledField, Options: []string{"off", "on"}, Confidence: "inferred"}

	if !slices.ContainsFunc(fields, func(f SchemaField) bool { return reflect.DeepEqual(f, want) }) {
		t.Errorf("alarm: %+v", fields)
	}

	for message, want := range map[string]string{
		"alarms":        `unknown message "alarms"`,
		"jetLagAdviser": `no field of message "jetLagAdviser" has a known name`,
		"dataScreen":    "data screens belong to an activity profile; change them on the watch or in Garmin Connect",
	} {
		if fields, err := schema.Run(message); err == nil || err.Error() != want {
			t.Errorf("%s: %+v, %v", message, fields, err)
		}
	}
}
