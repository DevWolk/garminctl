package upkeep

import (
	"context"
	"errors"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Storage kinds.
const (
	KindActivities = "activities"
	KindApps       = "apps"
	KindCourses    = "courses"
	KindLogs       = "logs"
	KindMaps       = "maps"
	KindMusic      = "music"
	KindUpdates    = "updates"
	KindSystem     = "system"
)

// Data types that hold diagnostics.
var logTypes = map[string]bool{
	"errorshutdownreports": true, "ulflogs": true, "ulfconfig": true, "blelogs": true,
	"kpi": true, "ramdump": true, "iqerrorreports": true, "fit_type_52": true,
}

// KindUsage is the space one kind of file takes.
type KindUsage struct {
	Kind    string   `json:"kind"`
	Bytes   int64    `json:"bytes"`
	Files   int      `json:"files"`
	Folders []string `json:"folders,omitempty"`
}

// Dump is a memory dump the watch wrote after a crash.
type Dump struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Modified  string `json:"modified,omitempty"`
	Newest    bool   `json:"newest,omitempty"`
	Removable bool   `json:"removable"`
}

// Storage is the watch's space by kind of file.
type Storage struct {
	CapacityBytes  uint64      `json:"capacityBytes,omitempty"`
	FreeBytes      uint64      `json:"freeBytes,omitempty"`
	Kinds          []KindUsage `json:"kinds"`
	Dumps          []Dump      `json:"dumps"`
	RemovableBytes int64       `json:"removableBytes"`
	Notes          []string    `json:"notes,omitempty"`
}

// StorageAction sums file sizes by the kinds GarminDevice.xml declares.
// System is the used space no declared kind accounts for.
type StorageAction struct{}

// Run walks every declared folder once.
func (StorageAction) Run(ctx context.Context, sess *watchsession.Session) (*Storage, error) {
	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	kinds, err := sumKinds(ctx, sess, dx)
	if err != nil {
		return nil, err
	}

	out := &Storage{Kinds: kinds}

	var counted int64
	for _, k := range kinds {
		counted += k.Bytes
	}

	switch st, err := sess.StorageInfo(ctx); {
	case err == nil && st.CapacityBytes >= st.FreeBytes:
		out.CapacityBytes, out.FreeBytes = st.CapacityBytes, st.FreeBytes
		if used := int64(st.CapacityBytes - st.FreeBytes); used > counted { //nolint:gosec // watch capacities are far below 2^63
			out.Kinds = append(out.Kinds, KindUsage{Kind: KindSystem, Bytes: used - counted})
		}
	case errors.Is(err, watchsession.ErrCapabilityUnavailable):
		out.Notes = append(out.Notes, "This connection reports no capacity, so system space is not shown.")
	case err != nil:
		return nil, err
	}

	dumps, err := ListDumps(ctx, sess)
	if err != nil {
		return nil, err
	}

	out.Dumps, out.RemovableBytes = dumps.Dumps, dumps.RemovableBytes
	out.Notes = append(out.Notes, dumps.Notes...)

	return out, nil
}

// sumKinds sums each declared folder once and each file once, largest kind first.
func sumKinds(ctx context.Context, sess *watchsession.Session, dx *deviceinfo.DeviceXML) ([]KindUsage, error) {
	usage := map[string]*KindUsage{}
	seenFolder := map[string]bool{}
	seenFile := map[string]bool{}

	for _, dt := range dx.DataTypes {
		kind := kindOf(dt.Name)
		if kind == "" {
			continue
		}

		for _, f := range dt.Files {
			folder := strings.Trim(f.Path, "/")
			key := strings.ToLower(folder)

			if !countedFolder(key) || seenFolder[key] {
				continue
			}

			seenFolder[key] = true

			files, err := walk(ctx, sess, folder, 0)
			if errors.Is(err, device.ErrNotFound) {
				continue
			}

			if err != nil {
				return nil, err
			}

			u := usage[kind]
			if u == nil {
				u = &KindUsage{Kind: kind}
				usage[kind] = u
			}

			u.Folders = append(u.Folders, folder)

			for _, fl := range files {
				if !seenFile[strings.ToLower(fl.path)] {
					seenFile[strings.ToLower(fl.path)] = true
					u.Bytes += fl.Size
					u.Files++
				}
			}
		}
	}

	out := make([]KindUsage, 0, len(usage))
	for _, u := range usage {
		out = append(out, *u)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Bytes > out[j].Bytes || out[i].Bytes == out[j].Bytes && out[i].Kind < out[j].Kind
	})

	return out, nil
}

// countedFolder leaves out the whole Garmin folder and the inbox the watch empties.
func countedFolder(key string) bool {
	return key != "" && key != "garmin" && !strings.HasSuffix(key, "/newfiles")
}

// kindOf maps a GarminDevice.xml data type to a kind; "" leaves it to system.
func kindOf(dataType string) string {
	n := strings.ToLower(dataType)

	switch {
	case logTypes[n]:
		return KindLogs
	case strings.HasPrefix(n, "ephemeris") || strings.HasPrefix(n, "update"):
		return KindUpdates
	case strings.HasPrefix(n, "iq"):
		return KindApps
	case strings.HasPrefix(n, "media_"):
		return KindMusic
	case n == "fit_type_4":
		return KindActivities
	case n == "fit_type_6" || n == "fit_type_8":
		return KindCourses
	case strings.HasPrefix(n, "map"):
		return KindMaps
	}

	return ""
}

// Dumps lists memory dumps and which of them can go.
type Dumps struct {
	Dumps          []Dump   `json:"dumps"`
	RemovableBytes int64    `json:"removableBytes"`
	Notes          []string `json:"notes,omitempty"`
}

var dumpName = regexp.MustCompile(`(?i)^(ram\.zip|ram_bak\d+\.zip|ramdump.*\.(zip|log))$`)

func isDump(p string) bool { return dumpName.MatchString(path.Base(p)) }

// Dates a watch can have written a dump on.
var (
	earliestDump = time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)
	dumpTime     = "2006-01-02T15:04:05"
)

// ListDumps finds memory dumps in Garmin/Debug and its dump folder. The
// newest is always kept; when the watch's file times cannot tell which one is
// newest, none is offered for removal.
func ListDumps(ctx context.Context, sess *watchsession.Session) (*Dumps, error) {
	files, err := walk(ctx, sess, debugDir, 0)
	if err != nil && !errors.Is(err, device.ErrNotFound) {
		return nil, err
	}

	out := &Dumps{Dumps: []Dump{}}
	times := map[string]time.Time{}
	reliable := true

	for _, f := range files {
		lower := strings.ToLower(f.path)
		if !isDump(f.path) || path.Dir(f.path) != debugDir && !strings.HasPrefix(lower, strings.ToLower(dumpDir)+"/") {
			continue
		}

		out.Dumps = append(out.Dumps, Dump{Path: f.path, Size: f.Size, Modified: f.Modified})

		t, err := time.Parse(dumpTime, f.Modified)
		if err != nil || t.Before(earliestDump) || t.After(time.Now().Add(24*time.Hour)) {
			reliable = false
			continue
		}

		for _, other := range times {
			if other.Equal(t) {
				reliable = false
			}
		}

		times[f.path] = t
	}

	if len(out.Dumps) == 0 {
		return out, nil
	}

	if !reliable {
		out.Notes = append(out.Notes, "The watch's file times do not tell which memory dump is newest, so none is offered for removal.")
		return out, nil
	}

	sort.Slice(out.Dumps, func(i, j int) bool { return times[out.Dumps[i].Path].After(times[out.Dumps[j].Path]) })
	out.Dumps[0].Newest = true

	for i := 1; i < len(out.Dumps); i++ {
		out.Dumps[i].Removable = true
		out.RemovableBytes += out.Dumps[i].Size
	}

	return out, nil
}
