package navigation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func session(t *testing.T, root string) *watchsession.Session {
	t.Helper()

	fs, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = fs.Close() })

	return watchsession.New(fs)
}

// withCourses declares a course folder in the fixture device XML and adds
// one course from Connect.
func withCourses(t *testing.T, root string) {
	t.Helper()

	testdump.NavigationCourseInput(t, root)

	dir := filepath.Join(root, "GARMIN", "Courses")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "lake.fit"), testdump.NavigationFIT(t, 6, 1, 65534, 31, []string{"Lake loop"}), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestListAction(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	withCourses(t, root)

	// Input folders also hold FIT files of other types, such as a Connect
	// TrueUp file in NewFiles; they are neither courses nor locations.
	for _, dir := range []string{"Courses", "Location"} {
		other := testdump.NavigationFIT(t, 4, 1, 65534, 20, nil)
		if err := os.WriteFile(filepath.Join(root, "GARMIN", dir, "other.fit"), other, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	lib, err := (ListAction{}).Run(t.Context(), session(t, root))
	if err != nil {
		t.Fatal(err)
	}

	if lib.GPXInput != "Garmin/NewFiles" || len(lib.Waiting) != 1 || lib.Waiting[0].Path != "Garmin/NewFiles/"+testdump.NavigationWaiting {
		t.Fatalf("waiting = %q %+v", lib.GPXInput, lib.Waiting)
	}

	if len(lib.Courses) != 1 || lib.Courses[0].Name != "Lake loop" || lib.Courses[0].Origin != OriginConnect {
		t.Fatalf("courses = %+v", lib.Courses)
	}

	if len(lib.Locations) != 1 || lib.Locations[0].Origin != OriginWatch || strings.Join(lib.Locations[0].Names, ",") != "Fixture home,Fixture trailhead" {
		t.Fatalf("locations = %+v", lib.Locations)
	}
}

// failingReads fails to read the files whose path contains part.
type failingReads struct {
	device.Device

	part string
	err  error
}

func (d failingReads) Read(ctx context.Context, p string) ([]byte, error) {
	if strings.Contains(p, d.part) {
		return nil, d.err
	}

	return d.Device.Read(ctx, p)
}

func TestListKeepsAnUnreadableFileButReportsALostWatch(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	withCourses(t, root)

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	for _, folder := range []string{"/Courses/", "/Location/"} {
		lib, err := (ListAction{}).Run(t.Context(), watchsession.New(failingReads{dev, folder, device.ErrBusy}))
		if err != nil || len(lib.Courses) != 1 || len(lib.Locations) != 1 {
			t.Errorf("%s cannot be read: %+v, %v", folder, lib, err)
		}

		if lib, err := (ListAction{}).Run(t.Context(), watchsession.New(failingReads{dev, folder, device.ErrDisconnected})); !errors.Is(err, device.ErrDisconnected) {
			t.Errorf("%s of a lost watch: %+v, %v", folder, lib, err)
		}
	}
}

func TestSendGPXNeverOverwrites(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	sess := session(t, root)

	first, err := (SendGPXAction{}).Run(t.Context(), sess, "Waiting.GPX", []byte(testdump.NavigationGPX))
	if err != nil {
		t.Fatal(err)
	}

	if first.Path != "Garmin/NewFiles/Waiting_2.gpx" || first.Tracks != 1 || first.Bytes != len(testdump.NavigationGPX) {
		t.Fatalf("sent = %+v", first)
	}

	got, err := os.ReadFile(filepath.Join(root, "GARMIN", "NewFiles", "Waiting_2.gpx")) //nolint:gosec // fixture under the test's temp dir
	if err != nil || string(got) != testdump.NavigationGPX {
		t.Fatalf("written = %q, %v", got, err)
	}

	if _, err := (SendGPXAction{}).Run(t.Context(), sess, "bad.gpx", []byte(`<gpx/>`)); err == nil {
		t.Fatal("a GPX without points was written")
	}
}

func TestSendGPXNeedsDeclaredInput(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	xmlPath := filepath.Join(root, "GARMIN", "GarminDevice.xml")

	data, err := os.ReadFile(xmlPath) //nolint:gosec // fixture under the test's temp dir
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(xmlPath, bytes.ReplaceAll(data, []byte("<Name>GPSData</Name>"), []byte("<Name>NoGPS</Name>")), 0o600); err != nil { //nolint:gosec // fixture under the test's temp dir
		t.Fatal(err)
	}

	if _, err := (SendGPXAction{}).Run(t.Context(), session(t, root), "a.gpx", []byte(testdump.NavigationGPX)); err != ErrNoGPXInput { //nolint:errorlint // the action returns the sentinel itself
		t.Fatalf("error = %v", err)
	}
}

func TestRemoveAction(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	sess := session(t, root)
	p := "Garmin/NewFiles/" + testdump.NavigationWaiting

	if _, err := New().Remove.Run(t.Context(), sess, "GARMIN/Settings/Settings.fit", 1); err == nil {
		t.Fatal("an unlisted file was removed")
	}

	if _, err := New().Remove.Run(t.Context(), sess, p, 1); err == nil || !strings.Contains(err.Error(), "list again") {
		t.Fatalf("size mismatch: %v", err)
	}

	r, err := New().Remove.Run(t.Context(), sess, p, int64(len(testdump.NavigationGPX)))
	if err != nil {
		t.Fatal(err)
	}

	if r.What != "GPX file waiting for the watch" {
		t.Fatalf("removed = %+v", r)
	}

	if _, err := os.Stat(filepath.Join(root, "GARMIN", "NewFiles", testdump.NavigationWaiting)); !os.IsNotExist(err) {
		t.Fatalf("file still there: %v", err)
	}

	loc, err := New().Remove.Preview(t.Context(), sess, "Garmin/Location/"+testdump.NavigationLocations)
	if err != nil || !strings.Contains(loc.What, "2 locations") {
		t.Fatalf("locations preview = %+v, %v", loc, err)
	}
}

func TestSendGPXRefusesAFullFolder(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)

	for i := range maxCopies {
		name := "a.gpx"
		if i > 0 {
			name = fmt.Sprintf("a_%d.gpx", i+1)
		}

		if err := os.WriteFile(filepath.Join(root, "GARMIN", "NewFiles", name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	_, err := New().SendGPX.Run(t.Context(), session(t, root), "a.gpx", []byte(testdump.NavigationGPX))
	if refusal, ok := errors.AsType[*RefusalError](err); !ok || refusal.Reason != Conflict {
		t.Fatalf("error = %v", err)
	}
}
