package activities

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
	"time"
)

// exportDetail is a two-lap run: a point before the first lap starts, one
// point without a position and one with a value that needs escaping nowhere.
func exportDetail() *ActivityDetail {
	return &ActivityDetail{
		File: "2026-07-03-12-42-32.fit", Sport: sportRunning, Start: time.Date(2026, 7, 3, 12, 42, 32, 0, time.UTC),
		Elapsed: 120, Distance: 400, Calories: 30, AvgHR: 140, MaxHR: 160,
		Points: []TrackPoint{
			{T: 0, Lat: 40.7812, Lon: -73.9666, HR: 120, Alt: new(40.0), Dist: new(0.0), Spd: new(3.0), Cad: new(80)},
			{T: 30, Lat: 40.783, Lon: -73.9652, HR: 135, Alt: new(41.25), Dist: new(100.0), Spd: new(3.3), Cad: new(82)},
			{T: 60, HR: 150, Dist: new(200.0)},
			{T: 90.5, Lat: 40.7851, Lon: -73.9683, HR: 158, Alt: new(42.0), Dist: new(300.0), Spd: new(3.4)},
		},
		Laps: []LapSummary{
			{Start: 0, Elapsed: 60, Distance: 200, Calories: 14, AvgHR: 130, MaxHR: 150},
			{Start: 60, Elapsed: 60, Distance: 200, Calories: 16, AvgHR: 152, MaxHR: 160},
		},
	}
}

func TestExportGPX(t *testing.T) {
	t.Parallel()

	got, err := ExportActivity(exportDetail(), FormatGPX)
	if err != nil {
		t.Fatal(err)
	}

	if got.Name != "2026-07-03-12-42-32.gpx" || got.MediaType != "application/gpx+xml" || got.Points != 3 {
		t.Fatalf("export = %s %s %d points", got.Name, got.MediaType, got.Points)
	}

	var doc struct {
		Version string `xml:"version,attr"`
		Points  []struct {
			Lat  string `xml:"lat,attr"`
			Lon  string `xml:"lon,attr"`
			Ele  string `xml:"ele"`
			Time string `xml:"time"`
		} `xml:"trk>trkseg>trkpt"`
	}

	if err := xml.Unmarshal(got.Data, &doc); err != nil {
		t.Fatalf("not XML: %v\n%s", err, got.Data)
	}

	if doc.Version != "1.1" || len(doc.Points) != 3 {
		t.Fatalf("gpx = %+v", doc)
	}

	last := doc.Points[2]
	if last.Lat != "40.7851000" || last.Lon != "-73.9683000" || last.Ele != "42.0" || last.Time != "2026-07-03T12:44:02.5Z" {
		t.Fatalf("last point = %+v", last)
	}

	if !bytes.Contains(got.Data, []byte(`xmlns="http://www.topografix.com/GPX/1/1"`)) {
		t.Fatalf("no GPX namespace:\n%s", got.Data)
	}
}

func TestExportGPXNeedsPositions(t *testing.T) {
	t.Parallel()

	d := exportDetail()
	d.Points = []TrackPoint{{T: 0, HR: 100}}

	if _, err := ExportActivity(d, FormatGPX); !errors.Is(err, ErrNoTrack) {
		t.Fatalf("error = %v, want ErrNoTrack", err)
	}
}

func TestExportTCX(t *testing.T) {
	t.Parallel()

	got, err := ExportActivity(exportDetail(), FormatTCX)
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Activity struct {
			Sport string `xml:"Sport,attr"`
			ID    string `xml:"Id"`
			Laps  []struct {
				Start    string `xml:"StartTime,attr"`
				Seconds  string `xml:"TotalTimeSeconds"`
				Calories int    `xml:"Calories"`
				AvgHR    int    `xml:"AverageHeartRateBpm>Value"`
				Points   []struct {
					Time string  `xml:"Time"`
					Lat  string  `xml:"Position>LatitudeDegrees"`
					HR   int     `xml:"HeartRateBpm>Value"`
					Cad  string  `xml:"Cadence"`
					Dist float64 `xml:"DistanceMeters"`
				} `xml:"Track>Trackpoint"`
			} `xml:"Lap"`
		} `xml:"Activities>Activity"`
	}

	if err := xml.Unmarshal(got.Data, &doc); err != nil {
		t.Fatalf("not XML: %v\n%s", err, got.Data)
	}

	a := doc.Activity
	if a.Sport != "Running" || a.ID != "2026-07-03T12:42:32Z" || len(a.Laps) != 2 || got.Points != 4 {
		t.Fatalf("tcx = %+v, %d points", a, got.Points)
	}

	first, second := a.Laps[0], a.Laps[1]
	if first.Calories != 14 || first.AvgHR != 130 || len(first.Points) != 2 || first.Points[0].Cad != "80" {
		t.Fatalf("first lap = %+v", first)
	}

	if second.Start != "2026-07-03T12:43:32Z" || len(second.Points) != 2 || second.Points[0].Lat != "" || second.Points[0].HR != 150 {
		t.Fatalf("second lap = %+v", second)
	}
}

func TestExportTCXWithoutLaps(t *testing.T) {
	t.Parallel()

	d := exportDetail()
	d.Laps = nil

	got, err := ExportActivity(d, FormatTCX)
	if err != nil {
		t.Fatal(err)
	}

	if n := strings.Count(string(got.Data), "<Lap "); n != 1 || got.Points != 4 || !strings.Contains(string(got.Data), "<Calories>30</Calories>") {
		t.Fatalf("laps=%d points=%d\n%s", n, got.Points, got.Data)
	}
}

func TestExportCSV(t *testing.T) {
	t.Parallel()

	got, err := ExportActivity(exportDetail(), FormatCSV)
	if err != nil {
		t.Fatal(err)
	}

	rows, err := csv.NewReader(bytes.NewReader(got.Data)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 5 || rows[0][0] != "time" || got.Points != 4 {
		t.Fatalf("rows = %v", rows)
	}

	if want := []string{"2026-07-03T12:43:32Z", "60", "", "", "", "200.00", "", "150", ""}; strings.Join(rows[3], ",") != strings.Join(want, ",") {
		t.Fatalf("row without position = %v, want %v", rows[3], want)
	}
}

func TestExportRefusesUnknownFormat(t *testing.T) {
	t.Parallel()

	if _, err := ExportActivity(exportDetail(), "kml"); err == nil {
		t.Fatal("kml accepted")
	}
}
