package upkeep

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func session(t *testing.T, dev device.Device) *watchsession.Session {
	t.Helper()
	t.Cleanup(func() { _ = dev.Close() })

	return watchsession.New(dev)
}

// managed lends the watches out one after another, each on a connection of its own.
func managed(t *testing.T, watches ...device.Device) *watchsession.Manager {
	t.Helper()

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) {
		next := watches[0]
		watches = watches[1:]

		return next, nil
	})

	t.Cleanup(func() { _ = watch.Close(context.WithoutCancel(t.Context())) })

	return watch
}

func dirFS(t *testing.T, root string) device.Device {
	t.Helper()

	fs, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	return fs
}

// hiddenFS serves GARMIN/RemoteSW through the hidden-file calls only, as
// a watch that hides the folder's files from the ordinary listing.
type hiddenFS struct {
	device.Device

	calls []string
}

func (h *hiddenFS) ListHidden(ctx context.Context, dir string) ([]device.Entry, error) {
	h.calls = append(h.calls, "list")
	return h.Device.List(ctx, dir)
}

func (h *hiddenFS) ReadHidden(ctx context.Context, dir, name string) ([]byte, error) {
	h.calls = append(h.calls, "read "+name)
	return h.Read(ctx, dir+"/"+name)
}

func (h *hiddenFS) WriteHidden(ctx context.Context, dir, name string, data []byte) error {
	h.calls = append(h.calls, "write "+name)
	return h.Write(ctx, dir+"/"+name, data)
}

func (h *hiddenFS) DeleteHidden(ctx context.Context, dir, name string) error {
	h.calls = append(h.calls, "delete "+name)
	return h.Delete(ctx, dir+"/"+name)
}

func (h *hiddenFS) List(ctx context.Context, dir string) ([]device.Entry, error) {
	if strings.EqualFold(dir, remoteSWDir) {
		return nil, nil
	}

	return h.Device.List(ctx, dir)
}

func TestCrashesMergesAndOmitsUnitData(t *testing.T) {
	t.Parallel()

	r, err := (CrashesAction{}).Run(t.Context(), session(t, dirFS(t, testdump.UpkeepRoot(t))))
	if err != nil {
		t.Fatal(err)
	}

	want := []Crash{
		{Time: "2025-11-25T19:46:40Z", Cause: "Assert", SoftwareVersion: "12.34", Count: 2},
		{Time: "2025-11-24T16:00:20Z", Cause: "RTL Trap", SoftwareVersion: "12.34", Count: 2},
		{Time: "2025-10-09T08:53:20Z", Cause: "Abnormal Powerdown", SoftwareVersion: "12.30", Count: 1},
	}

	if len(r.Crashes) != len(want) {
		t.Fatalf("crashes = %+v", r.Crashes)
	}

	for i := range want {
		if r.Crashes[i] != want[i] {
			t.Errorf("crash %d = %+v, want %+v", i, r.Crashes[i], want[i])
		}
	}

	kinds := map[string]int{}
	for _, f := range r.Files {
		kinds[f.Kind]++
	}

	if kinds[kindCrashLog] != 2 || kinds[kindDump] != 3 || kinds[kindOther] != 1 {
		t.Fatalf("files = %+v", r.Files)
	}
}

func TestParseErrLogRefusesOtherShapes(t *testing.T) {
	t.Parallel()

	if _, err := parseErrLog([]byte(`{"error_cause":"x"}`)); err == nil {
		t.Fatal("an object was accepted")
	}

	if got, err := parseErrLog([]byte(" \n")); err != nil || len(got) != 0 {
		t.Fatalf("empty log = %+v, %v", got, err)
	}

	got, err := parseErrLog([]byte(`[{"ms_since_epoch":12345}]`))
	if err != nil || got[0].Cause != "unknown" || got[0].Time != "" {
		t.Fatalf("entry = %+v, %v", got, err)
	}
}

func TestStorageByKind(t *testing.T) {
	t.Parallel()

	st, err := (StorageAction{}).Run(t.Context(), session(t, dirFS(t, testdump.UpkeepRoot(t))))
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]int64{}
	for _, k := range st.Kinds {
		got[k.Kind] = k.Bytes
	}

	logs := int64(len(testdump.UpkeepErrLog) + len(testdump.UpkeepErrBak) + len("other") + 6000)
	if got[KindActivities] != testdump.UpkeepActivityBytes || got[KindLogs] != logs {
		t.Fatalf("kinds = %+v, want activities %d and logs %d", st.Kinds, testdump.UpkeepActivityBytes, logs)
	}

	if st.RemovableBytes != 3000 || len(st.Dumps) != 3 || !st.Dumps[0].Newest || st.Dumps[0].Removable {
		t.Fatalf("dumps = %+v, removable %d", st.Dumps, st.RemovableBytes)
	}

	if !strings.Contains(strings.Join(st.Notes, " "), "no capacity") {
		t.Fatalf("notes = %q", st.Notes)
	}
}

func TestKindOf(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"FIT_TYPE_4": KindActivities, "IQWatchApps": KindApps, "MEDIA_TRACK": KindMusic, "ULFLogs": KindLogs,
		"FIT_TYPE_6": KindCourses, "EphemerisData": KindUpdates, "MapData": KindMaps, "FIT_TYPE_59": "",
	} {
		if got := kindOf(in); got != want {
			t.Errorf("kindOf(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestDumpsWithUnreliableTimesOfferNothing(t *testing.T) {
	t.Parallel()

	root := testdump.UpkeepRoot(t)
	same := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	for _, name := range testdump.UpkeepDumps[:2] {
		if err := os.Chtimes(filepath.Join(root, "GARMIN", "Debug", "dump", name), same, same); err != nil {
			t.Fatal(err)
		}
	}

	d, err := (FreeSpaceAction{}).Preview(t.Context(), session(t, dirFS(t, root)))
	if err != nil {
		t.Fatal(err)
	}

	if d.RemovableBytes != 0 || len(d.Notes) != 1 {
		t.Fatalf("dumps = %+v", d)
	}

	for _, x := range d.Dumps {
		if x.Removable || x.Newest {
			t.Fatalf("dump offered: %+v", x)
		}
	}
}

func TestFreeSpaceCopiesBeforeRemoving(t *testing.T) {
	t.Parallel()

	root := testdump.UpkeepRoot(t)
	cache := t.TempDir()
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	freed, err := (FreeSpaceAction{cache: CacheDir(cache), now: func() time.Time { return at }}).Run(t.Context(), session(t, dirFS(t, root)))
	if err != nil {
		t.Fatal(err)
	}

	if freed.FreedBytes != 3000 || len(freed.Removed) != 2 || len(freed.Kept) != 1 || freed.Kept[0].Path != "Garmin/Debug/dump/RAM.zip" {
		t.Fatalf("freed = %+v", freed)
	}

	for i, name := range testdump.UpkeepDumps {
		_, onWatch := os.Stat(filepath.Join(root, "GARMIN", "Debug", "dump", name))
		copied, copyErr := os.ReadFile(filepath.Join(cache, "dumps", "20261202-100000", "dump_"+name))

		if i == 0 && (onWatch != nil || copyErr == nil) {
			t.Fatalf("newest dump: on watch %v, copy %v", onWatch, copyErr)
		}

		if i > 0 && (onWatch == nil || len(copied) != testdump.UpkeepDumpSizes[i]) {
			t.Fatalf("%s: on watch %v, copy %d bytes %v", name, onWatch, len(copied), copyErr)
		}
	}
}

func satelliteTest(t *testing.T, tr http.RoundTripper, now time.Time) satelliteService {
	t.Helper()

	return satelliteService{client: &http.Client{Transport: tr}, stateDir: t.TempDir(), now: func() time.Time { return now }, turn: make(chan struct{}, 1)}
}

func TestSatelliteCPEUpdateThroughHiddenCalls(t *testing.T) {
	t.Parallel()

	root := testdump.UpkeepRoot(t)
	dev := &hiddenFS{Device: dirFS(t, root)}
	watch := managed(t, dev)
	requests := 0
	cfg := satelliteTest(t, testdump.SatelliteTransport{TB: t, Requests: &requests}, time.Now())

	st, err := watch.Use(t.Context(), SatelliteStatusAction{service: cfg}.Run)
	if err != nil || st.Kind != SatelliteCPE || strings.Join(st.Updatable, ",") != cpeName {
		t.Fatalf("status = %+v, %v", st, err)
	}

	up, err := (SatelliteUpdateAction{service: cfg, watch: watch}).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(up.Files) != 1 || !up.Files[0].Changed || up.Files[0].Source != fromDownload {
		t.Fatalf("update = %+v", up)
	}

	got, err := os.ReadFile(filepath.Join(root, "GARMIN", "RemoteSW", cpeName))
	if err != nil || string(got) != string(testdump.UpkeepCPE(2)) {
		t.Fatalf("CPE.BIN = %d bytes, %v", len(got), err)
	}

	if !strings.Contains(strings.Join(dev.calls, ","), "write CPE.BIN,read CPE.BIN") {
		t.Fatalf("calls = %q", dev.calls)
	}

	again, err := (SatelliteUpdateAction{service: cfg, watch: watch}).Run(t.Context())
	if err != nil || again.Files[0].Changed || again.Files[0].Source != fromCache || requests != 1 {
		t.Fatalf("second update = %+v, %v after %d requests", again, err, requests)
	}
}

func TestSatelliteDataThatCouldNotBeKeptDoNotCountAsFresh(t *testing.T) {
	t.Parallel()

	satellites := satelliteTest(t, testdump.SatelliteTransport{TB: t}, time.Now())
	if err := os.MkdirAll(filepath.Join(satellites.stateDir, cpeName, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}

	_, err := (SatelliteUpdateAction{service: satellites, watch: managed(t, dirFS(t, testdump.UpkeepRoot(t)))}).Run(t.Context())
	if state := loadState(satellites.stateDir); err == nil || len(state.Expires) != 0 {
		t.Fatalf("error=%v state=%+v", err, state)
	}
}

func TestSatelliteGPEReplacesEveryCopy(t *testing.T) {
	t.Parallel()

	root := testdump.UpkeepRoot(t)
	dir := filepath.Join(root, "GARMIN", "RemoteSW")

	if err := os.Remove(filepath.Join(dir, cpeName)); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "gpes.bin"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	up, err := (SatelliteUpdateAction{service: satelliteTest(t, testdump.SatelliteTransport{TB: t}, time.Now()), watch: managed(t, dirFS(t, root))}).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if up.Kind != SatelliteRXNetworks || len(up.Files) != 1 || up.Files[0].Name != gpesName || !up.Files[0].Changed {
		t.Fatalf("update = %+v", up)
	}

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != gpesName {
		t.Fatalf("folder = %v, %v", entries, err)
	}
}

// duringDownload does something else before the service answers.
type duringDownload struct {
	next http.RoundTripper
	do   func(context.Context) error
}

func (d duringDownload) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), testdump.Patience)
	defer cancel()

	if err := d.do(ctx); err != nil {
		return nil, err
	}

	return d.next.RoundTrip(req)
}

// A download can take two minutes, and others use the watch meanwhile. They may also
// delete the file, and the update does not bring it back.
func TestTheWatchIsFreeDuringASatelliteDownload(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		other   func(context.Context, *watchsession.Session) (any, error)
		refused refusal.Kind
	}{
		{name: "read", other: func(ctx context.Context, sess *watchsession.Session) (any, error) { return sess.Stat(ctx, remoteSWDir) }},
		{name: "deleted", other: func(ctx context.Context, sess *watchsession.Session) (any, error) {
			return nil, sess.DeleteFile(ctx, remoteSWDir+"/"+gpeName)
		}, refused: refusal.Missing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := gpeRoot(t, gpeName, []byte("old"))
			watch := managed(t, dirFS(t, root))
			service := duringDownload{next: testdump.SatelliteTransport{TB: t}, do: func(ctx context.Context) error {
				_, err := watch.Use(ctx, tt.other)
				return err
			}}

			up, err := (SatelliteUpdateAction{service: satelliteTest(t, service, time.Now()), watch: watch}).Run(t.Context())
			if refusal.KindOf(err) != tt.refused || (err == nil) != (tt.refused == 0) {
				t.Fatalf("update = %+v, %v", up, err)
			}

			data, err := os.ReadFile(filepath.Join(root, "GARMIN", "RemoteSW", gpeName))
			if updated := err == nil && string(data) != "old"; updated != (tt.refused == 0) {
				t.Fatalf("the watch holds %d bytes, %v", len(data), err)
			}
		})
	}
}

// Two updates at once read and keep the same copies and limits, so they take turns.
func TestTheSecondSatelliteUpdateWaitsForTheFirst(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var (
			update   SatelliteUpdateAction
			requests int
		)

		second := make(chan error, 1)
		service := duringDownload{next: testdump.SatelliteTransport{TB: t}, do: func(context.Context) error {
			requests++
			if requests > 1 {
				return nil
			}

			go func() {
				_, err := update.Run(t.Context())
				second <- err
			}()

			synctest.Wait() // the other update has gone as far as it can

			return nil
		}}
		update = SatelliteUpdateAction{service: satelliteTest(t, service, time.Now()), watch: managed(t, dirFS(t, gpeRoot(t, gpeName, []byte("old"))))}

		_, err := update.Run(t.Context())
		if secondErr := <-second; err != nil || secondErr != nil || requests != 1 {
			t.Fatalf("%d requests, errors %v and %v", requests, err, secondErr)
		}
	})
}

func TestSatelliteDataGoesOnlyToTheWatchThatAskedForIt(t *testing.T) {
	t.Parallel()

	roots := []string{gpeRoot(t, gpeName, []byte("old")), gpeRoot(t, gpeName, []byte("old"))}
	watch := managed(t, dirFS(t, roots[0]), dirFS(t, roots[1]))
	service := duringDownload{next: testdump.SatelliteTransport{TB: t}, do: func(ctx context.Context) error {
		watch.Drop()

		_, err := watch.Connect(ctx)

		return err
	}}

	if _, err := (SatelliteUpdateAction{service: satelliteTest(t, service, time.Now()), watch: watch}).Run(t.Context()); !errors.Is(err, watchsession.ErrSessionChanged) {
		t.Fatalf("error = %v", err)
	}

	for i, root := range roots {
		if got, err := os.ReadFile(filepath.Join(root, "GARMIN", "RemoteSW", gpeName)); err != nil || string(got) != "old" {
			t.Errorf("watch %d holds %d bytes, %v; want the old file", i+1, len(got), err)
		}
	}
}

// cancelOnDelete ends the caller's context once a file is deleted.
type cancelOnDelete struct {
	device.Device

	cancel context.CancelFunc
}

func (d *cancelOnDelete) Delete(ctx context.Context, p string) error {
	defer d.cancel()

	return d.Device.Delete(ctx, p)
}

func TestSatelliteUpdateFinishesAReplaceItStarted(t *testing.T) {
	t.Parallel()

	root := gpeRoot(t, gpesName, []byte("old"))
	ctx, cancel := context.WithCancel(t.Context())
	watch := managed(t, &cancelOnDelete{Device: dirFS(t, root), cancel: cancel})

	up, err := (SatelliteUpdateAction{service: satelliteTest(t, testdump.SatelliteTransport{TB: t}, time.Now()), watch: watch}).Run(ctx)
	if err != nil || len(up.Files) != 1 || !up.Files[0].Changed {
		t.Fatalf("update = %+v, %v", up, err)
	}

	got, err := os.ReadFile(filepath.Join(root, "GARMIN", "RemoteSW", gpesName))
	if err != nil || len(got) != up.Files[0].Bytes {
		t.Fatalf("%s holds %d bytes, want %d: %v", gpesName, len(got), up.Files[0].Bytes, err)
	}
}

// cancelOnRead ends the caller's context while a file is read.
type cancelOnRead struct {
	device.Device

	cancel context.CancelFunc
}

func (d *cancelOnRead) Read(ctx context.Context, p string) ([]byte, error) {
	if path.Base(p) == gpesName {
		d.cancel()
	}

	return d.Device.Read(ctx, p)
}

func TestSatelliteUpdateChangesNothingWhenTheCallerLeftBefore(t *testing.T) {
	t.Parallel()

	root := gpeRoot(t, gpesName, []byte("old"))
	ctx, cancel := context.WithCancel(t.Context())
	watch := managed(t, &cancelOnRead{Device: dirFS(t, root), cancel: cancel})

	_, err := (SatelliteUpdateAction{service: satelliteTest(t, testdump.SatelliteTransport{TB: t}, time.Now()), watch: watch}).Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "GARMIN", "RemoteSW", gpesName))
	if err != nil || string(got) != "old" {
		t.Fatalf("%s holds %q, %v", gpesName, got, err)
	}
}

// gpeRoot is a watch whose satellite folder holds only the given file.
func gpeRoot(t *testing.T, name string, data []byte) string {
	t.Helper()

	root := testdump.UpkeepRoot(t)
	dir := filepath.Join(root, "GARMIN", "RemoteSW")

	if err := errors.Join(os.Remove(filepath.Join(dir, cpeName)), os.WriteFile(filepath.Join(dir, name), data, 0o600)); err != nil {
		t.Fatal(err)
	}

	return root
}

func unpacked(t *testing.T, packed []byte) []byte {
	t.Helper()

	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}

	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

// The watch holds the gzip it was given or, once it took the file in, the
// unpacked data. GPE.bin covers seven days, GPES.bin twelve hours.
func TestSatelliteStatusDatesTheFile(t *testing.T) {
	t.Parallel()

	packed := testdump.UpkeepGPE(t, 64<<10)
	created := time.Unix(1, 0) // in the fixture's header
	week, halfDay := created.Add(7*24*time.Hour), created.Add(12*time.Hour)

	const stamp, undated = "1970-01-01T00:00:01Z", "could not be read"

	for _, tc := range []struct {
		name string
		data []byte
		now  time.Time
		want SatelliteFile
		note string
	}{
		{name: "packed, last moment", data: packed, now: week, want: SatelliteFile{Name: gpeName, Created: stamp}},
		{name: "unpacked, out of date", data: unpacked(t, packed), now: week.Add(time.Second), want: SatelliteFile{Name: gpeName, Created: stamp, Outdated: true}},
		{name: "short data, last moment", data: packed, now: halfDay, want: SatelliteFile{Name: gpesName, Created: stamp}},
		{name: "short data, out of date", data: packed, now: halfDay.Add(time.Second), want: SatelliteFile{Name: gpesName, Created: stamp, Outdated: true}},
		{name: "not a GPE file", data: []byte("old"), now: week, want: SatelliteFile{Name: gpeName}, note: undated},
		{name: "cut short", data: packed[:12], now: week, want: SatelliteFile{Name: gpeName}, note: undated},
		{name: "too large to be one", data: append(unpacked(t, packed), make([]byte, maxGPE)...), now: week, want: SatelliteFile{Name: gpeName}, note: undated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dev := &hiddenFS{Device: dirFS(t, gpeRoot(t, tc.want.Name, tc.data))}

			st, err := (SatelliteStatusAction{service: satelliteTest(t, testdump.SatelliteTransport{TB: t}, tc.now)}).Run(t.Context(), session(t, dev))

			tc.want.Size = int64(len(tc.data))
			if err != nil || len(st.Files) != 1 || st.Files[0] != tc.want {
				t.Fatalf("status=%+v error=%v, want %+v", st, err, tc.want)
			}

			if strings.Contains(st.Note, undated) != (tc.note != "") {
				t.Fatalf("note=%q", st.Note)
			}
		})
	}
}

// failingRead lists the hidden folder and fails to read from it.
type failingRead struct {
	*hiddenFS

	err error
}

func (f failingRead) ReadHidden(context.Context, string, string) ([]byte, error) { return nil, f.err }

// The caller drops a lost watch only when it is told about it.
func TestSatelliteStatusReportsALostWatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		err  error
		lost bool
	}{{"unplugged", device.ErrDisconnected, true}, {"cancelled", context.Canceled, true}, {"busy", device.ErrBusy, false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dev := failingRead{&hiddenFS{Device: dirFS(t, gpeRoot(t, gpeName, testdump.UpkeepGPE(t, 64<<10)))}, tc.err}

			st, err := (SatelliteStatusAction{service: satelliteTest(t, testdump.SatelliteTransport{TB: t}, time.Now())}).Run(t.Context(), session(t, dev))
			if errors.Is(err, tc.err) != tc.lost || (st == nil) != tc.lost {
				t.Fatalf("status=%+v error=%v", st, err)
			}
		})
	}
}

// Once the watch has unpacked the file, the same data must not be written again.
func TestSatelliteUpdateKnowsTheUnpackedFile(t *testing.T) {
	t.Parallel()

	served := testdump.UpkeepGPE(t, 64<<10)
	dev := &hiddenFS{Device: dirFS(t, gpeRoot(t, gpeName, unpacked(t, served)))}

	written, err := writeSatellite(t.Context(), session(t, dev), gpeName, served)
	if err != nil || written.Changed || slices.ContainsFunc(dev.calls, func(call string) bool { return strings.HasPrefix(call, "write") || strings.HasPrefix(call, "delete") }) {
		t.Fatalf("written=%+v error=%v calls=%q", written, err, dev.calls)
	}
}

func TestSatelliteHonoursRetryAfter(t *testing.T) {
	t.Parallel()

	watch := managed(t, dirFS(t, testdump.UpkeepRoot(t)))
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	requests := 0
	cfg := satelliteTest(t, testdump.SatelliteTransport{TB: t, Limited: true, Requests: &requests}, now)

	if _, err := (SatelliteUpdateAction{service: cfg, watch: watch}).Run(t.Context()); err == nil || !strings.HasSuffix(err.Error(), " until "+now.Add(2*time.Minute).Local().Format("2006-01-02 15:04")) {
		t.Fatalf("limited: %v", err)
	}

	if _, err := (SatelliteUpdateAction{service: cfg, watch: watch}).Run(t.Context()); err == nil || requests != 1 {
		t.Fatalf("second call: %v after %d requests", err, requests)
	}

	st, err := watch.Use(t.Context(), SatelliteStatusAction{service: cfg}.Run)
	if err != nil || st.BlockedUntil != "2026-12-02T10:02:00Z" {
		t.Fatalf("status = %+v, %v", st, err)
	}
}

func TestSatelliteRefusedCPE(t *testing.T) {
	t.Parallel()

	root := testdump.UpkeepRoot(t)
	if err := os.WriteFile(filepath.Join(root, "GARMIN", "RemoteSW", cpeBadName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := satelliteTest(t, testdump.SatelliteTransport{TB: t}, time.Now())
	if _, err := (SatelliteUpdateAction{service: cfg, watch: managed(t, dirFS(t, root))}).Run(t.Context()); err == nil || !strings.Contains(err.Error(), "CPE_BAD") {
		t.Fatalf("refused CPE: %v", err)
	}
}

func TestSatelliteChecks(t *testing.T) {
	t.Parallel()

	short := testdump.UpkeepCPE(1)[:26*2048]
	if checkCPE(short) == nil || checkCPE(append(testdump.UpkeepCPE(1), 0)) == nil {
		t.Fatal("a CPE of the wrong size was accepted")
	}

	bad := testdump.UpkeepCPE(1)
	bad[0] = 0

	if checkCPE(bad) == nil {
		t.Fatal("a CPE without its signature was accepted")
	}

	if checkGPE(4<<10, 64<<10)(testdump.UpkeepGPE(t, 128<<10)) == nil || checkGPE(4<<10, 64<<10)([]byte("plain")) == nil {
		t.Fatal("a GPES of the wrong size or format was accepted")
	}

	if retryAfter("", time.Now()) != time.Hour || retryAfter("30", time.Now()) != 30*time.Second || maxAge("no-cache, max-age=60") != time.Minute {
		t.Fatal("header parsing")
	}
}
