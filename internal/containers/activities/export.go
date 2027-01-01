package activities

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Export formats of an activity.
const (
	FormatGPX = "gpx"
	FormatTCX = "tcx"
	FormatCSV = "csv"
)

// ExportFormats lists the formats ExportActivityAction writes.
var ExportFormats = []string{FormatGPX, FormatTCX, FormatCSV}

// ErrNoTrack reports an activity without GPS positions, which GPX cannot hold.
var ErrNoTrack = refusal.Unsupportedf("the activity has no GPS positions; export it as tcx or csv")

// ExportedActivity is an activity rendered in one format.
type ExportedActivity struct {
	Name      string // file name: the activity's name with the format's extension
	MediaType string
	Data      []byte
	Points    int // track points written
}

// ExportActivityAction reads one activity at full resolution and renders it.
type ExportActivityAction struct{ profile *fit.Profile }

// Run reads GARMIN/Activity/name and renders it as format.
func (a ExportActivityAction) Run(ctx context.Context, sess *watchsession.Session, name, format string) (*ExportedActivity, error) {
	return exportFile(ctx, sess, a.profile, name, format)
}

// ExportDir is the folder on the computer that takes exports nobody chose a
// place for.
type ExportDir string

// SavedExport is an exported file on this computer.
type SavedExport struct {
	Path   string
	Format string
	Points int // track points written
	Bytes  int
}

// SaveExportAction exports an activity into the export folder. The caller cannot
// choose the folder, so it cannot write elsewhere.
type SaveExportAction struct {
	profile   *fit.Profile
	directory ExportDir
}

// Run never replaces a file.
func (a SaveExportAction) Run(ctx context.Context, sess *watchsession.Session, name, format string) (*SavedExport, error) {
	export, err := exportFile(ctx, sess, a.profile, name, format)
	if err != nil {
		return nil, err
	}

	path, err := saveExport(string(a.directory), export)
	if err != nil {
		return nil, err
	}

	return &SavedExport{Path: path, Format: strings.TrimPrefix(filepath.Ext(export.Name), "."), Points: export.Points, Bytes: len(export.Data)}, nil
}

// maxExportCopies bounds the _2, _3 … names tried for one activity.
const maxExportCopies = 99

// saveExport writes the export into dir under its own name, or name_2,
// name_3 … when that is taken. The name comes from a listed activity file.
func saveExport(dir string, exp *ExportedActivity) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	ext := filepath.Ext(exp.Name)
	base := strings.TrimSuffix(exp.Name, ext)

	for i := 1; i <= maxExportCopies; i++ {
		name := exp.Name
		if i > 1 {
			name = fmt.Sprintf("%s_%d%s", base, i, ext)
		}

		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}

		if err != nil {
			return "", err
		}

		_, err = f.Write(exp.Data)
		if err = errors.Join(err, f.Close()); err != nil {
			return "", errors.Join(err, root.Remove(name))
		}

		return filepath.Join(dir, name), nil
	}

	return "", refusal.Conflictf("%s already has %d copies of %s; remove some", dir, maxExportCopies, exp.Name)
}

func exportFile(ctx context.Context, sess *watchsession.Session, profile *fit.Profile, name, format string) (*ExportedActivity, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = FormatGPX
	}

	if !slices.Contains(ExportFormats, format) {
		return nil, refusal.Invalidf("unknown export format %q; use %s", format, strings.Join(ExportFormats, ", "))
	}

	d, err := newActivityReader(profile, sess).activity(ctx, name, AllPoints)
	if err != nil {
		return nil, err
	}

	return exportActivity(d, format)
}

// exportActivity renders a decoded activity as GPX 1.1, TCX or CSV.
func exportActivity(d *ActivityDetail, format string) (*ExportedActivity, error) {
	var (
		data   []byte
		points int
		media  string
		err    error
	)

	switch format {
	case FormatGPX:
		data, points, err = activityGPX(d)
		media = "application/gpx+xml"
	case FormatTCX:
		data, points, err = activityTCX(d)
		media = "application/vnd.garmin.tcx+xml"
	case FormatCSV:
		data, points, err = activityCSV(d)
		media = "text/csv"
	default:
		return nil, fmt.Errorf("unknown export format %q", format)
	}

	if err != nil {
		return nil, err
	}

	base := strings.TrimSuffix(strings.TrimSuffix(d.File, ".fit"), ".FIT")

	return &ExportedActivity{Name: base + "." + format, MediaType: media, Data: data, Points: points}, nil
}

// pointTime is a record's UTC time from the activity start and its offset.
func pointTime(start time.Time, offset float64) time.Time {
	return start.Add(time.Duration(math.Round(offset * float64(time.Second)))).UTC()
}

func hasPosition(p TrackPoint) bool { return p.Lat != 0 || p.Lon != 0 }

// xmlTime is an xsd:dateTime in UTC, with fractional seconds only when present.
const xmlTime = "2006-01-02T15:04:05.999Z"

type gpxDoc struct {
	XMLName  xml.Name `xml:"gpx"`
	Version  string   `xml:"version,attr"`
	Creator  string   `xml:"creator,attr"`
	NS       string   `xml:"xmlns,attr"`
	Metadata struct {
		Time string `xml:"time"`
	} `xml:"metadata"`
	Track struct {
		Name    string `xml:"name"`
		Type    string `xml:"type,omitempty"`
		Segment struct {
			Points []gpxPoint `xml:"trkpt"`
		} `xml:"trkseg"`
	} `xml:"trk"`
}

type gpxPoint struct {
	Lat  string `xml:"lat,attr"`
	Lon  string `xml:"lon,attr"`
	Ele  string `xml:"ele,omitempty"`
	Time string `xml:"time"`
}

// activityGPX writes one track of the records that carry a position.
func activityGPX(d *ActivityDetail) ([]byte, int, error) {
	doc := gpxDoc{Version: "1.1", Creator: "garminctl", NS: "http://www.topografix.com/GPX/1/1"}
	doc.Metadata.Time = d.Start.UTC().Format(xmlTime)
	doc.Track.Name = activityTitle(d)
	doc.Track.Type = d.Sport

	for _, p := range d.Points {
		if !hasPosition(p) {
			continue
		}

		pt := gpxPoint{Lat: coord(p.Lat), Lon: coord(p.Lon), Ele: decimal(p.Altitude, 1), Time: pointTime(d.Start, p.Sec).Format(xmlTime)}
		doc.Track.Segment.Points = append(doc.Track.Segment.Points, pt)
	}

	if len(doc.Track.Segment.Points) == 0 {
		return nil, 0, ErrNoTrack
	}

	data, err := marshalXML(doc)

	return data, len(doc.Track.Segment.Points), err
}

type tcxDoc struct {
	XMLName  xml.Name `xml:"TrainingCenterDatabase"`
	NS       string   `xml:"xmlns,attr"`
	Activity struct {
		Sport string   `xml:"Sport,attr"`
		ID    string   `xml:"Id"`
		Laps  []tcxLap `xml:"Lap"`
	} `xml:"Activities>Activity"`
}

// tcxLap keeps the element order of the TCX v2 schema.
type tcxLap struct {
	StartTime string     `xml:"StartTime,attr"`
	Seconds   string     `xml:"TotalTimeSeconds"`
	Distance  string     `xml:"DistanceMeters"`
	Calories  int        `xml:"Calories"`
	AvgHR     *tcxValue  `xml:"AverageHeartRateBpm,omitempty"`
	MaxHR     *tcxValue  `xml:"MaximumHeartRateBpm,omitempty"`
	Intensity string     `xml:"Intensity"`
	Trigger   string     `xml:"TriggerMethod"`
	Points    []tcxPoint `xml:"Track>Trackpoint"`
}

type tcxValue struct {
	Value int `xml:"Value"`
}

type tcxPoint struct {
	Time     string       `xml:"Time"`
	Position *tcxPosition `xml:"Position,omitempty"`
	Alt      string       `xml:"AltitudeMeters,omitempty"`
	Distance string       `xml:"DistanceMeters,omitempty"`
	HR       *tcxValue    `xml:"HeartRateBpm,omitempty"`
	Cadence  string       `xml:"Cadence,omitempty"`
}

type tcxPosition struct {
	Lat string `xml:"LatitudeDegrees"`
	Lon string `xml:"LongitudeDegrees"`
}

// activityTCX writes the laps with their records; an activity without lap
// messages becomes one lap from its summary.
func activityTCX(d *ActivityDetail) ([]byte, int, error) {
	doc := tcxDoc{NS: "http://www.garmin.com/xmlschemas/TrainingCenterDatabase/v2"}
	doc.Activity.Sport = tcxSport(d.Sport)
	doc.Activity.ID = d.Start.UTC().Format(xmlTime)

	laps := d.Laps
	if len(laps) == 0 {
		laps = []LapSummary{{ElapsedSec: d.ElapsedSec, DistanceM: d.DistanceM, Calories: d.Calories, AvgHR: d.AvgHR, MaxHR: d.MaxHR}}
	}

	written := 0

	for i, l := range laps {
		lap := tcxLap{
			StartTime: pointTime(d.Start, l.StartSec).Format(xmlTime),
			Seconds:   strconv.FormatFloat(l.ElapsedSec, 'f', 1, 64),
			Distance:  strconv.FormatFloat(l.DistanceM, 'f', 1, 64),
			Calories:  l.Calories,
			AvgHR:     bpm(l.AvgHR),
			MaxHR:     bpm(l.MaxHR),
			Intensity: "Active",
			Trigger:   "Manual",
		}

		// A record belongs to the lap that started last at or before it; the
		// first lap also takes records before its start.
		end := math.Inf(1)
		if i+1 < len(laps) {
			end = laps[i+1].StartSec
		}

		for _, p := range d.Points {
			if (i > 0 && p.Sec < l.StartSec) || p.Sec >= end {
				continue
			}

			lap.Points = append(lap.Points, tcxTrackpoint(d.Start, p))
		}

		written += len(lap.Points)
		doc.Activity.Laps = append(doc.Activity.Laps, lap)
	}

	data, err := marshalXML(doc)

	return data, written, err
}

func tcxTrackpoint(start time.Time, p TrackPoint) tcxPoint {
	pt := tcxPoint{Time: pointTime(start, p.Sec).Format(xmlTime), Alt: decimal(p.Altitude, 1), Distance: decimal(p.Distance, 2), HR: bpm(p.HR)}
	if hasPosition(p) {
		pt.Position = &tcxPosition{Lat: coord(p.Lat), Lon: coord(p.Lon)}
	}

	if p.Cadence != nil {
		pt.Cadence = strconv.Itoa(*p.Cadence)
	}

	return pt
}

// decimal writes a value of a record, and nothing for a missing one.
func decimal(v *float64, digits int) string {
	if v == nil {
		return ""
	}

	return strconv.FormatFloat(*v, 'f', digits, 64)
}

func bpm(v int) *tcxValue {
	if v <= 0 {
		return nil
	}

	return &tcxValue{Value: v}
}

// tcxSport maps a FIT sport to the three sports TCX knows.
func tcxSport(sport string) string {
	switch sport {
	case sportRunning:
		return "Running"
	case sportCycling:
		return "Biking"
	default:
		return "Other"
	}
}

// activityCSV writes one row per record.
func activityCSV(d *ActivityDetail) ([]byte, int, error) {
	var buf bytes.Buffer

	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"time", "elapsed_s", "lat", "lon", "altitude_m", "distance_m", "speed_ms", "heart_rate", "cadence"}); err != nil {
		return nil, 0, err
	}

	for _, p := range d.Points {
		lat, lon := "", ""
		if hasPosition(p) {
			lat, lon = coord(p.Lat), coord(p.Lon)
		}

		cadence := ""
		if p.Cadence != nil {
			cadence = strconv.Itoa(*p.Cadence)
		}

		row := []string{
			pointTime(d.Start, p.Sec).Format(xmlTime),
			strconv.FormatFloat(p.Sec, 'f', -1, 64),
			lat, lon,
			decimal(p.Altitude, 1), decimal(p.Distance, 2), decimal(p.Speed, 3),
			positive(p.HR), cadence,
		}
		if err := w.Write(row); err != nil {
			return nil, 0, err
		}
	}

	w.Flush()

	return buf.Bytes(), len(d.Points), w.Error()
}

func positive(v int) string {
	if v <= 0 {
		return ""
	}

	return strconv.Itoa(v)
}

func coord(v float64) string { return strconv.FormatFloat(v, 'f', 7, 64) }

func activityTitle(d *ActivityDetail) string {
	sport := d.Sport
	if sport == "" {
		sport = "activity"
	}

	return sport + " " + d.Start.UTC().Format("2006-01-02 15:04")
}

func marshalXML(v any) ([]byte, error) {
	data, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}

	return append([]byte(xml.Header), append(data, '\n')...), nil
}
