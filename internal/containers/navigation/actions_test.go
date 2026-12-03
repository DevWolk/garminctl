package navigation

import (
	"bytes"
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

	xmlPath := filepath.Join(root, "GARMIN", "GarminDevice.xml")

	data, err := os.ReadFile(xmlPath) //nolint:gosec // fixture under the test's temp dir
	if err != nil {
		t.Fatal(err)
	}

	course := `<DataType><Name>FIT_TYPE_6</Name><File><Location><Path>Garmin/Courses</Path><FileExtension>FIT</FileExtension></Location><TransferDirection>InputOutput</TransferDirection></File></DataType>`
	data = bytes.Replace(data, []byte("<DataType>"), []byte(course+"<DataType>"), 1)

	if err := os.WriteFile(xmlPath, data, 0o600); err != nil { //nolint:gosec // fixture under the test's temp dir
		t.Fatal(err)
	}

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

	if _, err := (RemoveAction{}).Run(t.Context(), sess, "GARMIN/Settings/Settings.fit", 1); err == nil {
		t.Fatal("an unlisted file was removed")
	}

	if _, err := (RemoveAction{}).Run(t.Context(), sess, p, 1); err == nil || !strings.Contains(err.Error(), "list again") {
		t.Fatalf("size mismatch: %v", err)
	}

	r, err := (RemoveAction{}).Run(t.Context(), sess, p, int64(len(testdump.NavigationGPX)))
	if err != nil {
		t.Fatal(err)
	}

	if r.What != "GPX file waiting for the watch" {
		t.Fatalf("removed = %+v", r)
	}

	if _, err := os.Stat(filepath.Join(root, "GARMIN", "NewFiles", testdump.NavigationWaiting)); !os.IsNotExist(err) {
		t.Fatalf("file still there: %v", err)
	}

	loc, err := (RemoveAction{}).Preview(t.Context(), sess, "Garmin/Location/"+testdump.NavigationLocations)
	if err != nil || !strings.Contains(loc.What, "2 locations") {
		t.Fatalf("locations preview = %+v, %v", loc, err)
	}
}
