package settings

import (
	"cmp"
	"context"
	"errors"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// SnapshotAction saves the raw bytes of the watch's settings files:
// Settings.fit, the activity profiles in GARMIN/Sports, the app list OUT.BIN
// and the Connect IQ app settings (.SET).
type SnapshotAction struct{ store *SnapshotStore }

// Run reads the files from the watch and saves them as a new snapshot.
func (a SnapshotAction) Run(ctx context.Context, sess *watchsession.Session) (*Snapshot, error) {
	files, err := readSettingsFiles(ctx, sess)
	if err != nil {
		return nil, err
	}

	return a.store.Save(time.Now(), files)
}

// ListSnapshotsAction lists the saved snapshots.
type ListSnapshotsAction struct{ store *SnapshotStore }

// Run returns the snapshots, newest first. It reads only the computer's files.
func (a ListSnapshotsAction) Run() ([]Snapshot, error) {
	return a.store.snapshots()
}

// readSettingsFiles reads the files a snapshot keeps, keyed by watch path.
// Settings.fit is required; the others are kept when the watch has them.
func readSettingsFiles(ctx context.Context, sess *watchsession.Session) (map[string][]byte, error) {
	files := map[string][]byte{}

	data, err := sess.ReadFile(ctx, PathSettings)
	if err != nil {
		return nil, device.Named("read", PathSettings, err)
	}

	files[PathSettings] = data

	if data, err := sess.ReadFile(ctx, watchsession.PathAppsConfig); err == nil {
		files[watchsession.PathAppsConfig] = data
	} else if !errors.Is(err, device.ErrNotFound) {
		return nil, device.Named("read", watchsession.PathAppsConfig, err)
	}

	for _, dir := range []struct{ path, ext string }{
		{watchsession.PathSports, ".fit"},
		{watchsession.PathAppSettings, ".set"},
	} {
		entries, err := sess.List(ctx, dir.path)
		if errors.Is(err, device.ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, device.Named("list", dir.path, err)
		}

		for _, e := range entries {
			if e.Dir || !strings.EqualFold(path.Ext(e.Name), dir.ext) {
				continue
			}

			p := dir.path + "/" + e.Name
			if checkWatchPath(p) != nil {
				continue // a name the computer cannot store as given
			}

			data, err := sess.ReadFile(ctx, p)
			if err != nil {
				return nil, device.Named("read", p, err)
			}

			files[p] = data
		}
	}

	return files, nil
}

// DiffAction compares two snapshots, or a snapshot with the watch now. It borrows
// the watch itself, so two snapshots need none.
type DiffAction struct {
	profile *fit.Profile
	store   *SnapshotStore
	watch   *watchsession.Manager
}

// CurrentWatch names the watch's current files as one side of a diff.
const CurrentWatch = "watch"

// FileDiff is a file that was added, removed or changed.
type FileDiff struct {
	Path        string `json:"path"`
	Change      string `json:"change"`
	BeforeBytes int    `json:"beforeBytes"`
	AfterBytes  int    `json:"afterBytes"`
}

// FieldDiff is one value of a FIT file that was added, removed or changed.
// The numbers identify it; the names and values are those of the settings list, which
// may change as fields are named.
type FieldDiff struct {
	File     string `json:"file"`
	MesgNum  uint16 `json:"mesgNum"`
	Mesg     string `json:"mesg"`
	Index    int    `json:"index"`
	FieldNum uint8  `json:"fieldNum"`
	Field    string `json:"field"`
	Element  *int   `json:"element,omitempty"`
	Change   string `json:"change"`
	Before   any    `json:"before"`
	After    any    `json:"after"`
}

// SnapshotDiff lists the differences from one side to the other. Files
// lists every changed file; Fields lists the values inside changed FIT files.
type SnapshotDiff struct {
	From   string      `json:"from"`
	To     string      `json:"to"`
	Files  []FileDiff  `json:"files"`
	Fields []FieldDiff `json:"fields"`
}

// Run compares from with to. An empty from is the newest snapshot, and an
// empty to, or "watch", is the watch now.
func (a DiffAction) Run(ctx context.Context, from, to string) (*SnapshotDiff, error) {
	if from == "" {
		snaps, err := a.store.snapshots()
		if err != nil {
			return nil, err
		}

		if len(snaps) == 0 {
			return nil, refusal.Missingf("no settings snapshot is saved; take one first")
		}

		from = snaps[0].ID
	}

	if to == "" {
		to = CurrentWatch
	}

	before, err := a.side(ctx, from)
	if err != nil {
		return nil, err
	}

	after, err := a.side(ctx, to)
	if err != nil {
		return nil, err
	}

	diff := &SnapshotDiff{From: from, To: to, Files: []FileDiff{}, Fields: []FieldDiff{}}
	a.compare(diff, before, after)

	return diff, nil
}

func (a DiffAction) side(ctx context.Context, id string) (map[string][]byte, error) {
	if id == CurrentWatch {
		return a.watch.Use(ctx, readSettingsFiles)
	}

	_, files, err := a.store.load(id)

	return files, err
}

func (a DiffAction) compare(diff *SnapshotDiff, before, after map[string][]byte) {
	names := slices.Sorted(func(yield func(string) bool) {
		for p := range before {
			if !yield(p) {
				return
			}
		}

		for p := range after {
			if _, ok := before[p]; !ok && !yield(p) {
				return
			}
		}
	})

	for _, p := range names {
		b, inBefore := before[p]
		c, inAfter := after[p]

		switch {
		case !inAfter:
			diff.Files = append(diff.Files, FileDiff{Path: p, Change: "removed", BeforeBytes: len(b)})
		case !inBefore:
			diff.Files = append(diff.Files, FileDiff{Path: p, Change: "added", AfterBytes: len(c)})
		case digest(b) != digest(c):
			diff.Files = append(diff.Files, FileDiff{Path: p, Change: "changed", BeforeBytes: len(b), AfterBytes: len(c)})
		default:
			continue
		}

		if strings.EqualFold(path.Ext(p), ".fit") {
			diff.Fields = append(diff.Fields, a.fitDiff(p, b, c)...)
		}
	}
}

// fitDiff compares the values of two versions of a FIT file. A missing or
// undecodable version counts as empty.
func (a DiffAction) fitDiff(file string, before, after []byte) []FieldDiff {
	old, now := a.cells(before), a.cells(after)

	keys := make([]cellKey, 0, len(old)+len(now))
	for k := range old {
		keys = append(keys, k)
	}

	for k := range now {
		if _, ok := old[k]; !ok {
			keys = append(keys, k)
		}
	}

	slices.SortFunc(keys, cellKey.compare)

	var out []FieldDiff

	for _, k := range keys {
		o, inOld := old[k]
		n, inNow := now[k]

		d := FieldDiff{File: file, MesgNum: k.mesg, Index: k.index, FieldNum: k.field}
		if k.element >= 0 {
			d.Element = new(k.element)
		}

		switch {
		case !inNow:
			d.Change, d.Before, d.Mesg, d.Field = "removed", o.value, o.mesg, o.field
		case !inOld:
			d.Change, d.After, d.Mesg, d.Field = "added", n.value, n.mesg, n.field
		case !reflect.DeepEqual(o.raw, n.raw):
			d.Change, d.Before, d.After, d.Mesg, d.Field = "changed", o.value, n.value, n.mesg, n.field
		default:
			continue
		}

		out = append(out, d)
	}

	return out
}

type cellKey struct {
	mesg    uint16
	index   int
	field   uint8
	element int // -1 for a scalar
}

func (k cellKey) compare(o cellKey) int {
	return cmp.Or(cmp.Compare(k.mesg, o.mesg), cmp.Compare(k.index, o.index), cmp.Compare(k.field, o.field), cmp.Compare(k.element, o.element))
}

type cell struct {
	mesg, field string
	raw, value  any
}

// cells flattens a FIT file into values keyed by numbers, with array
// elements kept apart.
func (a DiffAction) cells(data []byte) map[cellKey]cell {
	out := map[cellKey]cell{}
	if data == nil {
		return out
	}

	f, err := fit.Decode(data)
	if err != nil {
		return out
	}

	view := &View{Messages: a.profile.Describe(f), Knowledge: defaultKnowledge()}
	called := names{a.profile, view.Knowledge}

	for _, r := range view.rows(a.profile) {
		key := cellKey{mesg: r.MesgNum, index: r.Index, field: r.FieldNum, element: -1}

		raws, isArray := r.Raw.([]any)
		if !isArray {
			out[key] = cell{mesg: r.Mesg, field: r.Field, raw: r.Raw, value: called.shown(r.MesgNum, r.FieldNum, r.Raw)}
			continue
		}

		for i, raw := range raws {
			key.element = i
			out[key] = cell{mesg: r.Mesg, field: r.Field, raw: raw, value: called.shown(r.MesgNum, r.FieldNum, raw)}
		}
	}

	return out
}
