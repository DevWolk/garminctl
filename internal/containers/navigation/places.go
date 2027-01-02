package navigation

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	// placesAdd is a value of field 0 of fit.MesgLocationsMode, which says what the watch
	// does with the locations it has: 0 keeps them, 1 replaces them, 2 deletes them.
	placesAdd = 0
	// maxPlaceName is the longest name in bytes that the files of Garmin's
	// devices have room for.
	maxPlaceName = 15
	// maxPlaces is how many places a FIT message index can number; its largest
	// value means "no number".
	maxPlaces = math.MaxUint16
)

// SentPlaces is a saved-locations file written to the watch.
type SentPlaces struct {
	Places    []string `json:"places"`              // names as the watch gets them
	Shortened []string `json:"shortened,omitempty"` // names that were too long, as the GPX file has them
	Path      string   `json:"path"`
	Bytes     int      `json:"bytes"`
	Note      string   `json:"note"`
}

// SendPlacesAction turns the waypoints of a GPX file into a saved-locations
// file and writes it into the folder the watch declares for them. The file asks
// the watch to add the places to the ones it has. It never replaces a file.
type SendPlacesAction struct{}

// Run converts data and writes it under name with the extension fit, or
// name_2 … on a clash.
func (SendPlacesAction) Run(ctx context.Context, sess *watchsession.Session, name string, data []byte) (*SentPlaces, error) {
	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	folder, ok := dx.InputFolder(locationDataType, fitExt)
	if !ok {
		return nil, ErrNoPlacesInput
	}

	places, err := parsePlaces(data)
	if err != nil {
		return nil, refusal.Invalidf("%w", err)
	}

	sent := &SentPlaces{Note: "The file asks the watch to add the places to the ones it has. Copy the watch's own locations file before you unplug, in case it replaces them. A watch may also ignore the file; it stays listed then and can be removed."}

	for i, p := range places {
		places[i].Name = strings.TrimSpace(fit.CutString(p.Name, maxPlaceName))
		if places[i].Name != p.Name {
			sent.Shortened = append(sent.Shortened, p.Name)
		}

		sent.Places = append(sent.Places, places[i].Name)
	}

	file, err := placesFile(places, time.Now(), serialNumber(data), dx.SoftwareVersion)
	if err != nil {
		return nil, err
	}

	if err := sess.EnsureDir(ctx, folder); err != nil {
		return nil, err
	}

	sent.Path, err = freeName(ctx, sess, folder, safeName(name, fitExt))
	if err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, sent.Path, file); err != nil {
		return nil, err
	}

	sent.Bytes = len(file)

	return sent, nil
}

// parsePlaces returns the waypoints of a GPX file, each with a name.
func parsePlaces(data []byte) ([]gpxPoint, error) {
	if _, err := validateGPX(data); err != nil {
		return nil, err
	}

	var doc gpxDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("not a valid GPX file: %w", err)
	}

	if len(doc.Waypoints) == 0 {
		return nil, errors.New("the GPX file has no waypoints; a track or a route is sent as a course")
	}

	if len(doc.Waypoints) > maxPlaces {
		return nil, fmt.Errorf("the GPX file has %d waypoints; a saved-locations file numbers at most %d", len(doc.Waypoints), maxPlaces)
	}

	for i, p := range doc.Waypoints {
		doc.Waypoints[i].Name = cmp.Or(oneLine(p.Name), "Waypoint")
	}

	return doc.Waypoints, nil
}

// placesFile renders a saved-locations file. Garmin does not document its
// messages 29 and 189; the layout follows files the watch and Garmin's own
// programs write.
func placesFile(places []gpxPoint, now time.Time, serial uint32, software int) ([]byte, error) {
	b := fit.NewBuilder(fit.ProfileVersion, true)

	if err := errors.Join(
		b.Write(fit.MesgFileID, fit.FileIDDefs(fit.FileType, fit.FileManufacturer, fit.FileProduct, fit.FileSerial, fit.FileCreated, fit.FileNumber), map[uint8]any{
			fit.FileType: fit.TypeLocations, fit.FileManufacturer: fit.ManufacturerGarmin, fit.FileProduct: fit.ProductConnect, fit.FileSerial: serial, fit.FileCreated: fit.Timestamp(now), fit.FileNumber: 1,
		}),
		b.Write(fit.MesgFileCreator, []fit.FieldDef{{Num: 0, Size: 2, BaseType: fit.BaseUint16}}, map[uint8]any{0: software}),
		b.Write(fit.MesgLocationsMode, []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseEnum}}, map[uint8]any{0: placesAdd}),
	); err != nil {
		return nil, err
	}

	defs := []fit.FieldDef{
		stringDef(fieldLocName, maxPlaceName),
		{Num: 1, Size: 4, BaseType: fit.BaseSint32},
		{Num: 2, Size: 4, BaseType: fit.BaseSint32},
		{Num: fieldIndex, Size: 2, BaseType: fit.BaseUint16},
		{Num: 4, Size: 2, BaseType: fit.BaseUint16},
	}

	for i, p := range places {
		values := map[uint8]any{fieldLocName: p.Name, 1: semicircles(p.Lat), 2: semicircles(p.Lon), fieldIndex: i}
		if a, ok := altitude(p); ok {
			values[4] = a
		}

		if err := b.Write(fit.MesgLocation, defs, values); err != nil {
			return nil, err
		}
	}

	return b.Bytes(), nil
}
