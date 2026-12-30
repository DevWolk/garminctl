package navigation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

var courseTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// courseRows encodes a GPX file as a course and lists its messages by
// profile name with their raw values.
func courseRows(t *testing.T, gpx string) (*course, []string) {
	t.Helper()

	c, err := parseCourse(t.Context(), []byte(gpx), "fallback")
	if err != nil {
		t.Fatal(err)
	}

	data, err := c.fit(courseTime, 7)
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	start := int64(fit.Timestamp(courseTime))

	var rows []string

	for _, m := range fit.MustProfile().Describe(f) {
		row := []string{m.Name}

		for _, v := range m.Fields {
			raw := fmt.Sprint(v.Raw)
			if n, ok := v.Raw.(uint64); ok && int64(n) >= start { //nolint:gosec // fixture timestamps are small
				raw = "T+" + strconv.FormatInt(int64(n)-start, 10) //nolint:gosec // fixture timestamps are small
			}

			row = append(row, v.Name+"="+raw)
		}

		rows = append(rows, strings.Join(row, " "))
	}

	return c, rows
}

const courseTrack = `<gpx version="1.1"><metadata><name>File name</name></metadata>
<wpt lat="0.0005" lon="0.0002"><name>Spring</name></wpt><wpt lat="1" lon="1"><name>Far hut</name></wpt><wpt lat="0" lon="0"/>
<rte><name>Unused route</name><rtept lat="5" lon="5"/><rtept lat="6" lon="6"/></rte>
<trk><name> Ridge
 </name><trkseg><trkpt lat="0" lon="0"><ele>100.1</ele></trkpt><trkpt lat="0.001" lon="0"><ele>-600</ele></trkpt></trkseg>
<trkseg><trkpt lat="0.002" lon="0"><ele/></trkpt></trkseg></trk></gpx>`

// TestCourseFromTrack pins the whole file: 0.001 degrees north are 111.195
// m or 11930 semicircles, 37 s at the even pace.
func TestCourseFromTrack(t *testing.T) {
	t.Parallel()

	c, got := courseRows(t, courseTrack)

	want := []string{
		"fileId type=6 manufacturer=255 product=0 serialNumber=7 timeCreated=T+0",
		"course name=Ridge",
		"lap timestamp=T+0 startTime=T+0 startPositionLat=0 startPositionLong=0 endPositionLat=23861 endPositionLong=0 totalElapsedTime=74000 totalTimerTime=74000 totalDistance=22239",
		"event timestamp=T+0 event=0 eventType=0",
		"record timestamp=T+0 positionLat=0 positionLong=0 distance=0 altitude=3001",
		"record timestamp=T+37 positionLat=11930 positionLong=0 distance=11120 altitude=<nil>",
		"record timestamp=T+74 positionLat=23861 positionLong=0 distance=22239 altitude=<nil>",
		"coursePoint messageIndex=0 timestamp=T+0 positionLat=0 positionLong=0 distance=0 type=0 name=Waypoint",
		"coursePoint messageIndex=1 timestamp=T+19 positionLat=5965 positionLong=2386 distance=5560 type=0 name=Spring",
		"event timestamp=T+74 event=0 eventType=4",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("messages:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if !reflect.DeepEqual(c.leftOut, []string{"Far hut"}) {
		t.Fatalf("left out %q", c.leftOut)
	}
}

func TestCourseFromRouteAcrossTheDateLine(t *testing.T) {
	t.Parallel()

	c, got := courseRows(t, `<gpx><wpt lat="0.0001" lon="-179.9995"><name>Buoy</name></wpt>
<rte><rtept lat="0" lon="179.999"><name>Turn</name></rtept><rtept lat="0" lon="180"/><rtept lat="0" lon="-179.999"><name>End</name></rtept></rte></gpx>`)

	if c.name != "fallback" || math.Abs(c.length()-222.39) > 0.01 {
		t.Fatalf("course %q is %.2f m long", c.name, c.length())
	}

	var records, stops []string

	for _, row := range got {
		if strings.HasPrefix(row, "record ") {
			records = append(records, row)
		}

		if strings.HasPrefix(row, "coursePoint ") {
			stops = append(stops, row[strings.LastIndex(row, "distance="):])
		}
	}

	wantRecords := []string{
		"record timestamp=T+0 positionLat=0 positionLong=2147471718 distance=0 altitude=<nil>",
		"record timestamp=T+37 positionLat=0 positionLong=-2147483648 distance=11120 altitude=<nil>",
		"record timestamp=T+74 positionLat=0 positionLong=-2147471718 distance=22239 altitude=<nil>",
	}
	wantStops := []string{"distance=0 type=0 name=Turn", "distance=16679 type=0 name=Buoy", "distance=22239 type=0 name=End"}

	if !slices.Equal(records, wantRecords) || !slices.Equal(stops, wantStops) {
		t.Fatalf("records %q\nstops %q", records, stops)
	}
}

// TestCourseReach takes waypoints up to 50 m from the path, also where a degree
// of longitude is half as long as at the equator, and past its end.
func TestCourseReach(t *testing.T) {
	t.Parallel()

	c, _ := courseRows(t, `<gpx>
<wpt lat="60.005" lon="10.00088"><name>49 m east</name></wpt><wpt lat="60.005" lon="10.00092"><name>51 m east</name></wpt>
<wpt lat="60.0104" lon="10"><name>44 m past</name></wpt><wpt lat="60.0105" lon="10"><name>56 m past</name></wpt>
<trk><trkseg><trkpt lat="60" lon="10"/><trkpt lat="60.01" lon="10"/></trkseg></trk></gpx>`)

	var names []string
	for _, s := range c.stops {
		names = append(names, s.Name)
	}

	if !slices.Equal(names, []string{"49 m east", "44 m past"}) || !slices.Equal(c.leftOut, []string{"51 m east", "56 m past"}) {
		t.Fatalf("stops %q, left out %q", names, c.leftOut)
	}

	if end := c.stops[1].distance; end != c.length() {
		t.Fatalf("the point past the end is at %.1f of %.1f m", end, c.length())
	}
}

// TestCourseFarSideOfTheGlobe has a path across the date line and a waypoint on
// the meridian opposite it.
func TestCourseFarSideOfTheGlobe(t *testing.T) {
	t.Parallel()

	c, _ := courseRows(t, `<gpx><wpt lat="0" lon="0"><name>Gulf</name></wpt><trk><trkseg><trkpt lat="0" lon="179.999"/><trkpt lat="0" lon="-179.999"/></trkseg></trk></gpx>`)
	if len(c.stops) != 0 || !slices.Equal(c.leftOut, []string{"Gulf"}) {
		t.Fatalf("stops %+v, left out %q", c.stops, c.leftOut)
	}
}

// TestCourseFollowsTheShapeOfARoute reads the road Garmin's programs store
// between two route points, and a waypoint that repeats a route point once.
func TestCourseFollowsTheShapeOfARoute(t *testing.T) {
	t.Parallel()

	c, _ := courseRows(t, `<gpx version="1.0" xmlns:gpxx="http://www.garmin.com/xmlschemas/GpxExtensions/v3"><name>Old file</name>
<wpt lat="0" lon="0"><name>Start</name></wpt>
<rte><rtept lat="0" lon="0"><name>Start</name><extensions><gpxx:RoutePointExtension><gpxx:rpt lat="0.001" lon="0"/><gpxx:rpt lat="0.001" lon="0.001"/></gpxx:RoutePointExtension></extensions></rtept>
<rtept lat="0" lon="0.001"><name>End</name></rtept></rte></gpx>`)

	if c.name != "Old file" || len(c.points) != 4 || math.Abs(c.length()-333.58) > 0.01 {
		t.Fatalf("course %q has %d points over %.2f m", c.name, len(c.points), c.length())
	}

	if len(c.stops) != 2 || c.stops[0].Name != "Start" || c.stops[1].Name != "End" || c.stops[1].distance != c.length() {
		t.Fatalf("stops = %+v", c.stops)
	}
}

func TestCourseStopsWithTheRequest(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := parseCourse(ctx, []byte(courseTrack), "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestCourseNameFromTheFile(t *testing.T) {
	t.Parallel()

	files := []string{"", ".", "/", ".gpx", `C:\GPX\Day 1.gpx`, "a/v1.2.gpx"}

	var names []string
	for _, file := range files {
		names = append(names, courseName(file))
	}

	if want := "route|route|route|route|Day 1|v1.2"; strings.Join(names, "|") != want {
		t.Fatalf("names of %q = %q, want %q", files, names, want)
	}
}

func TestSerialNumbersTellFilesApart(t *testing.T) {
	t.Parallel()

	if a, b := serialNumber([]byte("a")), serialNumber([]byte("b")); a == b || serialNumber(nil) == 0 {
		t.Fatalf("serial numbers %d, %d, %d", a, b, serialNumber(nil))
	}
}

func TestCourseNamesFitTheirFields(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("ї", 200)

	_, got := courseRows(t, `<gpx><trk><name>`+long+`</name><trkseg><trkpt lat="0" lon="0"/><trkpt lat="0.001" lon="0"/></trkseg></trk><wpt lat="0" lon="0"><name>`+long+`</name></wpt></gpx>`)
	if want := "name=" + strings.Repeat("ї", 127); got[1] != "course "+want || !strings.HasSuffix(got[len(got)-2], " "+want) {
		t.Fatalf("course %q\npoint %q", got[1], got[len(got)-2])
	}
}

func TestCourseRefusals(t *testing.T) {
	t.Parallel()

	track := func(name, points string) string {
		return `<trk><name>` + name + `</name><trkseg>` + points + `</trkseg></trk>`
	}

	const two = `<trkpt lat="0" lon="0"/><trkpt lat="0.001" lon="0"/>`

	for _, test := range []struct{ name, gpx, want string }{
		{"no path", `<gpx><wpt lat="0" lon="0"/></gpx>`, "only waypoints"},
		{"two tracks", `<gpx>` + track("Day 1", two) + track("", two) + `</gpx>`, "2 tracks (Day 1, unnamed)"},
		{"points outside a segment", `<gpx><trk>` + two + `</trk></gpx>`, "at least 2 points"},
		{"no length", `<gpx>` + track("", `<trkpt lat="1" lon="1"/><trkpt lat="1" lon="1"/>`) + `</gpx>`, "same place"},
		{"elevation in words", `<gpx>` + track("", `<trkpt lat="0" lon="0"><ele>high</ele></trkpt><trkpt lat="1" lon="0"/>`) + `</gpx>`, `elevation "high", which is not a number`},
		{"NaN latitude", `<gpx>` + track("", `<trkpt lat="NaN" lon="0"/><trkpt lat="1" lon="0"/>`) + `</gpx>`, "between -90 and 90"},
		{"NaN longitude", `<gpx>` + track("", `<trkpt lat="0" lon="NaN"/><trkpt lat="1" lon="0"/>`) + `</gpx>`, "between -180 and 180"},
		{"shape off the globe", `<gpx><rte><rtept lat="0" lon="0"><extensions><RoutePointExtension><rpt lat="91" lon="0"/></RoutePointExtension></extensions></rtept><rtept lat="1" lon="0"/></rte></gpx>`, "not on the globe"},
		{"shape without a latitude", `<gpx><rte><rtept lat="50" lon="10"><extensions><RoutePointExtension><rpt lon="10"/></RoutePointExtension></extensions></rtept><rtept lat="50.001" lon="10"/></rte></gpx>`, "no latitude or no longitude"},
		{"half the globe", `<gpx>` + track("", `<trkpt lat="0" lon="0"/><trkpt lat="0" lon="90"/><trkpt lat="0" lon="179"/>`) + `</gpx>`, "19904 km long; a course holds at most 12884 km"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if _, err := parseCourse(t.Context(), []byte(test.gpx), "x"); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestSendCourseWritesAListedCourse(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	withCourses(t, root)
	sess := session(t, root)

	sent, err := New().SendCourse.Run(t.Context(), sess, "lake.gpx", []byte(strings.Replace(testdump.NavigationGPX, "<trk>", `<wpt lat="1" lon="1"><name>Far hut</name></wpt><trk>`, 1)))
	if err != nil {
		t.Fatal(err)
	}

	want := &SentCourse{Name: "Fixture track", Points: 3, DistanceM: 3119, CoursePoints: 1, Path: "Garmin/Courses/lake_2.fit", LeftOut: []string{"Far hut"}, Bytes: sent.Bytes, Note: sent.Note}
	if !reflect.DeepEqual(sent, want) || sent.Bytes == 0 || !strings.Contains(sent.Note, "Unplug") {
		t.Fatalf("sent = %+v", sent)
	}

	if info, err := os.Stat(filepath.Join(root, "GARMIN", "Courses", "lake_2.fit")); err != nil || info.Size() != int64(sent.Bytes) {
		t.Fatalf("file: %v, %v", info, err)
	}

	lib, err := New().List.Run(t.Context(), sess)
	if err != nil || len(lib.Courses) != 2 || lib.Courses[1].Name != "Fixture track" || lib.Courses[1].Origin != OriginOther {
		t.Fatalf("courses = %+v, %v", lib.Courses, err)
	}
}

func TestSendCourseCreatesTheDeclaredFolder(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	testdump.NavigationCourseInput(t, root)

	sent, err := New().SendCourse.Run(t.Context(), session(t, root), "a.gpx", []byte(testdump.NavigationGPX))
	if err != nil || sent.Path != "Garmin/Courses/a.fit" {
		t.Fatalf("sent = %+v, %v", sent, err)
	}

	if _, err := os.Stat(filepath.Join(root, "GARMIN", "Courses", "a.fit")); err != nil {
		t.Fatal(err)
	}
}

// hiddenCourse is a watch whose ordinary listing hides one course.
type hiddenCourse struct{ device.Device }

func (hiddenCourse) ListHidden(context.Context, string) ([]device.Entry, error) {
	return []device.Entry{{Name: "A.FIT", Size: 1}}, nil
}
func (hiddenCourse) WriteHidden(context.Context, string, string, []byte) error { return nil }
func (hiddenCourse) DeleteHidden(context.Context, string, string) error        { return nil }

func TestSendCourseKeepsAHiddenFile(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	testdump.NavigationCourseInput(t, root)

	fs, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = fs.Close() })

	sent, err := New().SendCourse.Run(t.Context(), watchsession.New(hiddenCourse{fs}), "a.gpx", []byte(testdump.NavigationGPX))
	if err != nil || sent.Path != "Garmin/Courses/a_2.fit" {
		t.Fatalf("sent = %+v, %v", sent, err)
	}
}

func TestSendCourseNeedsDeclaredInput(t *testing.T) {
	t.Parallel()

	sess := session(t, testdump.NavigationRoot(t))
	if _, err := New().SendCourse.Run(t.Context(), sess, "a.gpx", []byte("not read")); err != ErrNoCourseInput { //nolint:errorlint // the action returns the sentinel itself
		t.Fatalf("error = %v", err)
	}
}

func TestCourseFileHoldsTheWaypointsItCanNumber(t *testing.T) {
	t.Parallel()

	gpx := func(waypoints int) []byte {
		return []byte("<gpx>" + strings.Repeat(`<wpt lat="1" lon="1"/>`, waypoints) + `<trk><trkseg><trkpt lat="1" lon="1"/><trkpt lat="1" lon="2"/></trkseg></trk></gpx>`)
	}

	if c, err := parseCourse(t.Context(), gpx(math.MaxUint16), ""); err != nil || len(c.stops) != math.MaxUint16 {
		t.Fatalf("error = %v", err)
	}

	if _, err := parseCourse(t.Context(), gpx(math.MaxUint16+1), ""); err == nil || !strings.Contains(err.Error(), "65536 waypoints") {
		t.Fatalf("error = %v", err)
	}
}
