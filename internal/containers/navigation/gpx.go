// Package navigation sends GPX files to the watch and lists and removes the
// courses, saved locations and GPX files waiting on it.
package navigation

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// MaxGPXBytes bounds a GPX file sent to the watch.
const MaxGPXBytes = 25 << 20

// GPXSummary counts what a GPX file holds.
type GPXSummary struct {
	Tracks    int `json:"tracks"`
	Routes    int `json:"routes"`
	Waypoints int `json:"waypoints"`
	Points    int `json:"points"` // track and route points
}

// gpxCheck walks the GPX element tree.
type gpxCheck struct {
	sum    GPXSummary
	depth  int
	points int    // points of the open track or route
	open   string // the open trk or rte element
}

// validateGPX checks a GPX file before it goes to the watch: size, no DOCTYPE,
// a gpx root, coordinates in range and at least two points in every track and
// route. The bytes are not changed.
func validateGPX(data []byte) (*GPXSummary, error) {
	if len(data) == 0 {
		return nil, errors.New("the GPX file is empty")
	}

	if len(data) > MaxGPXBytes {
		return nil, fmt.Errorf("the GPX file is %d bytes; at most %d are accepted", len(data), MaxGPXBytes)
	}

	c := &gpxCheck{}
	dec := xml.NewDecoder(bytes.NewReader(data))

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, fmt.Errorf("not a valid GPX file: %w", err)
		}

		if err := c.token(tok); err != nil {
			return nil, err
		}
	}

	if c.sum == (GPXSummary{}) {
		return nil, errors.New("the GPX file has no waypoint, route or track")
	}

	return &c.sum, nil
}

func (c *gpxCheck) token(tok xml.Token) error {
	switch t := tok.(type) {
	case xml.Directive:
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(t))), "DOCTYPE") {
			return errors.New("GPX files with a DOCTYPE are refused")
		}

		return errors.New("GPX files with XML directives are refused")
	case xml.StartElement:
		return c.start(t)
	case xml.EndElement:
		return c.end(t)
	}

	return nil
}

func (c *gpxCheck) start(e xml.StartElement) error {
	c.depth++

	name := e.Name.Local
	if c.depth == 1 {
		if name != "gpx" {
			return fmt.Errorf("the root element is <%s>, not <gpx>", name)
		}

		return nil
	}

	switch {
	case c.depth == 2 && (name == trkElem || name == rteElem):
		c.open, c.points = name, 0
	case c.depth == 2 && name == "wpt":
		c.sum.Waypoints++
		return checkPoint(e, "waypoint")
	case name == "trkpt" && c.open == trkElem, name == "rtept" && c.open == rteElem:
		c.points++
		c.sum.Points++

		return checkPoint(e, name)
	}

	return nil
}

func (c *gpxCheck) end(e xml.EndElement) error {
	defer func() { c.depth-- }()

	if c.depth != 2 || (e.Name.Local != trkElem && e.Name.Local != rteElem) {
		return nil
	}

	kind := map[string]string{trkElem: "track", rteElem: "route"}[e.Name.Local]
	if c.points < 2 {
		return fmt.Errorf("a %s has %d point(s); each track and route needs at least 2", kind, c.points)
	}

	if e.Name.Local == trkElem {
		c.sum.Tracks++
	} else {
		c.sum.Routes++
	}

	c.open = ""

	return nil
}

// checkPoint requires lat and lon attributes within range.
func checkPoint(e xml.StartElement, what string) error {
	var lat, lon *float64

	for _, a := range e.Attr {
		v, err := strconv.ParseFloat(strings.TrimSpace(a.Value), 64)

		switch a.Name.Local {
		case "lat":
			if err != nil || math.IsNaN(v) || v < -90 || v > 90 {
				return fmt.Errorf("a %s has latitude %q; it must be between -90 and 90", what, a.Value)
			}

			lat = &v
		case "lon":
			if err != nil || math.IsNaN(v) || v < -180 || v > 180 {
				return fmt.Errorf("a %s has longitude %q; it must be between -180 and 180", what, a.Value)
			}

			lon = &v
		}
	}

	if lat == nil || lon == nil {
		return fmt.Errorf("a %s has no lat and lon", what)
	}

	return nil
}

// GPX elements that hold points.
const (
	trkElem = "trk"
	rteElem = "rte"
)

// maxNameLen bounds a file name on the watch, extension included.
const maxNameLen = 64

// safeName turns a file name into one the watch accepts: ASCII letters,
// digits and ._-() only, other characters as _, at most 64 characters with
// the extension ext.
func safeName(name, ext string) string {
	base := name
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}

	if dot := strings.LastIndexByte(base, '.'); dot > 0 {
		base = base[:dot]
	}

	var b strings.Builder

	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("._-()", r):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}

	base = strings.Trim(b.String(), "._ ")
	if base == "" {
		base = "route"
	}

	if limit := maxNameLen - len(ext) - 1; len(base) > limit {
		base = base[:limit]
	}

	return base + "." + ext
}
