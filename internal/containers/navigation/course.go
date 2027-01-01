package navigation

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"path"
	"slices"
	"strconv"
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
	// maxCourse is the longest path in metres whose time the lap can hold: 32 bits
	// of milliseconds.
	maxCourse = math.MaxUint32 / 1000 * courseSpeed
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
	Title     string     `xml:"name"` // GPX 1.0
	Waypoints []gpxPoint `xml:"wpt"`
	Tracks    []gpxTrack `xml:"trk"`
	Routes    []gpxRoute `xml:"rte"`
}

type gpxTrack struct {
	Name     string `xml:"name"`
	Segments []struct {
		Points []gpxPoint `xml:"trkpt"`
	} `xml:"trkseg"`
}

type gpxRoute struct {
	Name   string `xml:"name"`
	Points []struct {
		gpxPoint

		// Shape is the road or trail Garmin's programs calculated to the next point.
		Shape []struct {
			Lat *float64 `xml:"lat,attr"`
			Lon *float64 `xml:"lon,attr"`
		} `xml:"extensions>RoutePointExtension>rpt"`
	} `xml:"rtept"`
}

type gpxPoint struct {
	Lat       float64 `xml:"lat,attr"`
	Lon       float64 `xml:"lon,attr"`
	Elevation string  `xml:"ele"`
	Name      string  `xml:"name"`
}

// course is one path with its distances and the points of interest on it.
type course struct {
	name     string
	points   []gpxPoint
	distance []float64     // metres from the start, one per point
	route    []int         // the named route points among points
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
func parseCourse(ctx context.Context, data []byte, fallback string) (*course, error) {
	if _, err := validateGPX(data); err != nil {
		return nil, err
	}

	var doc gpxDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("not a valid GPX file: %w", err)
	}

	c, err := doc.path()
	if err != nil {
		return nil, err
	}

	c.name = cmp.Or(c.name, oneLine(doc.Name), oneLine(doc.Title), fallback)

	if len(c.points) < 2 {
		return nil, errors.New("a course needs at least 2 points")
	}

	for _, p := range c.points {
		if err := p.check(); err != nil {
			return nil, err
		}
	}

	c.distance = make([]float64, len(c.points))
	for i := 1; i < len(c.points); i++ {
		c.distance[i] = c.distance[i-1] + metres(c.points[i-1], c.points[i])
	}

	if c.length() == 0 {
		return nil, errors.New("every point of the path is at the same place")
	}

	if c.length() > maxCourse {
		return nil, fmt.Errorf("the path is %.0f km long; a course holds at most %d km", c.length()/1000, maxCourse/1000)
	}

	if err := c.addStops(ctx, doc.Waypoints); err != nil {
		return nil, err
	}

	if len(c.stops) > math.MaxUint16 { // the largest index means "no value"
		return nil, fmt.Errorf("the path has %d waypoints; a course file numbers at most %d", len(c.stops), math.MaxUint16)
	}

	return c, nil
}

// path returns the only track, or else the only route, with its name and points.
func (d *gpxDoc) path() (*course, error) {
	switch {
	case len(d.Tracks) == 1:
		c := &course{name: oneLine(d.Tracks[0].Name)}
		for _, s := range d.Tracks[0].Segments {
			c.points = append(c.points, s.Points...)
		}

		return c, nil
	case len(d.Tracks) == 0 && len(d.Routes) == 1:
		c := &course{name: oneLine(d.Routes[0].Name)}

		for _, p := range d.Routes[0].Points {
			if p.Name = oneLine(p.Name); p.Name != "" {
				c.route = append(c.route, len(c.points))
			}

			c.points = append(c.points, p.gpxPoint)

			for _, s := range p.Shape {
				if s.Lat == nil || s.Lon == nil {
					return nil, errors.New("a point of the route's shape has no latitude or no longitude")
				}

				c.points = append(c.points, gpxPoint{Lat: *s.Lat, Lon: *s.Lon})
			}
		}

		return c, nil
	case len(d.Tracks)+len(d.Routes) == 0:
		return nil, errors.New("the GPX file has only waypoints; a course needs a track or a route")
	}

	kind, names := "tracks", []string{}
	for _, t := range d.Tracks {
		names = append(names, cmp.Or(oneLine(t.Name), "unnamed"))
	}

	if len(names) == 0 {
		kind = "routes"

		for _, p := range d.Routes {
			names = append(names, cmp.Or(oneLine(p.Name), "unnamed"))
		}
	}

	return nil, fmt.Errorf("the GPX file has %d %s (%s) and a course holds one; send one file for each", len(names), kind, strings.Join(names, ", "))
}

// check refuses values validateGPX does not look at: the points of a route's
// shape and elevations.
func (p gpxPoint) check() error {
	if math.IsNaN(p.Lat) || math.IsNaN(p.Lon) || math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 {
		return fmt.Errorf("a point of the path is at latitude %g and longitude %g, which is not on the globe", p.Lat, p.Lon)
	}

	if ele := strings.TrimSpace(p.Elevation); ele != "" {
		if _, err := strconv.ParseFloat(ele, 64); err != nil {
			return fmt.Errorf("a point has elevation %q, which is not a number", ele)
		}
	}

	return nil
}

// oneLine trims a name and turns its line breaks into spaces.
func oneLine(name string) string { return strings.Join(strings.Fields(name), " ") }

func (c *course) length() float64 { return c.distance[len(c.distance)-1] }

func (c *course) addStops(ctx context.Context, waypoints []gpxPoint) error {
	for _, i := range c.route {
		p := c.points[i]
		p.Name = oneLine(p.Name)
		c.stops = append(c.stops, coursePoint{gpxPoint: p, distance: c.distance[i]})
	}

	named := len(c.stops)

	for _, w := range waypoints {
		// A long path with many waypoints takes seconds, and the watch may be gone.
		if err := ctx.Err(); err != nil {
			return err
		}

		w.Name = cmp.Or(oneLine(w.Name), "Waypoint")

		if slices.ContainsFunc(c.stops[:named], func(s coursePoint) bool { return s.Name == w.Name && s.Lat == w.Lat && s.Lon == w.Lon }) {
			continue // the route names the same place
		}

		away, distance := c.nearest(w)
		if away > coursePointReach {
			c.leftOut = append(c.leftOut, w.Name)
			continue
		}

		c.stops = append(c.stops, coursePoint{gpxPoint: w, distance: distance})
	}

	slices.SortStableFunc(c.stops, func(a, b coursePoint) int { return cmp.Compare(a.distance, b.distance) })

	return nil
}

// nearest returns how far w is from the path and the distance along it to the
// closest place.
func (c *course) nearest(w gpxPoint) (away, distance float64) {
	away = math.Inf(1)
	scale := math.Cos(radians(w.Lat))

	for i := 1; i < len(c.points); i++ {
		a, b := c.points[i-1], c.points[i]
		ax, ay := offset(w, a, scale)
		// From a to b, not from w to b: the segment may cross the meridian opposite w.
		dx, dy := offset(a, b, scale)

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

// offset is where p is from origin in metres east and north, on a plane whose
// degrees of longitude are scale as long as at the equator.
func offset(origin, p gpxPoint, scale float64) (east, north float64) {
	return radians(math.Remainder(p.Lon-origin.Lon, 360)) * scale * earthRadius, radians(p.Lat-origin.Lat) * earthRadius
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
// serial tells apart files written in the same second: type, maker, product and
// serial number must be unique on a watch.
func (c *course) fit(now time.Time, serial uint32) ([]byte, error) {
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
		{fileIDMesg, courseFileIDDefs, map[uint8]any{fieldFileType: courseFileType, fieldMfr: courseMfr, fieldProduct: 0, 3: serial, 4: start}},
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
	metres, err := strconv.ParseFloat(strings.TrimSpace(p.Elevation), 64)
	if err != nil {
		return 0, false
	}

	a := math.Round((metres + 500) * 5)

	return int64(a), a >= 0 && a < math.MaxUint16
}

// courseName is the name of a course after its file.
func courseName(file string) string {
	base := path.Base(strings.ReplaceAll(file, `\`, "/"))

	return cmp.Or(strings.Trim(strings.TrimSuffix(base, path.Ext(base)), "./"), "route")
}

// serialNumber derives a course's serial number from its GPX file; 0 would mean
// "no value".
func serialNumber(data []byte) uint32 {
	return max(1, crc32.ChecksumIEEE(data))
}
