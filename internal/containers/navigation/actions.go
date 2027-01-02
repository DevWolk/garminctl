package navigation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Device XML data types this feature uses.
const (
	gpxDataType      = "GPSData"
	courseDataType   = "FIT_TYPE_6"
	locationDataType = "FIT_TYPE_8"
	gpxExt           = "gpx"
	fitExt           = "fit"
)

const (
	fieldCourseName = 5     // of a course message
	fieldLocName    = 0     // of a location message
	gpxProduct      = 20119 // the importer of GPX files in Garmin's programs
	maxCopies       = 99
)

// Origins of a course or locations file.
const (
	OriginGarminctl = "garminctl"
	OriginConnect   = "connect"
	OriginGPX       = "gpx"
	OriginWatch     = "watch"
	OriginOther     = "other"
)

// Actions are the operations of the navigation feature, ready to call.
type Actions struct {
	List       ListAction
	SendGPX    SendGPXAction
	SendCourse SendCourseAction
	SendPlaces SendPlacesAction
	Remove     RemoveAction
}

// New builds the actions.
func New() Actions {
	return Actions{
		List:       ListAction{},
		SendGPX:    SendGPXAction{},
		SendCourse: SendCourseAction{},
		SendPlaces: SendPlacesAction{},
		Remove:     RemoveAction{},
	}
}

// File is one file on the watch.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Course is a course FIT file.
type Course struct {
	File
	Name   string `json:"name,omitempty"`
	Origin string `json:"origin"`
}

// Locations is a saved-locations FIT file. Names are listed, positions are not.
type Locations struct {
	File
	Origin  string   `json:"origin"`
	Names   []string `json:"names"`
	Waiting bool     `json:"waiting,omitempty"` // in the input folder: the watch has not taken the file in
}

// Library is what the watch holds for navigation.
type Library struct {
	GPXInput  string      `json:"gpxInput,omitempty"` // where GPX files go; empty when the watch takes none
	Waiting   []File      `json:"waiting"`            // GPX files still in the GPX input folder
	Courses   []Course    `json:"courses"`
	Locations []Locations `json:"locations"`
	Warning   string      `json:"warning,omitempty"` // says that the watch takes no courses
}

// SentGPX is a GPX file written to the watch.
type SentGPX struct {
	GPXSummary
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
	Note  string `json:"note"`
}

// SendGPXAction writes a GPX file unchanged into the folder the watch
// declares for GPX input. It never replaces a file.
type SendGPXAction struct{}

// Run validates data and writes it as name, or name_2 … on a clash.
func (SendGPXAction) Run(ctx context.Context, sess *watchsession.Session, name string, data []byte) (*SentGPX, error) {
	sum, err := validateGPX(data)
	if err != nil {
		return nil, refusal.Invalidf("%w", err)
	}

	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	folder, ok := dx.InputFolder(gpxDataType, gpxExt)
	if !ok {
		return nil, ErrNoGPXInput
	}

	target, err := freeName(ctx, sess, folder, safeName(name, gpxExt))
	if err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, target, data); err != nil {
		return nil, err
	}

	return &SentGPX{GPXSummary: *sum, Path: target, Bytes: len(data), Note: "Unplug the watch. A watch may ignore the file; one that is still listed after the unplug was not taken in."}, nil
}

// SentCourse is a course file written to the watch.
type SentCourse struct {
	Name         string   `json:"name"`
	Points       int      `json:"points"`
	DistanceM    int      `json:"distanceM"`
	CoursePoints int      `json:"coursePoints"`
	LeftOut      []string `json:"leftOut,omitempty"` // waypoints too far from the path to be course points
	Path         string   `json:"path"`
	Bytes        int      `json:"bytes"`
	Note         string   `json:"note"`
}

// SendCourseAction turns the track or route of a GPX file into a FIT course
// file and writes it into the folder the watch declares for courses, which it
// creates when missing. It never replaces a file.
type SendCourseAction struct{}

// Run converts data and writes it under name with the extension fit, or
// name_2 … on a clash.
func (SendCourseAction) Run(ctx context.Context, sess *watchsession.Session, name string, data []byte) (*SentCourse, error) {
	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	folder, ok := dx.InputFolder(courseDataType, fitExt)
	if !ok {
		return nil, ErrNoCourseInput
	}

	c, err := parseCourse(ctx, data, courseName(name))
	if err != nil {
		return nil, refusal.Invalidf("%w", err)
	}

	file, err := c.fit(time.Now(), serialNumber(data))
	if err != nil {
		return nil, err
	}

	// A watch can declare the folder without having it.
	if err := sess.EnsureDir(ctx, folder); err != nil {
		return nil, err
	}

	target, err := freeName(ctx, sess, folder, safeName(name, fitExt))
	if err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, target, file); err != nil {
		return nil, err
	}

	return &SentCourse{
		Name: c.name, Points: len(c.points), DistanceM: int(math.Round(c.length())), CoursePoints: len(c.stops), LeftOut: c.leftOut,
		Path: target, Bytes: len(file), Note: "Unplug the watch and look for the course in its course list. A watch may ignore the file; delete it then.",
	}, nil
}

// freeName returns folder/name, or folder/base_2.ext … when that is taken.
func freeName(ctx context.Context, sess *watchsession.Session, folder, name string) (string, error) {
	entries, err := sess.List(ctx, folder)
	if err != nil && !errors.Is(err, device.ErrNotFound) {
		return "", err
	}

	// A write also replaces a file that the ordinary listing hides.
	hidden, err := sess.ListHidden(ctx, folder)
	if err != nil && !errors.Is(err, device.ErrNotFound) && !errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return "", err
	}

	entries = append(entries, hidden...)

	taken := func(n string) bool {
		return slices.ContainsFunc(entries, func(e device.Entry) bool { return strings.EqualFold(e.Name, n) })
	}

	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)

	for i := 1; i <= maxCopies; i++ {
		n := name

		if i > 1 {
			suffix := fmt.Sprintf("_%d", i)
			n = base[:min(len(base), maxNameLen-len(ext)-len(suffix))] + suffix + ext
		}

		if !taken(n) {
			return folder + "/" + n, nil
		}
	}

	return "", refusal.Conflictf("%s already holds %d copies of %s; remove some first", folder, maxCopies, name)
}

// ListAction lists GPX files waiting for the watch, courses and saved
// locations, in the folders the device XML declares.
type ListAction struct{}

// Run reads the folders; a folder that does not exist is empty.
func (ListAction) Run(ctx context.Context, sess *watchsession.Session) (*Library, error) {
	return listLibrary(ctx, sess)
}

func listLibrary(ctx context.Context, sess *watchsession.Session) (*Library, error) {
	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	lib := &Library{Waiting: []File{}, Courses: []Course{}}

	if folder, ok := dx.InputFolder(gpxDataType, gpxExt); ok {
		lib.GPXInput = folder

		lib.Waiting, err = listFiles(ctx, sess, []string{folder}, "."+gpxExt)
		if err != nil {
			return nil, err
		}
	}

	if _, ok := dx.InputFolder(courseDataType, fitExt); !ok {
		lib.Warning = ErrNoCourseInput.Error()
	}

	courses, err := listFiles(ctx, sess, dx.Folders(courseDataType), "."+fitExt)
	if err != nil {
		return nil, err
	}

	for _, f := range courses {
		content, err := decodeAt(ctx, sess, f.Path)
		if err != nil {
			return nil, err
		}

		if c, ok := readCourse(f, content); ok {
			lib.Courses = append(lib.Courses, c)
		}
	}

	lib.Locations, err = savedPlaces(ctx, sess, dx)
	if err != nil {
		return nil, err
	}

	return lib, nil
}

// savedPlaces lists the saved-locations files, with those that still wait for the watch.
func savedPlaces(ctx context.Context, sess *watchsession.Session, dx *deviceinfo.DeviceXML) ([]Locations, error) {
	files, err := listFiles(ctx, sess, dx.Folders(locationDataType), "."+fitExt)
	if err != nil {
		return nil, err
	}

	out := []Locations{}

	for _, f := range files {
		content, err := decodeAt(ctx, sess, f.Path)
		if err != nil {
			return nil, err
		}

		l, ok := readLocations(f, content)
		if !ok {
			continue
		}

		l.Waiting = dx.InputOnly(locationDataType, path.Dir(f.Path))
		if l.Waiting && l.Origin == OriginConnect && !watchsession.NamedLikeQueued(path.Base(f.Path)) {
			l.Origin = OriginGarminctl // placesFile follows Garmin Connect, only the name differs
		}

		out = append(out, l)
	}

	return out, nil
}

// listFiles lists the files with extension ext in folders, sorted by path.
func listFiles(ctx context.Context, sess *watchsession.Session, folders []string, ext string) ([]File, error) {
	out := []File{}

	for _, folder := range folders {
		entries, err := sess.List(ctx, folder)
		if errors.Is(err, device.ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, err
		}

		for _, e := range entries {
			if !e.Dir && strings.EqualFold(path.Ext(e.Name), ext) {
				out = append(out, File{Path: folder + "/" + e.Name, Size: e.Size})
			}
		}
	}

	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })

	return out, nil
}

// decodeAt reads and decodes a FIT file. A file that cannot be read or decoded
// yields nil without an error, so that it stays in the list; a lost watch is an
// error.
func decodeAt(ctx context.Context, sess *watchsession.Session, p string) (*fit.File, error) {
	data, err := sess.ReadFile(ctx, p)
	if err != nil {
		return nil, device.Lost(ctx, err)
	}

	f, err := fit.Decode(data)
	if err != nil {
		return nil, nil //nolint:nilerr // see above
	}

	return f, nil
}

// otherType reports a file_id that names a file type other than want. Input
// folders such as NewFiles also hold settings and Connect files.
func otherType(m *fit.Message, want uint64) bool {
	v := m.Value(fit.FileType)

	return v != nil && asUint(v) != want
}

// readCourse describes a course file, whose content f may be nil; ok is false
// for a FIT file of another type.
func readCourse(file File, f *fit.File) (Course, bool) {
	c := Course{File: file, Origin: OriginOther}

	if f == nil {
		return c, true
	}

	for _, m := range f.Messages() {
		switch m.Def.GlobalNum {
		case fit.MesgFileID:
			if otherType(m, fit.TypeCourse) {
				return c, false
			}

			c.Origin = origin(m)
		case fit.MesgCourse:
			if s, ok := m.Value(fieldCourseName).(string); ok {
				c.Name = s
			}
		}
	}

	return c, true
}

// readLocations describes a saved-locations file, whose content f may be nil; ok
// is false for a FIT file of another type.
func readLocations(file File, f *fit.File) (Locations, bool) {
	l := Locations{File: file, Origin: OriginOther, Names: []string{}}

	if f == nil {
		return l, true
	}

	for _, m := range f.Messages() {
		switch m.Def.GlobalNum {
		case fit.MesgFileID:
			if otherType(m, fit.TypeLocations) {
				return l, false
			}

			l.Origin = origin(m)
		case fit.MesgLocation:
			name, _ := m.Value(fieldLocName).(string)
			l.Names = append(l.Names, name)
		}
	}

	return l, true
}

// origin names who made a file from its file_id manufacturer and product.
func origin(m *fit.Message) string {
	if asUint(m.Value(fit.FileManufacturer)) != fit.ManufacturerGarmin {
		return OriginOther
	}

	switch asUint(m.Value(fit.FileProduct)) {
	case fit.ProductConnect:
		return OriginConnect
	case gpxProduct:
		return OriginGPX
	default:
		return OriginWatch
	}
}

func asUint(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int64:
		if n >= 0 {
			return uint64(n)
		}
	}

	return 0
}

// RemoveAction deletes one file that ListAction lists, only while its size
// still matches what the caller saw.
type RemoveAction struct{}

// Preview finds the listed file without deleting it.
func (RemoveAction) Preview(ctx context.Context, sess *watchsession.Session, p string) (*Removable, error) {
	lib, err := listLibrary(ctx, sess)
	if err != nil {
		return nil, err
	}

	for _, f := range lib.Waiting {
		if f.Path == p {
			return &Removable{File: f, What: "GPX file waiting for the watch"}, nil
		}
	}

	for _, c := range lib.Courses {
		if c.Path == p {
			return &Removable{File: c.File, What: "course " + c.Name}, nil
		}
	}

	for _, l := range lib.Locations {
		if l.Path == p && l.Waiting {
			return &Removable{File: l.File, What: fmt.Sprintf("file with %d locations waiting for the watch; the saved ones stay", len(l.Names))}, nil
		}

		if l.Path == p {
			return &Removable{File: l.File, What: fmt.Sprintf("saved locations file with %d locations; the watch loses the ones it keeps only there", len(l.Names))}, nil
		}
	}

	return nil, refusal.Missingf("%s is not a GPX file, course or saved-locations file that navigation lists", p)
}

// Removable is a listed file and what deleting it removes.
type Removable struct {
	File
	What string `json:"what"`
}

// Run deletes p when it is listed and still has size bytes.
func (a RemoveAction) Run(ctx context.Context, sess *watchsession.Session, p string, size int64) (*Removable, error) {
	r, err := a.Preview(ctx, sess, p)
	if err != nil {
		return nil, err
	}

	if r.Size != size {
		return nil, refusal.Conflictf("%s is %d bytes now, not %d; list again before removing it", p, r.Size, size)
	}

	if err := sess.DeleteFile(ctx, p); err != nil {
		return nil, err
	}

	return r, nil
}
