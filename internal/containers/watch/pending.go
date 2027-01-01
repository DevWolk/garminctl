package watch

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// PendingFile is a file in GARMIN/NewFiles, which the watch takes in after the unplug.
// Changes of a settings file are its first ten, and how many there are beside them.
type PendingFile struct {
	Path     string   `json:"path"`
	Size     int64    `json:"size"`
	Modified string   `json:"modified,omitempty"`
	What     string   `json:"what"`
	From     string   `json:"from,omitempty"` // missing when the file does not show it
	Changes  []string `json:"changes,omitempty"`
}

// Who a waiting file comes from.
const (
	fromGarminctl = "garminctl"
	fromConnect   = "Garmin Connect"
)

// SettingsChanges reads what settings-change files are compared with.
type SettingsChanges func(ctx context.Context, sess *watchsession.Session) (DescribeChanges, error)

// DescribeChanges takes the waiting settings-change files one after another. It says what
// the file at path does to the watch after the ones before it, and whether garminctl
// queued it.
type DescribeChanges func(path string, file *fit.File) (lines []string, own bool)

const (
	typeWorkout        = 5
	typeSettingsChange = 41

	mesgFileCreator = 49
	productConnect  = 65534 // Garmin Connect, and garminctl after its example
)

// pendingTypes names the file types a watch takes in, with the message and the field
// that hold a name. Garmin documents only some of them.
var pendingTypes = map[uint64]struct {
	name  string
	mesg  uint16
	field uint8
}{
	2: {name: "Settings file"}, 3: {"Activity profile", 12, 3}, typeWorkout: {"Workout", 26, 8}, 6: {"Course", 31, 5},
	7: {name: "Workout schedule"}, 8: {"Saved places", 29, 0}, 11: {name: "Goals"}, 29: {name: "Personal records"},
	37: {name: "Golf clubs"}, 39: {name: "Adjustments"}, typeSettingsChange: {name: "Settings changes"},
}

// maxNames bounds the names of one file: a GPX file may bring a hundred places.
const maxNames = 10

// syncedName matches the names under which Garmin's programs and the sync leave a file.
// garminctl writes ".fit" after the name of a file that the user gave.
var syncedName = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\.FIT$`)

// PendingFilesAction tells what the watch will take in when it is unplugged.
type PendingFilesAction struct{ files pendingFilesTask }

// Run describes every file in GARMIN/NewFiles.
func (a PendingFilesAction) Run(ctx context.Context, sess *watchsession.Session) ([]PendingFile, error) {
	return a.files.run(ctx, sess)
}

type pendingFilesTask struct{ settings SettingsChanges }

func (t pendingFilesTask) run(ctx context.Context, sess *watchsession.Session) ([]PendingFile, error) {
	entries, err := sess.List(ctx, watchsession.PathNewFiles)
	if errors.Is(err, device.ErrNotFound) {
		return []PendingFile{}, nil
	}

	if err != nil {
		return nil, err
	}

	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]PendingFile, len(entries))
	changes := map[int]*fit.File{} // the settings-change files, by their place in out

	for i, e := range entries {
		out[i] = PendingFile{Path: watchsession.PathNewFiles + "/" + e.Name, Size: e.Size, Modified: e.Modified, What: kindByName(e)}
		if e.Dir || !strings.EqualFold(path.Ext(e.Name), ".fit") {
			continue
		}

		file, err := readFIT(ctx, sess, out[i].Path)
		if err != nil {
			if lost := device.Lost(ctx, err); lost != nil {
				return nil, lost
			}

			out[i].What += " that cannot be read: " + err.Error()

			continue
		}

		if id := file.MessagesByNum(0); len(id) > 0 {
			kind, _ := id[0].Value(0).(uint64)
			out[i].What = whatOf(kind, file, dx)

			if product, _ := id[0].Value(2).(uint64); product == productConnect {
				out[i].From = madeBy(e.Name, kind, file)
			}

			if kind == typeSettingsChange {
				changes[i] = file
			}
		}
	}

	if err := t.compare(ctx, sess, out, changes); err != nil {
		return nil, err
	}

	return out, nil
}

// compare adds to the settings-change files among out what they do to the watch.
func (t pendingFilesTask) compare(ctx context.Context, sess *watchsession.Session, out []PendingFile, changes map[int]*fit.File) error {
	if len(changes) == 0 {
		return nil
	}

	describe, err := t.settings(ctx, sess)
	if lost := device.Lost(ctx, err); lost != nil {
		return lost
	}

	for i := range out {
		file, f := changes[i], &out[i]

		switch {
		case file == nil:
		case err != nil:
			f.What += " that cannot be compared with the watch: " + err.Error()
			f.From = "" // garminctl names its own by UUID too, and only its record tells them apart
		default:
			lines, own := describe(f.Path, file)

			f.Changes = lines
			if own {
				f.From = fromGarminctl
			}
		}
	}

	return nil
}

// kindByName is all that is known of a file that is not read.
func kindByName(e device.Entry) string {
	ext := strings.TrimPrefix(path.Ext(e.Name), ".")

	switch {
	case e.Dir:
		return "Folder"
	case ext == "":
		return "File"
	}

	return strings.ToUpper(ext) + " file"
}

func readFIT(ctx context.Context, sess *watchsession.Session, path string) (*fit.File, error) {
	data, err := sess.ReadFile(ctx, path)
	if err != nil {
		return nil, err
	}

	return fit.Decode(data)
}

// madeBy tells who wrote a file of Garmin Connect's product number: the sync names its
// files by UUID, and so does garminctl for a workout, but only Garmin Connect's workouts
// name their creator.
func madeBy(name string, kind uint64, file *fit.File) string {
	if !syncedName.MatchString(name) || kind == typeWorkout && len(file.MessagesByNum(mesgFileCreator)) == 0 {
		return fromGarminctl
	}

	return fromConnect
}

// whatOf names the kind of the file and what it holds.
func whatOf(kind uint64, f *fit.File, dx *deviceinfo.DeviceXML) string {
	t, ok := pendingTypes[kind]
	if !ok {
		what := fmt.Sprintf("FIT file of type %d", kind)
		if folders := dx.Folders(fmt.Sprintf("FIT_TYPE_%d", kind)); len(folders) > 0 {
			what += ", which the watch keeps in " + folders[0]
		}

		return what
	}

	var names []string

	for _, m := range f.MessagesByNum(t.mesg) { // file_id for a kind without names: its field 0 is a number
		if name, _ := m.Value(t.field).(string); name != "" {
			names = append(names, name)
		}
	}

	if len(names) == 0 {
		return t.name
	}

	if more := len(names) - maxNames; more > 0 {
		names = append(names[:maxNames], fmt.Sprintf("%d more", more))
	}

	return t.name + ": " + strings.Join(names, ", ")
}
