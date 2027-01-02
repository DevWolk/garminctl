package settings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func pendingSession(t *testing.T) *watchsession.Session {
	t.Helper()

	root := testdump.Root(t)
	if err := os.Mkdir(filepath.Join(root, "GARMIN", "NewFiles"), 0o750); err != nil {
		t.Fatal(err)
	}

	return sessionOf(t, root)
}

func sessionOf(t *testing.T, root string) *watchsession.Session {
	t.Helper()

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	sess := watchsession.New(dev)

	t.Cleanup(func() { _ = sess.Close() })

	return sess
}

func pendingActions(t *testing.T) Actions {
	t.Helper()

	return New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil)
}

func backlight(mode any) Change {
	return Change{Mesg: deviceSettings, Field: "backlightMode", Value: mode}
}

// queued sends the changes as garminctl does and returns the file that waits then.
func queued(t *testing.T, actions Actions, sess *watchsession.Session, changes ...Change) (string, *fit.File) {
	t.Helper()

	applied, err := actions.Apply.Run(t.Context(), sess, changes)
	if err != nil {
		t.Fatal(err)
	}

	data, err := sess.ReadFile(t.Context(), applied.Path)
	if err != nil {
		t.Fatal(err)
	}

	file, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	return applied.Path, file
}

// sentByConnect is a file of Garmin Connect with 83 settings, most of which the watch had,
// and two messages of another kind.
func sentByConnect(t *testing.T) *fit.File {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("..", "..", "ship", "fit", "testdata", "c2fc782d-084e-4110-b7e3-eebf9fb072f5.FIT"))
	if err != nil {
		t.Fatal(err)
	}

	file, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	return file
}

func comparison(t *testing.T, actions Actions, sess *watchsession.Session) *PendingChanges {
	t.Helper()

	changes, err := actions.Pending.Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	return changes
}

// The second alarm is at 6:00 already, as the file wants it. garminctl has changes of its
// own in its record.
func TestAFileOfGarminConnectShowsWhatWillDiffer(t *testing.T) {
	t.Parallel()

	actions, sess := pendingActions(t), pendingSession(t)
	queued(t, actions, sess, backlight("off"))

	got, own := comparison(t, actions, sess).File("GARMIN/NewFiles/c2fc782d.FIT", sentByConnect(t))

	want := []string{
		"userProfile.elevSetting: statute → metric",
		"deviceSettings.mountingSide: right → left",
		"15 cannot be compared with the settings on the watch",
		"66 have the value already",
		"2 of another kind, which garminctl does not read",
	}
	if own || !slices.Equal(got, want) {
		t.Fatalf("own %v, %q, want %q", own, got, want)
	}
}

func TestGarminConnectNamesAnAlarmByItsCreation(t *testing.T) {
	t.Parallel()

	b := fit.NewBuilder(21217, true)
	fields := []fit.FieldDef{{Num: 4, Size: 4, BaseType: fit.BaseUint32}, {Num: 0, Size: 2, BaseType: fit.BaseUint16}, {Num: 2, Size: 1, BaseType: fit.BaseUint8}, {Num: 11, Size: 4, BaseType: fit.BaseUint32}}

	for _, created := range []uint32{1142530645, 1156690644, 1156690645} { // the two alarms of the watch, and a new one
		if err := b.Write(fit.MesgSettingsChange, fields, map[uint8]any{4: 500, 0: 222, 2: 0, 11: created}); err != nil {
			t.Fatal(err)
		}
	}

	file, err := fit.Decode(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	got, _ := comparison(t, pendingActions(t), pendingSession(t)).File("GARMIN/NewFiles/x.FIT", file)
	if want := []string{"alarm.time: 420 → 500", "alarm[1].time: 360 → 500", "1 cannot be compared with the settings on the watch"}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestAFileOfGarminctlIsItsOwnAndNamesItsChanges(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		changes []Change
		want    []string
	}{
		"documented": {
			changes: []Change{backlight("manual")},
			want:    []string{"deviceSettings.backlightMode: autoBrightness → manual"},
		},
		"documented, without a note": {
			changes: []Change{{Mesg: "bikeProfile", Field: "bikeWeight", Value: 10}},
			want:    []string{"bikeProfile.bikeWeight: 9.5 → 10"},
		},
		"below zero": {
			changes: []Change{{Mesg: deviceSettings, Field: "timeZoneOffset", ArrayIndex: new(0), Value: -2}},
			want:    []string{"deviceSettings.timeZoneOffset: 0 → -2"},
		},
		"minus one, unscaled": {
			changes: []Change{{Mesg: deviceSettings, Field: "timeZoneOffset", ArrayIndex: new(0), Value: -0.25}},
			want:    []string{"deviceSettings.timeZoneOffset: 0 → -0.25"},
		},
		"above the numbers with a sign": {
			changes: []Change{{Mesg: "222", Index: 1, Field: "5", Value: 3000000000}},
			want:    []string{"alarm[1].created: 1156690644 → 3000000000"},
		},
		"no value in place of one": {
			changes: []Change{backlight(255)},
			want:    []string{"deviceSettings.backlightMode: autoBrightness → none"},
		},
		"no value in place of none": {
			changes: []Change{{Mesg: "222", Index: 3, Field: "1", Value: 0}},
			want:    []string{"1 have the value already"},
		},
		"element of a list": {
			changes: []Change{{Mesg: deviceSettings, Field: "104", ArrayIndex: new(1), Value: 15}},
			want:    []string{"deviceSettings.controlsMenu[1]: assistance → brightness"},
		},
		"a field without a value": {
			changes: []Change{{Mesg: "zonesTarget", Index: 1, Field: "maxHeartRate", Value: 190}},
			want:    []string{"zonesTarget[1].maxHeartRate: none → 190"},
		},
		"fields the watch does not have yet": {
			changes: []Change{{Mesg: "userProfile", Field: "age", Value: 46}, {Mesg: "222", Index: 1, Field: "3", Value: 1}},
			want:    []string{"userProfile.age: none → 46", "alarm[1].sound: none → tone"},
		},
		"second alarm": {
			changes: []Change{{Mesg: "222", Index: 1, Field: "0", Value: 400}, {Mesg: "222", Index: 1, Field: "2", Value: 0}},
			want:    []string{"alarm[1].time: 360 → 400", "1 have the value already"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			actions, sess := pendingActions(t), pendingSession(t)
			path, file := queued(t, actions, sess, tt.changes...)

			if got, own := comparison(t, actions, sess).File(path, file); !own || !slices.Equal(got, tt.want) {
				t.Fatalf("own %v, %q, want %q", own, got, tt.want)
			}
		})
	}
}

// Otherwise the second file would change nothing by its own account, and take back the
// first one.
func TestAWaitingFileIsComparedWithWhatTheOnesBeforeItLeave(t *testing.T) {
	t.Parallel()

	actions, sess := pendingActions(t), pendingSession(t)
	offPath, off := queued(t, actions, sess, backlight("off"), Change{Mesg: "userProfile", Field: "weight", Value: 75.5})
	onPath, on := queued(t, actions, sess, backlight("autoBrightness"))
	changes := comparison(t, actions, sess)

	first, _ := changes.File(offPath, off)
	second, _ := changes.File(onPath, on)
	third, _ := changes.File("GARMIN/NewFiles/c2fc782d.FIT", sentByConnect(t)) // it has the weight of the watch

	if want := []string{"deviceSettings.backlightMode: autoBrightness → off", "userProfile.weight: 70 → 75.5"}; !slices.Equal(first, want) {
		t.Errorf("first %q, want %q", first, want)
	}

	if want := []string{"deviceSettings.backlightMode: off → autoBrightness"}; !slices.Equal(second, want) {
		t.Errorf("second %q, want %q", second, want)
	}

	if !slices.Contains(third, "userProfile.weight: 75.5 → 70") || !slices.Contains(third, "65 have the value already") {
		t.Errorf("third %q", third)
	}
}

func TestOnlyTenChangesAreNamed(t *testing.T) {
	t.Parallel()

	var changes []ResolvedChange
	for field := range uint8(40) {
		changes = append(changes, ResolvedChange{MesgNum: 2, FieldNum: field, Raw: 77})
	}

	data, err := buildChangeFile(changes, 1, 1754, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}

	file, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	got, _ := comparison(t, pendingActions(t), pendingSession(t)).File("GARMIN/NewFiles/x.FIT", file)
	if want := []string{"deviceSettings.backlightTimeout: 5 → 77", "7 more get another value", "23 cannot be compared with the settings on the watch"}; len(got) != 12 || !slices.Equal(got[9:], want) {
		t.Fatalf("%d lines, the last %q, want %q", len(got), got[9:], want)
	}
}

func TestWithoutTheRecordOrTheSettingsNothingIsCompared(t *testing.T) {
	t.Parallel()

	sess := pendingSession(t)
	actions := pendingActions(t)
	queued(t, actions, sess, backlight("off"))

	if err := os.WriteFile(filepath.Join(actions.Pending.store.Dir, appliedPlansFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := actions.Pending.Run(t.Context(), sess); err == nil || !strings.HasPrefix(err.Error(), "garminctl's record of its changes: ") {
		t.Errorf("without the record: %+v, %v", got, err)
	}

	if got, err := pendingActions(t).Pending.Run(t.Context(), sessionOf(t, t.TempDir())); !errors.Is(err, device.ErrNotFound) {
		t.Errorf("without the settings: %+v, %v", got, err)
	}
}
