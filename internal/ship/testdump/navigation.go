package testdump

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

// NavigationGPX is a valid GPX file with a track of three points and a waypoint.
const NavigationGPX = `<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1" creator="fixture" xmlns="http://www.topografix.com/GPX/1/1">
  <wpt lat="10.5" lon="20.25"><name>Fixture point</name></wpt>
  <trk><name>Fixture track</name><trkseg>
    <trkpt lat="10.5" lon="20.25"><ele>5</ele></trkpt>
    <trkpt lat="10.51" lon="20.26"/>
    <trkpt lat="10.52" lon="20.27"/>
  </trkseg></trk>
</gpx>
`

// Fixed navigation fixture names.
const (
	NavigationWaiting   = "waiting.gpx"
	NavigationLocations = "Lctns.fit"
)

// NavigationRoot adds a GPX file waiting in NewFiles and a saved-locations
// file with two synthetic locations.
func NavigationRoot(tb testing.TB) string {
	tb.Helper()

	root := Root(tb)
	files := map[string][]byte{
		filepath.Join("GARMIN", "NewFiles", NavigationWaiting):   []byte(NavigationGPX),
		filepath.Join("GARMIN", "Location", NavigationLocations): NavigationFIT(tb, 8, 1, 4426, 29, []string{"Fixture home", "Fixture trailhead"}),
	}

	for name, content := range files {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			tb.Fatal(err)
		}

		if err := os.WriteFile(file, content, 0o600); err != nil {
			tb.Fatal(err)
		}
	}

	return root
}

// NavigationCourseInput declares Garmin/Courses in the dump's device XML as the
// folder for course files.
func NavigationCourseInput(tb testing.TB, root string) {
	tb.Helper()

	const course = `<DataType><Name>FIT_TYPE_6</Name><File><Location><Path>Garmin/Courses</Path><FileExtension>FIT</FileExtension></Location><TransferDirection>InputOutput</TransferDirection></File></DataType>`

	dir, err := os.OpenRoot(root)
	if err != nil {
		tb.Fatal(err)
	}

	defer dir.Close()

	const file = "GARMIN/GarminDevice.xml"

	data, err := dir.ReadFile(file)
	if err != nil {
		tb.Fatal(err)
	}

	data = bytes.Replace(data, []byte("<DataType>"), []byte(course+"<DataType>"), 1)

	if err := dir.WriteFile(file, data, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// NavigationFIT builds a FIT file of fileType from manufacturer and product
// with one message mesg per name: field 0 is the name for location messages
// (29) and field 5 for course messages (31). Positions are synthetic.
func NavigationFIT(tb testing.TB, fileType, manufacturer, product int, mesg uint16, names []string) []byte {
	tb.Helper()

	b := fit.NewBuilder(21217, false)
	write := func(num uint16, fields []fit.FieldDef, values map[uint8]any) {
		if err := b.Write(num, fields, values); err != nil {
			tb.Fatal(err)
		}
	}

	write(0, []fit.FieldDef{
		{Num: 0, Size: 1, BaseType: fit.BaseEnum},
		{Num: 1, Size: 2, BaseType: fit.BaseUint16},
		{Num: 2, Size: 2, BaseType: fit.BaseUint16},
	}, map[uint8]any{0: fileType, 1: manufacturer, 2: product})

	nameField := uint8(0)
	if mesg == 31 {
		nameField = 5
	}

	for i, name := range names {
		write(mesg, []fit.FieldDef{
			{Num: 254, Size: 2, BaseType: fit.BaseUint16},
			{Num: nameField, Size: 24, BaseType: fit.BaseString},
			{Num: 1, Size: 4, BaseType: fit.BaseSint32},
			{Num: 2, Size: 4, BaseType: fit.BaseSint32},
		}, map[uint8]any{254: i, nameField: name, 1: 100_000_000 + i, 2: 200_000_000 + i})
	}

	return b.Bytes()
}
