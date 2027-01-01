package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	sess := watchsession.New(dev)

	t.Cleanup(func() { _ = sess.Close() })

	return sess
}

// Garmin Connect sent this file with 83 settings, most of which the watch had.
func TestAFileOfGarminConnectShowsWhatWillDiffer(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "..", "ship", "fit", "testdata", "c2fc782d-084e-4110-b7e3-eebf9fb072f5.FIT"))
	if err != nil {
		t.Fatal(err)
	}

	file, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	got, err := New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil).Pending.Run(t.Context(), pendingSession(t), "GARMIN/NewFiles/c2fc782d.FIT", file)
	want := &PendingChanges{Lines: []string{
		"userProfile.elevSetting: statute → metric",
		"alarm.time: 420 → 360",
		"deviceSettings.mountingSide: right → left",
		"15 cannot be compared with the settings on the watch",
		"65 have the value already",
	}}

	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, want %+v (%v)", got, want, err)
	}
}

func TestAFileOfGarminctlIsItsOwnAndNamesItsChanges(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		changes []Change
		want    []string
	}{
		"documented": {
			changes: []Change{{Mesg: deviceSettings, Field: "backlightMode", Value: "off"}},
			want:    []string{"deviceSettings.backlightMode: autoBrightness → off"},
		},
		"below zero": {
			changes: []Change{{Mesg: deviceSettings, Field: "timeZoneOffset", ArrayIndex: new(0), Value: -2}},
			want:    []string{"deviceSettings.timeZoneOffset: 0 → -2"},
		},
		"element of a list": {
			changes: []Change{{Mesg: deviceSettings, Field: "104", ArrayIndex: new(1), Value: 15}},
			want:    []string{"deviceSettings.controlsMenu[1]: assistance → brightness"},
		},
		"a value the watch does not have": {
			changes: []Change{{Mesg: "zonesTarget", Index: 1, Field: "maxHeartRate", Value: 190}},
			want:    []string{"zonesTarget[1].maxHeartRate: none → 190"},
		},
		"second alarm": {
			changes: []Change{{Mesg: "222", Index: 1, Field: "0", Value: 400}, {Mesg: "222", Index: 1, Field: "2", Value: 0}},
			want:    []string{"alarm[1].time: 360 → 400", "1 have the value already"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sess, actions := pendingSession(t), New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil)

			applied, err := actions.Apply.Run(t.Context(), sess, tt.changes)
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

			got, err := actions.Pending.Run(t.Context(), sess, applied.Path, file)
			if want := (&PendingChanges{Own: true, Lines: tt.want}); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%+v, want %+v (%v)", got, want, err)
			}
		})
	}
}

func TestOnlyTenChangesAreNamed(t *testing.T) {
	t.Parallel()

	sess, profile := pendingSession(t), fit.MustProfile()

	var changes []ResolvedChange
	for field := range uint8(40) {
		changes = append(changes, ResolvedChange{MesgNum: 2, FieldNum: field, Raw: 77})
	}

	data, err := BuildChangeFile(changes, 1, 1754, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}

	file, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	got, err := New(profile, &SnapshotStore{Dir: t.TempDir()}, nil).Pending.Run(t.Context(), sess, "GARMIN/NewFiles/x.FIT", file)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"deviceSettings.backlightTimeout: 5 → 77", "7 more get another value", "23 cannot be compared with the settings on the watch"}; len(got.Lines) != 12 || !slices.Equal(got.Lines[9:], want) {
		t.Fatalf("%d lines, the last %q, want %q", len(got.Lines), got.Lines[9:], want)
	}
}
