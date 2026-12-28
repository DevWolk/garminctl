package navigation

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const (
	earthRadius = 6371008.8 // mean radius in metres
	// courseSpeed is the even pace, in metres per second, of a course's
	// timestamps, which every record must carry; it is the pace of the example
	// course in Garmin's FIT cookbook.
	courseSpeed = 3
	// coursePointReach is how far from the path, in metres, a waypoint is still a
	// point of the course. An estimate: GPS error plus the width of a road.
	coursePointReach = 50
	// Manufacturer "development", which Garmin's cookbook gives files that no
	// Garmin product made.
	courseMfr = 255
)

// FIT messages and codes of a course file.
const (
	lapMesg         = 19
	recordMesg      = 20
	eventMesg       = 21
	coursePointMesg = 32
	fieldTimestamp  = 253
	fieldIndex      = 254
	eventStart      = 0
	eventStopAll    = 4
)

// gpxDoc is what a course takes from a GPX file.
type gpxDoc struct {
	Name      string     `xml:"metadata>name"`
	Waypoints []gpxPoint `xml:"wpt"`
	Tracks    []gpxPath  `xml:"trk"`
	Routes    []gpxPath  `xml:"rte"`
}

type gpxPath struct {
	Name     string `xml:"name"`
	Segments []struct {
		Points []gpxPoint `xml:"trkpt"`
	} `xml:"trkseg"`
	RoutePoints []gpxPoint `xml:"rtept"`
}

type gpxPoint struct {
	Lat       float64  `xml:"lat,attr"`
	Lon       float64  `xml:"lon,attr"`
	Elevation *float64 `xml:"ele"`
	Name      string   `xml:"name"`
}

// course is one path with its distances and the points of interest on it.
type course struct {
	name     string
	points   []gpxPoint
	distance []float64     // metres from the start, one per point
	stops    []coursePoint // in the order of the path
	leftOut  []string      // names of waypoints away from the path
}

type coursePoint struct {
	gpxPoint

	distance float64
}

// parseCourse takes the one track of a GPX file, or its one route when it has
// no track. Track segments are joined. Named route points and the waypoints
// within coursePointReach become course points. fallback names a course whose
// file does not.
func parseCourse(data []byte, fallback string) (*course, error) {
	if _, err := ValidateGPX(data); err != nil {
		return nil, err
	}

	var doc gpxDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("not a valid GPX file: %w", err)
	}

	p, err := doc.path()
	if err != nil {
		return nil, err
	}

	c := &course{name: cmp.Or(strings.TrimSpace(p.Name), strings.TrimSpace(doc.Name), fallback), points: p.points()}
	if len(c.points) < 2 {
		return nil, errors.New("a course needs at least 2 points")
	}

	c.distance = make([]float64, len(c.points))
	for i := 1; i < len(c.points); i++ {
		c.distance[i] = c.distance[i-1] + metres(c.points[i-1], c.points[i])
	}

	if c.length() == 0 {
		return nil, errors.New("every point of the path is at the same place")
	}

	c.addStops(p.RoutePoints, doc.Waypoints)

	return c, nil
}

// path returns the only track, or else the only route.
func (d *gpxDoc) path() (gpxPath, error) {
	paths, kind := d.Tracks, "tracks"
	if len(paths) == 0 {
		paths, kind = d.Routes, "routes"
	}

	switch len(paths) {
	case 0:
		return gpxPath{}, errors.New("the GPX file has only waypoints; a course needs a track or a route")
	case 1:
		return paths[0], nil
	}

	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = cmp.Or(strings.TrimSpace(p.Name), "unnamed")
	}

	return gpxPath{}, fmt.Errorf("the GPX file has %d %s (%s) and a course holds one; send one file for each", len(paths), kind, strings.Join(names, ", "))
}

func (p gpxPath) points() []gpxPoint {
	points := p.RoutePoints
	for _, s := range p.Segments {
		points = append(points, s.Points...)
	}

	return points
}

func (c *course) length() float64 { return c.distance[len(c.distance)-1] }

func (c *course) addStops(route, waypoints []gpxPoint) {
	for i, p := range route {
		if p.Name = strings.TrimSpace(p.Name); p.Name != "" {
			c.stops = append(c.stops, coursePoint{gpxPoint: p, distance: c.distance[i]})
		}
	}

	for _, w := range waypoints {
		w.Name = cmp.Or(strings.TrimSpace(w.Name), "Waypoint")

		away, distance := c.nearest(w)
		if away > coursePointReach {
			c.leftOut = append(c.leftOut, w.Name)
			continue
		}

		c.stops = append(c.stops, coursePoint{gpxPoint: w, distance: distance})
	}

	slices.SortStableFunc(c.stops, func(a, b coursePoint) int { return cmp.Compare(a.distance, b.distance) })
}

// nearest returns how far w is from the path and the distance along it to the
// closest place.
func (c *course) nearest(w gpxPoint) (away, distance float64) {
	away = math.Inf(1)

	for i := 1; i < len(c.points); i++ {
		ax, ay := offset(w, c.points[i-1])
		bx, by := offset(w, c.points[i])
		dx, dy := bx-ax, by-ay

		along := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			along = max(0, min(1, -(ax*dx+ay*dy)/l))
		}

		if d := math.Hypot(ax+along*dx, ay+along*dy); d < away {
			away, distance = d, c.distance[i-1]+along*(c.distance[i]-c.distance[i-1])
		}
	}

	return away, distance
}

// offset is where p is from origin in metres east and north, on a plane.
func offset(origin, p gpxPoint) (east, north float64) {
	lon := math.Remainder(p.Lon-origin.Lon, 360)

	return radians(lon) * math.Cos(radians(origin.Lat)) * earthRadius, radians(p.Lat-origin.Lat) * earthRadius
}

// metres is the great-circle distance (haversine).
func metres(a, b gpxPoint) float64 {
	lat, lon := math.Sin(radians(b.Lat-a.Lat)/2), math.Sin(radians(b.Lon-a.Lon)/2)
	h := lat*lat + math.Cos(radians(a.Lat))*math.Cos(radians(b.Lat))*lon*lon

	return 2 * earthRadius * math.Asin(math.Sqrt(min(1, h)))
}

func radians(deg float64) float64 { return deg * math.Pi / 180 }

// semicircles is the FIT form of a coordinate. 180 degrees east is the same
// meridian as 180 west, whose value fits; the largest one means "no value".
func semicircles(deg float64) int64 {
	s := int64(math.Round(deg * (1 << 31) / 180))
	if s >= math.MaxInt32 {
		return math.MinInt32
	}

	return s
}

// FIT layout of a course file, message by message.
var (
	courseFileIDDefs = []fit.FieldDef{{Num: fieldFileType, Size: 1, BaseType: fit.BaseEnum}, {Num: fieldMfr, Size: 2, BaseType: fit.BaseUint16}, {Num: fieldProduct, Size: 2, BaseType: fit.BaseUint16}, {Num: 3, Size: 4, BaseType: fit.BaseUint32z}, {Num: 4, Size: 4, BaseType: fit.BaseUint32}}
	lapDefs          = []fit.FieldDef{{Num: fieldTimestamp, Size: 4, BaseType: fit.BaseUint32}, {Num: 2, Size: 4, BaseType: fit.BaseUint32}, {Num: 3, Size: 4, BaseType: fit.BaseSint32}, {Num: 4, Size: 4, BaseType: fit.BaseSint32}, {Num: 5, Size: 4, BaseType: fit.BaseSint32}, {Num: 6, Size: 4, BaseType: fit.BaseSint32}, {Num: 7, Size: 4, BaseType: fit.BaseUint32}, {Num: 8, Size: 4, BaseType: fit.BaseUint32}, {Num: 9, Size: 4, BaseType: fit.BaseUint32}}
	eventDefs        = []fit.FieldDef{{Num: fieldTimestamp, Size: 4, BaseType: fit.BaseUint32}, {Num: 0, Size: 1, BaseType: fit.BaseEnum}, {Num: 1, Size: 1, BaseType: fit.BaseEnum}}
	recordDefs       = []fit.FieldDef{{Num: fieldTimestamp, Size: 4, BaseType: fit.BaseUint32}, {Num: 0, Size: 4, BaseType: fit.BaseSint32}, {Num: 1, Size: 4, BaseType: fit.BaseSint32}, {Num: 5, Size: 4, BaseType: fit.BaseUint32}, {Num: 2, Size: 2, BaseType: fit.BaseUint16}}
)

// fit renders the course in the message order Garmin's FIT documentation asks
// for: file_id, course, lap, timer start, records, course points, timer stop.
// The optional sport is left out, so the course is not tied to one activity.
func (c *course) fit(now time.Time) ([]byte, error) {
	start := int64(fit.Timestamp(now))
	at := func(distance float64) int64 { return start + int64(math.Round(distance/courseSpeed)) }
	first, last, end := c.points[0], c.points[len(c.points)-1], at(c.length())
	name := fit.CutString(c.name, fit.MaxString)

	b := fit.NewBuilder(21217, true)

	messages := []struct {
		num    uint16
		defs   []fit.FieldDef
		values map[uint8]any
	}{
		{fileIDMesg, courseFileIDDefs, map[uint8]any{fieldFileType: courseFileType, fieldMfr: courseMfr, fieldProduct: 0, 3: start, 4: start}},
		{courseMesg, []fit.FieldDef{stringDef(fieldCourseName, len(name))}, map[uint8]any{fieldCourseName: name}},
		{lapMesg, lapDefs, map[uint8]any{
			fieldTimestamp: start, 2: start,
			3: semicircles(first.Lat), 4: semicircles(first.Lon), 5: semicircles(last.Lat), 6: semicircles(last.Lon),
			7: (end - start) * 1000, 8: (end - start) * 1000, 9: int64(math.Round(c.length() * 100)),
		}},
		{eventMesg, eventDefs, map[uint8]any{fieldTimestamp: start, 0: 0, 1: eventStart}},
	}
	for _, m := range messages {
		if err := b.Write(m.num, m.defs, m.values); err != nil {
			return nil, err
		}
	}

	for i, p := range c.points {
		values := map[uint8]any{fieldTimestamp: at(c.distance[i]), 0: semicircles(p.Lat), 1: semicircles(p.Lon), 5: int64(math.Round(c.distance[i] * 100))}
		if a, ok := altitude(p); ok {
			values[2] = a
		}

		if err := b.Write(recordMesg, recordDefs, values); err != nil {
			return nil, err
		}
	}

	if err := c.writeStops(b, at); err != nil {
		return nil, err
	}

	if err := b.Write(eventMesg, eventDefs, map[uint8]any{fieldTimestamp: end, 0: 0, 1: eventStopAll}); err != nil {
		return nil, err
	}

	return b.Bytes(), nil
}

// writeStops writes the course points, all of type generic (0), with one
// definition sized to the longest name.
func (c *course) writeStops(b *fit.Builder, at func(float64) int64) error {
	longest := 0
	for _, s := range c.stops {
		longest = max(longest, len(fit.CutString(s.Name, fit.MaxString)))
	}

	defs := []fit.FieldDef{{Num: fieldIndex, Size: 2, BaseType: fit.BaseUint16}, {Num: 1, Size: 4, BaseType: fit.BaseUint32}, {Num: 2, Size: 4, BaseType: fit.BaseSint32}, {Num: 3, Size: 4, BaseType: fit.BaseSint32}, {Num: 4, Size: 4, BaseType: fit.BaseUint32}, {Num: 5, Size: 1, BaseType: fit.BaseEnum}, stringDef(6, longest)}

	for i, s := range c.stops {
		if err := b.Write(coursePointMesg, defs, map[uint8]any{
			fieldIndex: i, 1: at(s.distance), 2: semicircles(s.Lat), 3: semicircles(s.Lon),
			4: int64(math.Round(s.distance * 100)), 5: 0, 6: fit.CutString(s.Name, fit.MaxString),
		}); err != nil {
			return err
		}
	}

	return nil
}

// stringDef is a string field for texts of up to length bytes.
func stringDef(num uint8, length int) fit.FieldDef {
	return fit.FieldDef{Num: num, Size: uint8(length + 1), BaseType: fit.BaseString} //nolint:gosec // G115: at most fit.MaxString+1, which is 255
}

// altitude is the FIT form of a point's elevation: fifths of a metre above
// -500. ok is false without an elevation the field can hold.
func altitude(p gpxPoint) (raw int64, ok bool) {
	if p.Elevation == nil {
		return 0, false
	}

	a := math.Round((*p.Elevation + 500) * 5)

	return int64(a), a >= 0 && a < math.MaxUint16
}

// courseName is the name of a course after its file.
func courseName(file string) string {
	return strings.TrimSuffix(path.Base(strings.ReplaceAll(file, `\`, "/")), path.Ext(file))
}
