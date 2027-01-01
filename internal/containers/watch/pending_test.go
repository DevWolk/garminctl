package watch_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	garminctl = "garminctl"
	connect   = "Garmin Connect"
	uuid      = "6290561d-168b-40fe-8ac0-edfda8972a50"
	ownChange = "GARMIN/NewFiles/0f0f0f0f-168b-40fe-8ac0-edfda8972a50.FIT"
)

// record is one message of a made-up file: its number, the field of a name and the name.
type record struct {
	mesg  uint16
	field uint8
	name  string
}

// fitFile is a file of a type, by product 65534 as Garmin Connect and garminctl write it.
func fitFile(t *testing.T, kind uint8, product uint16, records ...record) []byte {
	t.Helper()

	b := fit.NewBuilder(21217, true)
	if err := b.Write(0, []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseEnum}, {Num: 2, Size: 2, BaseType: fit.BaseUint16}}, map[uint8]any{0: kind, 2: product}); err != nil {
		t.Fatal(err)
	}

	for _, r := range records {
		if err := b.Write(r.mesg, []fit.FieldDef{{Num: r.field, Size: 16, BaseType: fit.BaseString}}, map[uint8]any{r.field: r.name}); err != nil {
			t.Fatal(err)
		}
	}

	return b.Bytes()
}

func places(n int) (out []record) {
	for i := range n {
		out = append(out, record{29, 0, fmt.Sprintf("Place %d", i+1)})
	}

	return out
}

// waiting puts files into GARMIN/NewFiles of a fixture watch; nil data is a folder.
func waiting(t *testing.T, files map[string][]byte) string {
	t.Helper()

	root := testdump.Root(t)
	folder := filepath.Join(root, "GARMIN", "NewFiles")

	if err := os.Mkdir(folder, 0o750); err != nil {
		t.Fatal(err)
	}

	for name, data := range files {
		err := os.WriteFile(filepath.Join(folder, name), data, 0o600)
		if data == nil {
			err = errors.Join(os.Remove(filepath.Join(folder, name)), os.Mkdir(filepath.Join(folder, name), 0o750))
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	return root
}

// pendingActions describes settings files as settings does, unless it fails: garminctl
// queued the one at ownChange.
func pendingActions(failure error) watch.Actions {
	changes := func(context.Context, *watchsession.Session) (watch.DescribeChanges, error) {
		seen := 0

		return func(path string, _ *fit.File) ([]string, bool) {
			seen++
			return []string{fmt.Sprintf("change of file %d", seen)}, path == ownChange
		}, failure
	}
	count := func(context.Context, *watchsession.Session) (int, error) { return 0, nil }

	return watch.New(nil, fit.MustProfile(), count, changes, "", nil)
}

func TestEveryKindOfWaitingFileIsDescribed(t *testing.T) {
	t.Parallel()

	creator := record{49, 1, "synthetic"}

	for name, tt := range map[string]struct {
		data []byte
		want watch.PendingFile
	}{
		"track.gpx":          {[]byte("<gpx/>"), watch.PendingFile{What: "GPX file"}},
		"README":             {[]byte("text"), watch.PendingFile{What: "File"}},
		"folder":             {nil, watch.PendingFile{What: "Folder"}},
		"broken.fit":         {[]byte("not a FIT file"), watch.PendingFile{What: "FIT file that cannot be read: fit: not a FIT file"}},
		"settings.fit":       {fitFile(t, 2, 1), watch.PendingFile{What: "Settings file"}},
		"sport.fit":          {fitFile(t, 3, 1, record{12, 3, "Yoga"}), watch.PendingFile{What: "Activity profile: Yoga"}},
		"own-workout.fit":    {fitFile(t, 5, 65534, record{26, 8, "Intervals"}), watch.PendingFile{What: "Workout: Intervals", From: garminctl}},
		uuid + ".FIT":        {fitFile(t, 5, 65534, record{26, 8, "Long run"}, creator), watch.PendingFile{What: "Workout: Long run", From: connect}},
		uuid + "-1.FIT":      {fitFile(t, 5, 65534, record{26, 8, "Long run"}, creator), watch.PendingFile{What: "Workout: Long run", From: garminctl}},
		"course.fit":         {fitFile(t, 6, 1, record{31, 5, "Loop"}), watch.PendingFile{What: "Course: Loop"}},
		"nameless.fit":       {fitFile(t, 6, 1, record{31, 5, ""}), watch.PendingFile{What: "Course"}},
		"schedule.fit":       {fitFile(t, 7, 1), watch.PendingFile{What: "Workout schedule"}},
		"places.fit":         {fitFile(t, 8, 65534, places(12)...), watch.PendingFile{What: "Saved places: Place 1, Place 2, Place 3, Place 4, Place 5, Place 6, Place 7, Place 8, Place 9, Place 10, 2 more", From: garminctl}},
		"goals.fit":          {fitFile(t, 11, 1), watch.PendingFile{What: "Goals"}},
		"benchmark.fit":      {fitFile(t, 62, 1), watch.PendingFile{What: "FIT file of type 62, which the watch keeps in Garmin/Benchmark"}},
		"unknown.fit":        {fitFile(t, 99, 1), watch.PendingFile{What: "FIT file of type 99"}},
		"without-a-type.fit": {fit.NewBuilder(21217, true).Bytes(), watch.PendingFile{What: "FIT file"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dev, err := device.NewDirFS(waiting(t, map[string][]byte{name: tt.data}))
			if err != nil {
				t.Fatal(err)
			}

			sess := watchsession.New(dev)

			t.Cleanup(func() { _ = sess.Close() })

			got, err := pendingActions(nil).PendingFiles.Run(t.Context(), sess)
			if err != nil || len(got) != 1 || got[0].Path != "GARMIN/NewFiles/"+name || got[0].Modified == "" {
				t.Fatalf("%+v, %v", got, err)
			}

			got[0].Path, got[0].Size, got[0].Modified = "", 0, ""
			if !reflect.DeepEqual(got[0], tt.want) {
				t.Errorf("%+v, want %+v", got[0], tt.want)
			}
		})
	}
}

// Garmin Connect and garminctl write the same product and name files by UUID. A workout of
// garminctl lacks a message, a settings change is in its record, and its other files have the
// name that the user gave them.
func TestWhoMadeAWaitingFile(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		file string
		data []byte
		want string
	}{
		"own workout":                 {uuid + ".FIT", fitFile(t, 5, 65534), garminctl},
		"workout of Garmin Connect":   {uuid + ".FIT", fitFile(t, 5, 65534, record{49, 1, "synthetic"}), connect},
		"own settings":                {path.Base(ownChange), fitFile(t, 41, 65534), garminctl},
		"settings of Garmin Connect":  {uuid + ".FIT", fitFile(t, 41, 65534), connect},
		"places of Garmin Connect":    {uuid + ".FIT", fitFile(t, 8, 65534), connect},
		"own places, named by a UUID": {uuid + ".fit", fitFile(t, 8, 65534), garminctl},
		"settings of another program": {uuid + ".FIT", fitFile(t, 41, 1), ""},
		"places of another program":   {"places.fit", fitFile(t, 8, 1), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sess, _ := failingSession(t, waiting(t, map[string][]byte{tt.file: tt.data}), "", nil)

			got, err := pendingActions(nil).PendingFiles.Run(t.Context(), sess)
			if err != nil || len(got) != 1 || got[0].From != tt.want {
				t.Errorf("%+v, want it from %q (%v)", got, tt.want, err)
			}
		})
	}
}

// The files are compared in the order of the list, because each one counts from what the
// ones before it leave.
func TestSettingsChangesAreDescribedInTheOrderOfTheList(t *testing.T) {
	t.Parallel()

	change := fitFile(t, 41, 65534)
	sess, _ := failingSession(t, waiting(t, map[string][]byte{"1.fit": change, "2.fit": fitFile(t, 11, 1), "3.fit": change, "4.fit": change}), "", nil)

	got, err := pendingActions(nil).PendingFiles.Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	var changes []string
	for _, f := range got {
		changes = append(changes, f.Changes...)
	}

	if want := []string{"change of file 1", "change of file 2", "change of file 3"}; !slices.Equal(changes, want) {
		t.Fatalf("%q, want %q", changes, want)
	}
}

// What a file changes is not known then, and neither is who queued it.
func TestSettingsChangesThatCannotBeComparedSayWhy(t *testing.T) {
	t.Parallel()

	sess, _ := failingSession(t, waiting(t, map[string][]byte{uuid + ".FIT": fitFile(t, 41, 65534)}), "", nil)

	got, err := pendingActions(errors.New("synthetic failure")).PendingFiles.Run(t.Context(), sess)
	if err != nil || len(got) != 1 || got[0].What != "Settings changes that cannot be compared with the watch: synthetic failure" || got[0].From != "" || got[0].Changes != nil {
		t.Fatalf("%+v, %v", got, err)
	}
}

// failingWatch fails to read or to list path, the first time or always.
type failingWatch struct {
	device.Device
	path  string
	once  bool
	err   error
	reads int
}

func (d *failingWatch) List(ctx context.Context, path string) ([]device.Entry, error) {
	if path == d.path {
		if d.once {
			d.path = ""
		}

		return nil, d.err
	}

	return d.Device.List(ctx, path)
}

func (d *failingWatch) Read(ctx context.Context, path string) ([]byte, error) {
	d.reads++
	if path == d.path {
		return nil, d.err
	}

	return d.Device.Read(ctx, path)
}

func failingSession(t *testing.T, root, path string, err error) (*watchsession.Session, *failingWatch) {
	t.Helper()

	dir, openErr := device.NewDirFS(root)
	if openErr != nil {
		t.Fatal(openErr)
	}

	dev := &failingWatch{Device: dir, path: path, err: err}
	sess := watchsession.New(dev)

	t.Cleanup(func() { _ = sess.Close() })

	return sess, dev
}

// kinds are the files by their kind, sorted: a folder gives them in any order.
func kinds(files []watch.PendingFile) (out []string) {
	for _, f := range files {
		out = append(out, f.What)
	}

	slices.Sort(out)

	return out
}

func TestAWaitingFileThatCannotBeReadHidesNoOther(t *testing.T) {
	t.Parallel()

	root := waiting(t, map[string][]byte{"a.fit": fitFile(t, 11, 1), "b.fit": fitFile(t, 11, 1), "c.gpx": []byte("<gpx/>")})
	sess, _ := failingSession(t, root, "GARMIN/NewFiles/b.fit", errors.New("synthetic failure"))

	got, err := pendingActions(nil).PendingFiles.Run(t.Context(), sess)
	if want := []string{"FIT file that cannot be read: synthetic failure", "GPX file", "Goals"}; err != nil || !slices.Equal(kinds(got), want) {
		t.Fatalf("%q, want %q (%v)", kinds(got), want, err)
	}
}

func TestALostWatchEndsTheListOfWaitingFiles(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		lostAt   string
		settings error
	}{
		"at the folder":           {lostAt: "GARMIN/NewFiles"},
		"at the device file":      {lostAt: "GARMIN/GarminDevice.xml"},
		"at a waiting file":       {lostAt: "GARMIN/NewFiles/b.fit"},
		"while settings are read": {settings: device.ErrDisconnected},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := waiting(t, map[string][]byte{"a.fit": fitFile(t, 11, 1), "b.fit": fitFile(t, 41, 65534)})
			actions := pendingActions(tt.settings)

			sess, _ := failingSession(t, root, tt.lostAt, device.ErrDisconnected)
			if got, err := actions.PendingFiles.Run(t.Context(), sess); !errors.Is(err, device.ErrDisconnected) {
				t.Errorf("the files: %+v, %v", got, err)
			}

			sess, _ = failingSession(t, root, tt.lostAt, device.ErrDisconnected)
			if got, err := actions.Info.Run(t.Context(), sess); !errors.Is(err, device.ErrDisconnected) {
				t.Errorf("the watch: %+v, %v", got, err)
			}
		})
	}
}

func TestAWatchWithoutTheFolderHasNothingWaiting(t *testing.T) {
	t.Parallel()

	sess, _ := failingSession(t, testdump.Root(t), "", nil)

	if got, err := pendingActions(nil).PendingFiles.Run(t.Context(), sess); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("%#v, %v", got, err)
	}
}

func TestInfoReadsFilesOnlyWhenSomeWait(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		files map[string][]byte
		want  []string
		reads int // the device file, and the waiting one
	}{
		"nothing waits": {reads: 1},
		"one waits":     {files: map[string][]byte{"a.fit": fitFile(t, 11, 1)}, want: []string{"Goals"}, reads: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sess, dev := failingSession(t, waiting(t, tt.files), "", nil)

			got, err := pendingActions(nil).Info.Run(t.Context(), sess)
			if err != nil || got.PendingNewFiles != len(tt.want) || !slices.Equal(kinds(got.Pending), tt.want) || dev.reads != tt.reads {
				t.Fatalf("%+v after %d reads, %v", got, dev.reads, err)
			}
		})
	}
}

// "Nothing waits" would be wrong. The summary of the status goes without the number.
func TestInfoDoesNotPassOverAFolderThatCannotBeListed(t *testing.T) {
	t.Parallel()

	sess, _ := failingSession(t, waiting(t, nil), "GARMIN/NewFiles", device.ErrBusy)

	if got, err := pendingActions(nil).Info.Run(t.Context(), sess); !errors.Is(err, device.ErrBusy) {
		t.Errorf("%+v, %v", got, err)
	}

	if got, err := pendingActions(nil).Summary.Run(t.Context(), sess); err != nil || got.Model == "" {
		t.Errorf("%+v, %v", got, err)
	}
}

// The folder is listed for the number first, and then for the files.
func TestInfoCountsTheFilesItShows(t *testing.T) {
	t.Parallel()

	sess, dev := failingSession(t, waiting(t, map[string][]byte{"goals.fit": fitFile(t, 11, 1)}), "GARMIN/NewFiles", device.ErrBusy)
	dev.once = true

	if got, err := pendingActions(nil).Info.Run(t.Context(), sess); err != nil || got.PendingNewFiles != 1 || len(got.Pending) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
}
