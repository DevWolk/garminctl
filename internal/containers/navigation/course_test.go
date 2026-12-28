package navigation

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

var courseTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// courseRows encodes a GPX file as a course and lists its messages by
// profile name with their raw values.
func courseRows(t *testing.T, gpx string) (*course, []string) {
	t.Helper()

	c, err := parseCourse([]byte(gpx), "fallback")
	if err != nil {
		t.Fatal(err)
	}

	data, err := c.fit(courseTime)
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
			if n, ok := v.Raw.(uint64); ok && int64(n) >= start && v.Name != "serialNumber" { //nolint:gosec // fixture timestamps are small
				raw = fmt.Sprintf("T+%d", int64(n)-start) //nolint:gosec // fixture timestamps are small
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
<trk><name> Ridge </name><trkseg><trkpt lat="0" lon="0"><ele>100.1</ele></trkpt><trkpt lat="0.001" lon="0"><ele>-600</ele></trkpt></trkseg>
<trkseg><trkpt lat="0.002" lon="0"/></trkseg></trk></gpx>`

// TestCourseFromTrack pins the whole file: 0.001 degrees north are 111.195
// m or 11930 semicircles, 37 s at the even pace.
func TestCourseFromTrack(t *testing.T) {
	t.Parallel()

	c, got := courseRows(t, courseTrack)
	serial := fmt.Sprint(fit.Timestamp(courseTime))

	want := []string{
		"fileId type=6 manufacturer=255 product=0 serialNumber=" + serial + " timeCreated=T+0",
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
		{"elevation in words", `<gpx>` + track("", `<trkpt lat="0" lon="0"><ele>high</ele></trkpt><trkpt lat="1" lon="0"/>`) + `</gpx>`, "not a valid GPX file"},
		{"NaN latitude", `<gpx>` + track("", `<trkpt lat="NaN" lon="0"/><trkpt lat="1" lon="0"/>`) + `</gpx>`, "between -90 and 90"},
		{"NaN longitude", `<gpx>` + track("", `<trkpt lat="0" lon="NaN"/><trkpt lat="1" lon="0"/>`) + `</gpx>`, "between -180 and 180"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if _, err := parseCourse([]byte(test.gpx), "x"); err == nil || !strings.Contains(err.Error(), test.want) {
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

	sent, err := New().SendCourse.Run(t.Context(), sess, "lake.gpx", []byte(testdump.NavigationGPX))
	if err != nil {
		t.Fatal(err)
	}

	want := &SentCourse{Name: "Fixture track", Points: 3, DistanceM: 3119, CoursePoints: 1, Path: "Garmin/Courses/lake_2.fit", Bytes: sent.Bytes, Note: sent.Note}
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

func TestSendCourseNeedsDeclaredInput(t *testing.T) {
	t.Parallel()

	sess := session(t, testdump.NavigationRoot(t))
	if _, err := New().SendCourse.Run(t.Context(), sess, "a.gpx", []byte(testdump.NavigationGPX)); err != ErrNoCourseInput { //nolint:errorlint // the action returns the sentinel itself
		t.Fatalf("error = %v", err)
	}
}
