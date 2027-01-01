package navigation

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const placesGPX = `<gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">
  <wpt lat="45" lon="-90"><ele>120.4</ele><name>
    Spring </name></wpt>
  <wpt lat="-45" lon="180"/>
  <wpt lat="0" lon="0"><ele>unknown</ele><name>Верхнее озеро</name></wpt>
</gpx>`

func TestSendPlacesAddsToTheSavedLocations(t *testing.T) {
	t.Parallel()

	root := testdump.NavigationRoot(t)
	saved := filepath.Join(root, "GARMIN", "Location", testdump.NavigationLocations)

	before, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}

	sess := session(t, root)

	sent, err := New().SendPlaces.Run(t.Context(), sess, "Trip 1.gpx", []byte(placesGPX))
	if err != nil {
		t.Fatal(err)
	}

	names := []string{"Spring", "Waypoint", "Верхнее"}

	want := &SentPlaces{Places: names, Shortened: []string{"Верхнее озеро"}, Path: "Garmin/NewFiles/Trip_1.fit", Bytes: sent.Bytes, Note: sent.Note}
	if !reflect.DeepEqual(sent, want) || sent.Bytes == 0 {
		t.Fatalf("sent = %+v, want %+v", sent, want)
	}

	if after, err := os.ReadFile(saved); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("the watch's own file changed, error = %v", err)
	}

	written, err := sess.ReadFile(t.Context(), sent.Path)
	if err != nil {
		t.Fatal(err)
	}

	// The fixture watch has software 17.05.
	if f, err := fit.Decode(written); err != nil || f.MessagesByNum(fit.MesgFileCreator)[0].Value(0) != uint64(1705) {
		t.Fatalf("software version of the file: %v", err)
	}

	lib, err := New().List.Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	listed := []Locations{
		{Path: "Garmin/Location/" + testdump.NavigationLocations, Size: int64(len(before)), Origin: OriginWatch, Names: []string{"Fixture home", "Fixture trailhead"}},
		{Path: sent.Path, Size: int64(sent.Bytes), Origin: OriginGarminctl, Names: names, Waiting: true},
	}
	if !reflect.DeepEqual(lib.Locations, listed) {
		t.Fatalf("listed = %+v\nwant     %+v", lib.Locations, listed)
	}

	if r, err := New().Remove.Preview(t.Context(), sess, sent.Path); err != nil || !strings.Contains(r.What, "the saved ones stay") {
		t.Fatalf("removing the waiting file: %+v, %v", r, err)
	}
}

// garminctl writes its places as Garmin Connect does: only the name of a file that waits
// tells them apart.
func TestTheListNamesWhoMadeTheSavedPlaces(t *testing.T) {
	t.Parallel()

	root, synced := testdump.NavigationRoot(t), "00000000-0000-4000-8000-000000000001.FIT"
	for file, product := range map[string]int{
		"NewFiles/Trip.fit": fit.ProductConnect, "NewFiles/" + synced: fit.ProductConnect, "NewFiles/Import.fit": gpxProduct, "Location/Old.fit": fit.ProductConnect,
	} {
		data := testdump.NavigationFIT(t, fit.TypeLocations, fit.ManufacturerGarmin, product, fit.MesgLocation, []string{"Spring"})
		if err := os.WriteFile(filepath.Join(root, "GARMIN", file), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	lib, err := New().List.Run(t.Context(), session(t, root))
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, l := range lib.Locations {
		got[l.Path] = l.Origin
	}

	want := map[string]string{
		"Garmin/NewFiles/Trip.fit": OriginGarminctl, "Garmin/NewFiles/" + synced: OriginConnect, "Garmin/NewFiles/Import.fit": OriginGPX,
		"Garmin/Location/Old.fit": OriginConnect, "Garmin/Location/" + testdump.NavigationLocations: OriginWatch,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestSendPlacesNeverReplacesAFile(t *testing.T) {
	t.Parallel()

	sess := session(t, testdump.NavigationRoot(t))

	for _, want := range []string{"Garmin/NewFiles/Trip_1.fit", "Garmin/NewFiles/Trip_1_2.fit"} {
		sent, err := New().SendPlaces.Run(t.Context(), sess, "Trip 1.gpx", []byte(placesGPX))
		if err != nil || sent.Path != want {
			t.Fatalf("file = %+v, %v, want %s", sent, err, want)
		}
	}
}

// A folder the watch also keeps its own file in says nothing about waiting.
func TestListKnowsTheOwnLocationsFile(t *testing.T) {
	t.Parallel()

	const own = "<Path>Garmin/Location</Path>"

	for name, declare := range map[string]func(string) string{
		"one folder for both directions": func(xml string) string {
			return strings.Replace(xml, "<Path>Garmin/NewFiles</Path>", own, 1)
		},
		"its own folder also takes files": func(xml string) string {
			return strings.Replace(xml, "<TransferDirection>OutputFromUnit</TransferDirection>", "<TransferDirection>InputOutput</TransferDirection>", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := testdump.NavigationRoot(t)
			xml := filepath.Join(root, "GARMIN", "GarminDevice.xml")

			data, err := os.ReadFile(xml)
			if err != nil {
				t.Fatal(err)
			}

			head, locations, found := strings.Cut(string(data), "FIT_TYPE_8")

			data = []byte(head + "FIT_TYPE_8" + declare(locations))
			if err := os.WriteFile(xml, data, 0o600); err != nil || !found {
				t.Fatalf("FIT_TYPE_8 in the fixture = %t, error = %v", found, err)
			}

			lib, err := New().List.Run(t.Context(), session(t, root))
			if err != nil || len(lib.Locations) != 1 || lib.Locations[0].Waiting {
				t.Fatalf("locations = %+v, error = %v", lib, err)
			}
		})
	}
}

func TestPlacesFileLayout(t *testing.T) {
	t.Parallel()

	places, err := parsePlaces([]byte(placesGPX))
	if err != nil {
		t.Fatal(err)
	}

	places[2].Name = "Mill"

	data, err := placesFile(places, fit.Epoch.Add(1000*time.Second), 7, 1705)
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	type message struct {
		num    uint16
		values map[uint8]any
	}

	var got []message

	for _, m := range f.Messages() {
		values := map[uint8]any{}
		for _, field := range m.Def.Fields {
			values[field.Num] = m.Value(field.Num)
		}

		got = append(got, message{m.Def.GlobalNum, values})
	}

	want := []message{
		{0, map[uint8]any{0: uint64(8), 1: uint64(1), 2: uint64(65534), 3: uint64(7), 4: uint64(1000), 5: uint64(1)}},
		{49, map[uint8]any{0: uint64(1705)}},
		{189, map[uint8]any{0: uint64(0)}},
		{29, map[uint8]any{0: "Spring", 1: int64(536870912), 2: int64(-1073741824), 254: uint64(0), 4: uint64(3102)}},
		{29, map[uint8]any{0: "Waypoint", 1: int64(-536870912), 2: int64(-2147483648), 254: uint64(1), 4: nil}},
		{29, map[uint8]any{0: "Mill", 1: int64(0), 2: int64(0), 254: uint64(2), 4: nil}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("messages = %v\nwant       %v", got, want)
	}
}

func TestPlacesFileHoldsWhatItCanNumber(t *testing.T) {
	t.Parallel()

	gpx := func(places int) []byte {
		return []byte("<gpx>" + strings.Repeat(`<wpt lat="1" lon="1"/>`, places) + "</gpx>")
	}

	if places, err := parsePlaces(gpx(maxPlaces)); err != nil || len(places) != maxPlaces {
		t.Fatalf("%d places, %v", len(places), err)
	}

	if _, err := parsePlaces(gpx(maxPlaces + 1)); err == nil || !strings.Contains(err.Error(), "65536 waypoints") {
		t.Fatalf("error = %v", err)
	}
}

func TestSendPlacesRefuses(t *testing.T) {
	t.Parallel()

	const track = `<gpx><trk><trkseg><trkpt lat="1" lon="1"/><trkpt lat="1" lon="2"/></trkseg></trk></gpx>`

	for _, tc := range []struct {
		name, gpx, from, to, want string
	}{
		{name: "a watch without the input", gpx: placesGPX, from: "FIT_TYPE_8", to: "FIT_TYPE_80", want: ErrNoPlacesInput.Error()},
		{name: "a file with only a track", gpx: track, want: "no waypoints"},
		{name: "a place off the globe", gpx: `<gpx><wpt lat="91" lon="0"/></gpx>`, want: "latitude"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := testdump.NavigationRoot(t)
			xml := filepath.Join(root, "GARMIN", "GarminDevice.xml")

			data, err := os.ReadFile(xml)
			if err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(xml, bytes.ReplaceAll(data, []byte(tc.from), []byte(tc.to)), 0o600); err != nil {
				t.Fatal(err)
			}

			_, err = New().SendPlaces.Run(t.Context(), session(t, root), "x.gpx", []byte(tc.gpx))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}

			if _, err := os.Stat(filepath.Join(root, "GARMIN", "NewFiles", "x.fit")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a file was written: %v", err)
			}
		})
	}
}
