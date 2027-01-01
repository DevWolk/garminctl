package watch

import (
	"cmp"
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

// SettingsChanges says what the settings-change file at path does to the watch, a line
// for each value, and whether garminctl queued it.
type SettingsChanges func(ctx context.Context, sess *watchsession.Session, path string, file *fit.File) (lines []string, own bool, err error)

const (
	typeWorkout        = 5
	typeLocations      = 8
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
	7: {name: "Workout schedule"}, typeLocations: {"Saved places", 29, 0}, 11: {name: "Goals"}, 29: {name: "Personal records"},
	37: {name: "Golf clubs"}, 39: {name: "Adjustments"}, typeSettingsChange: {name: "Settings changes"},
}

// maxNames bounds the names of one file: a GPX file may bring a hundred places.
const maxNames = 10

// syncedName matches the names under which Garmin's programs and the sync leave a file.
var syncedName = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\.fit$`)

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

	out := make([]PendingFile, 0, len(entries))

	for _, e := range entries {
		f := PendingFile{Path: watchsession.PathNewFiles + "/" + e.Name, Size: e.Size, Modified: e.Modified}

		if e.Dir {
			f.What = "Folder"
		} else if err := t.describe(ctx, sess, dx, &f); err != nil {
			if lost := device.Lost(ctx, err); lost != nil {
				return nil, lost
			}

			f.What = cmp.Or(f.What, "File") + " that cannot be read: " + err.Error()
		}

		out = append(out, f)
	}

	return out, nil
}

func (t pendingFilesTask) describe(ctx context.Context, sess *watchsession.Session, dx *deviceinfo.DeviceXML, w *PendingFile) error {
	if ext := strings.TrimPrefix(path.Ext(w.Path), "."); !strings.EqualFold(ext, "fit") {
		w.What = "File"
		if ext != "" {
			w.What = strings.ToUpper(ext) + " file"
		}

		return nil
	}

	w.What = "FIT file"

	data, err := sess.ReadFile(ctx, w.Path)
	if err != nil {
		return err
	}

	f, err := fit.Decode(data)
	if err != nil {
		return err
	}

	id := f.MessagesByNum(0)
	if len(id) == 0 {
		return nil
	}

	kind, _ := id[0].Value(0).(uint64)
	w.What = whatOf(kind, f, dx)

	own := false
	if kind == typeSettingsChange {
		if w.Changes, own, err = t.settings(ctx, sess, w.Path, f); err != nil {
			return err
		}
	}

	if product, _ := id[0].Value(2).(uint64); product == productConnect {
		w.From = fromConnect
		// The sync names its files by UUID, and Garmin Connect's workouts name their creator.
		if own || !syncedName.MatchString(path.Base(w.Path)) || kind == typeWorkout && len(f.MessagesByNum(mesgFileCreator)) == 0 {
			w.From = fromGarminctl
		}
	}

	return nil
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

	if t.mesg != 0 {
		for _, m := range f.MessagesByNum(t.mesg) {
			if name, _ := m.Value(t.field).(string); name != "" {
				names = append(names, name)
			}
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
