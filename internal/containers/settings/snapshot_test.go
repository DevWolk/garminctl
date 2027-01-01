package settings

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	sportsFile = "GARMIN/Sports/RUN.FIT"
	appSetFile = "GARMIN/Apps/SETTINGS/APP.SET"
	walkFile   = "GARMIN/Sports/WALK.FIT"
)

func TestSnapshotStoreSavesLoadsAndListsNewestFirst(t *testing.T) {
	t.Parallel()

	store := &SnapshotStore{Dir: t.TempDir()}
	first := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	old, err := store.Save(first, map[string][]byte{PathSettings: []byte("one")})
	if err != nil {
		t.Fatal(err)
	}

	newer, err := store.Save(first.Add(time.Hour), map[string][]byte{PathSettings: []byte("two"), sportsFile: []byte("run")})
	if err != nil {
		t.Fatal(err)
	}

	snaps, err := store.snapshots()
	if err != nil || len(snaps) != 2 || snaps[0].ID != newer.ID || snaps[1].ID != old.ID {
		t.Fatalf("snapshots = %+v, error = %v", snaps, err)
	}

	snap, files, err := store.Load(newer.ID)
	if err != nil || len(snap.Files) != 2 || string(files[sportsFile]) != "run" || string(files[PathSettings]) != "two" {
		t.Fatalf("load = %+v %q, error = %v", snap, files, err)
	}

	stored := filepath.Join(store.Dir, snapshotsDir, newer.ID, snapshotFilesDir, filepath.FromSlash(sportsFile))
	if err := os.WriteFile(stored, []byte("ran"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.Load(newer.ID); err == nil {
		t.Fatal("a changed snapshot file was loaded")
	}

	if _, _, err := store.Load("missing"); err == nil || err.Error() != `no snapshot "missing"` {
		t.Fatalf("missing snapshot: %v", err)
	}
}

// Each folder a wrong ID could lead to holds a readable snapshot, so only the
// check of the ID refuses it.
func TestSnapshotStoreLoadsOnlyItsOwnFolders(t *testing.T) {
	t.Parallel()

	store := &SnapshotStore{Dir: t.TempDir()}

	for _, dir := range []string{"", "x", snapshotsDir, filepath.Join(snapshotsDir, "a", "b")} {
		if err := os.MkdirAll(filepath.Join(store.Dir, dir), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := writeJSONFile(filepath.Join(store.Dir, dir, snapshotManifest), Snapshot{ID: "outside"}); err != nil {
			t.Fatal(err)
		}
	}

	for _, id := range []string{"", ".", "..", "../x", "a/b", "/a/b", `a\b`, "C:a"} {
		if _, _, err := store.Load(id); err == nil || err.Error() != fmt.Sprintf("invalid snapshot id %q", id) {
			t.Errorf("Load(%q): %v", id, err)
		}
	}
}

func TestSnapshotStoreRefusesPathsOutsideGarmin(t *testing.T) {
	t.Parallel()

	store := &SnapshotStore{Dir: t.TempDir()}

	for _, p := range []string{"Settings.fit", "GARMIN/../x", "GARMIN//x", "GARMIN/./x", `GARMIN/a\b`, "GARMIN/a:b", "/GARMIN/x"} {
		if _, err := store.Save(time.Now(), map[string][]byte{p: nil}); err == nil {
			t.Fatalf("Save accepted %q", p)
		}
	}

	if snaps, err := store.snapshots(); err != nil || len(snaps) != 0 {
		t.Fatalf("refused saves left snapshots: %+v, error = %v", snaps, err)
	}
}

func TestSnapshotStoreKeepsTheNewestSnapshots(t *testing.T) {
	t.Parallel()

	store := &SnapshotStore{Dir: t.TempDir()}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := range snapshotKeep + 2 {
		if _, err := store.Save(start.Add(time.Duration(i)*time.Second), map[string][]byte{PathSettings: {byte(i)}}); err != nil {
			t.Fatal(err)
		}
	}

	snaps, err := store.snapshots()
	if err != nil || len(snaps) != snapshotKeep {
		t.Fatalf("kept %d snapshots, error = %v", len(snaps), err)
	}

	if want := start.Add(2 * time.Second); !snaps[len(snaps)-1].Created.Equal(want) {
		t.Fatalf("oldest kept snapshot = %v, want %v", snaps[len(snaps)-1].Created, want)
	}
}

func TestSnapshotAndDiffWithTheWatch(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	writeFixture(t, root, sportsFile, sportsFIT(t, 12, 1))
	writeFixture(t, root, appSetFile, []byte("settings"))

	sess := dirSession(t, root)
	store := &SnapshotStore{Dir: t.TempDir()}

	snap, err := New(nil, store, nil).Snapshot.Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	checkSnapshotPaths(t, snap, watchsession.PathAppsConfig, appSetFile, PathSettings, sportsFile)

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	t.Cleanup(watch.Drop)

	compare := New(fit.MustProfile(), store, watch).Diff

	same, err := compare.Run(t.Context(), "", "")
	if err != nil || len(same.Files) != 0 || len(same.Fields) != 0 || same.From != snap.ID || same.To != CurrentWatch {
		t.Fatalf("unchanged diff = %+v, error = %v", same, err)
	}

	writeFixture(t, root, sportsFile, sportsFIT(t, 12, 2))
	writeFixture(t, root, walkFile, sportsFIT(t, 12, 1))

	if err := os.Remove(filepath.Join(root, filepath.FromSlash(appSetFile))); err != nil {
		t.Fatal(err)
	}

	diff, err := compare.Run(t.Context(), snap.ID, CurrentWatch)
	if err != nil {
		t.Fatal(err)
	}

	checkFileChanges(t, diff, map[string]string{appSetFile: "removed", sportsFile: "changed", walkFile: "added"})

	want := []FieldDiff{{File: sportsFile, MesgNum: 12, Mesg: "sport", FieldNum: 0, Field: "sport", Change: "changed", Before: "running", After: "cycling"}}
	if changed := fieldsOf(diff, sportsFile); !reflect.DeepEqual(changed, want) {
		t.Fatalf("changed sports fields = %+v, want %+v", changed, want)
	}

	if added := fieldsOf(diff, walkFile); len(added) == 0 || added[0].Change != "added" {
		t.Fatalf("added sports fields = %+v", added)
	}
}

func dirSession(t *testing.T, root string) *watchsession.Session {
	t.Helper()

	d, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	return watchsession.New(d)
}

func checkSnapshotPaths(t *testing.T, snap *Snapshot, want ...string) {
	t.Helper()

	got := make([]string, 0, len(snap.Files))
	for _, f := range snap.Files {
		got = append(got, f.Path)
	}

	if !slices.Equal(got, want) {
		t.Fatalf("snapshot files = %v, want %v", got, want)
	}
}

func checkFileChanges(t *testing.T, diff *SnapshotDiff, want map[string]string) {
	t.Helper()

	got := map[string]string{}
	for _, f := range diff.Files {
		got[f.Path] = f.Change
	}

	if !maps.Equal(got, want) {
		t.Fatalf("file changes = %v, want %v", got, want)
	}
}

func TestFITDiffKeysArrayElementsByNumber(t *testing.T) {
	t.Parallel()

	fields := []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseEnum}, {Num: 1, Size: 3, BaseType: fit.BaseUint8}}

	build := func(values ...any) []byte {
		b := fit.NewBuilder(2100, true)
		if err := b.Write(2, fields, map[uint8]any{0: 1, 1: values}); err != nil {
			t.Fatal(err)
		}

		return b.Bytes()
	}

	out := New(fit.MustProfile(), nil, nil).Diff.fitDiff("GARMIN/Settings/Settings.fit", build(1, 2, 3), build(1, 5, 3))
	if len(out) != 1 || out[0].Element == nil || *out[0].Element != 1 || out[0].FieldNum != 1 || out[0].Before == out[0].After {
		t.Fatalf("array diff = %+v", out)
	}
}

// The page sends numbers, and an assistant a meaning or a name.
func TestVerifyNamesFieldsAndValuesAsTheListDoes(t *testing.T) {
	t.Parallel()

	sess, _ := actionFixture(t)
	actions := New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil)

	applyChanges(t, actions.Apply, sess,
		Change{Mesg: "2", Field: "36", Value: "0"},
		Change{Mesg: "2", Field: "11", Value: "tone"},
		Change{Mesg: "2", Field: "104", ArrayIndex: new(1), Value: 15},
		Change{Mesg: "222", Index: 1, Field: "0", Value: "400"},
		Change{Mesg: "zonesTarget", Index: 1, Field: "maxHeartRate", Value: 190},
	)

	res, err := actions.Verify.Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, c := range res.Plans[0].Changes {
		got = append(got, fmt.Sprintf("%s[%d].%s %v, now %v", c.Mesg, c.Index, c.Field, c.Value, c.Current))
	}

	want := []string{
		"deviceSettings[0].activityTrackerEnabled false, now true",
		"deviceSettings[0].alertTones tone, now vibration",
		"deviceSettings[0].controlsMenu brightness, now assistance",
		"alarm[1].time 400, now 360",
		"zonesTarget[1].maxHeartRate 190, now <nil>",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestDiffShowsValuesAsTheListDoes(t *testing.T) {
	t.Parallel()

	build := func(tracker, tones, control uint8) []byte {
		b := fit.NewBuilder(2100, true)

		fields := []fit.FieldDef{{Num: 36, Size: 1, BaseType: fit.BaseEnum}, {Num: 11, Size: 1, BaseType: fit.BaseEnum}, {Num: 104, Size: 2, BaseType: fit.BaseEnum}}
		if err := b.Write(2, fields, map[uint8]any{36: tracker, 11: tones, 104: []any{uint8(0), control}}); err != nil {
			t.Fatal(err)
		}

		return b.Bytes()
	}

	var got []string
	for _, d := range New(fit.MustProfile(), nil, nil).Diff.fitDiff("GARMIN/Settings/Settings.fit", build(1, 1, 15), build(0, 255, 0)) {
		got = append(got, fmt.Sprintf("%s.%s: %v → %v", d.Mesg, d.Field, d.Before, d.After))
	}

	if want := []string{"deviceSettings.alertTones: tone → <nil>", "deviceSettings.activityTrackerEnabled: true → false", "deviceSettings.controlsMenu: brightness → power off"}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestVerifyReportsPendingAppliedNotAppliedAndReplaced(t *testing.T) {
	t.Parallel()

	sess, d := actionFixture(t)
	profile := fit.MustProfile()
	store := &SnapshotStore{Dir: t.TempDir()}

	view, err := loadSettingsTask(t.Context(), sess, profile)
	if err != nil {
		t.Fatal(err)
	}

	fields := undocumentedScalars(t, view, 2)
	f, g := fields[0], fields[1]
	apply := New(profile, store, nil).Apply

	first := applyChanges(t, apply, sess, Change{Mesg: "2", Field: f.field, Value: f.raw + 1}, Change{Mesg: "2", Field: g.field, Value: g.raw + 1})
	second := applyChanges(t, apply, sess, Change{Mesg: "2", Field: f.field, Value: f.raw})
	verify := New(profile, store, nil).Verify

	pending, err := verify.Run(t.Context(), sess)
	if err != nil || len(pending.Plans) != 2 || !pending.Plans[0].Pending || pending.Plans[0].Changes[0].Status != StatusPending {
		t.Fatalf("pending = %+v, error = %v", pending, err)
	}

	for _, p := range []string{first, second} {
		if err := d.Delete(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}

	res, err := verify.Run(t.Context(), sess)
	if err != nil || len(res.Plans) != 2 {
		t.Fatalf("verify = %+v, error = %v", res, err)
	}

	newest, oldest := res.Plans[0], res.Plans[1]
	if newest.Path != second || newest.Pending || newest.Changes[0].Status != StatusApplied {
		t.Fatalf("newest plan = %+v", newest)
	}

	if oldest.Changes[0].Status != StatusReplaced || oldest.Changes[1].Status != StatusNotApplied {
		t.Fatalf("oldest plan statuses = %s, %s", oldest.Changes[0].Status, oldest.Changes[1].Status)
	}
}

// The values are added to the one that the field has in the fixture, and all changes wait
// for the same unplug.
func TestVerifyTellsARefusalFromALaterChange(t *testing.T) {
	t.Parallel()

	const (
		refused = "The watch did not take some changes; it may have refused the value."
		changed = "Some settings were changed since, for example on the watch or by a Garmin Connect sync. Set them again if you want your values back."
	)

	for _, tt := range []struct {
		name   string
		sent   []int64
		now    int64
		want   []string // newest first
		answer string
	}{
		{name: "taken", sent: []int64{1}, now: 1, want: []string{StatusApplied}, answer: "The watch has every recorded change."},
		{name: "refused", sent: []int64{1}, now: 0, want: []string{StatusNotApplied}, answer: refused},
		{name: "changed later", sent: []int64{1}, now: 2, want: []string{StatusChanged}, answer: changed},
		{name: "changed later to an earlier value", sent: []int64{1, 2}, now: 1, want: []string{StatusChanged, StatusReplaced}, answer: changed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sess, d := actionFixture(t)
			profile := fit.MustProfile()

			view, err := loadSettingsTask(t.Context(), sess, profile)
			if err != nil {
				t.Fatal(err)
			}

			f := undocumentedScalars(t, view, 1)[0]
			actions := New(profile, &SnapshotStore{Dir: t.TempDir()}, nil)

			for _, n := range tt.sent {
				queued := applyChanges(t, actions.Apply, sess, Change{Mesg: "2", Field: f.field, Value: f.raw + n})
				if err := d.Delete(t.Context(), queued); err != nil {
					t.Fatal(err)
				}
			}

			setOnWatch(t, d, f.field, f.raw+tt.now)

			res, err := actions.Verify.Run(t.Context(), sess)
			if err != nil {
				t.Fatal(err)
			}

			var got []string
			for _, plan := range res.Plans {
				got = append(got, plan.Changes[0].Status)
			}

			if !slices.Equal(got, tt.want) || res.Note != tt.answer {
				t.Fatalf("statuses = %q, note = %q; want %q, %q", got, res.Note, tt.want, tt.answer)
			}
		})
	}
}

// setOnWatch gives a deviceSettings field another value in Settings.fit.
func setOnWatch(t *testing.T, d device.Device, field string, raw int64) {
	t.Helper()

	data, err := d.Read(t.Context(), PathSettings)
	if err != nil {
		t.Fatal(err)
	}

	file, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	num, err := strconv.ParseUint(field, 10, 8)
	if err != nil {
		t.Fatal(err)
	}

	message := file.MessagesByNum(2)[0]

	value, ok := message.Field(uint8(num))
	if !ok {
		t.Fatalf("deviceSettings has no field %s", field)
	}

	if err := value.SetValue(raw, message.Def.BigEndian); err != nil {
		t.Fatal(err)
	}

	if err := d.Write(t.Context(), PathSettings, file.Encode()); err != nil {
		t.Fatal(err)
	}
}

// applyChanges applies the changes and returns the queued file's path.
func applyChanges(t *testing.T, apply ApplyAction, sess *watchsession.Session, changes ...Change) string {
	t.Helper()

	res, err := apply.Run(t.Context(), sess, changes)
	if err != nil {
		t.Fatal(err)
	}

	return res.Path
}

func TestVerifyWithoutPlans(t *testing.T) {
	t.Parallel()

	sess, _ := actionFixture(t)

	res, err := New(fit.MustProfile(), &SnapshotStore{Dir: t.TempDir()}, nil).Verify.Run(t.Context(), sess)
	if err != nil || len(res.Plans) != 0 || res.Note == "" {
		t.Fatalf("verify = %+v, error = %v", res, err)
	}
}

func TestFindRowsMatchesNamesValuesNotesAndOptions(t *testing.T) {
	t.Parallel()

	rows := []Row{
		{Mesg: "deviceSettings", Field: "backlightMode", Value: "manual"},
		{Mesg: "userProfile", Field: "weight", Units: "kg", Value: 80.5},
		{Mesg: "mesg300", Field: "field4", Note: "Sleep mode start"},
		{Mesg: "deviceSettings", Field: "timeMode", Options: []string{"hour12", "hour24"}},
		{Mesg: alarm, Field: "repeat", Value: 31, Meaning: "Monday to Friday"},
	}

	for _, test := range []struct {
		query string
		want  int
	}{
		{query: "", want: 5},
		{query: "BACKLIGHT", want: 1},
		{query: "Manual", want: 1},
		{query: "80.5", want: 1},
		{query: "kg", want: 1},
		{query: "sleep", want: 1},
		{query: "hour24", want: 1},
		{query: "friday", want: 1},
		{query: "devicesettings", want: 2},
		{query: "nothing", want: 0},
	} {
		if got := findRows(rows, test.query); len(got) != test.want {
			t.Fatalf("findRows(%q) = %d rows, want %d", test.query, len(got), test.want)
		}
	}
}

// sportsFIT builds a small FIT file with one message whose field 0 holds
// value.
func sportsFIT(t *testing.T, mesg uint16, value int) []byte {
	t.Helper()

	b := fit.NewBuilder(2100, true)
	if err := b.Write(mesg, []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseUint8}}, map[uint8]any{0: value}); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

func writeFixture(t *testing.T, root, watchPath string, data []byte) {
	t.Helper()

	name := filepath.Join(root, filepath.FromSlash(watchPath))
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fieldsOf(diff *SnapshotDiff, file string) []FieldDiff {
	var out []FieldDiff

	for _, f := range diff.Fields {
		if f.File == file {
			out = append(out, f)
		}
	}

	return out
}
