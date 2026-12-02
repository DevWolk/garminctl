package settings

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
	"github.com/DevWolk/garminctl/internal/ship/paths"
)

const (
	snapshotsDir     = "snapshots"
	snapshotManifest = "snapshot.json"
	snapshotFilesDir = "files"
	appliedPlansFile = "applied.json"
	snapshotKeep     = 50
	appliedPlansKeep = 20
)

// SnapshotFile is one watch file kept in a snapshot.
type SnapshotFile struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Snapshot describes the raw bytes of the settings files saved at one moment.
// Its ID is the name of its directory and starts with the time to the second.
type Snapshot struct {
	ID      string         `json:"id"`
	Created time.Time      `json:"created"`
	Files   []SnapshotFile `json:"files"`
}

// AppliedPlan is one settings-change file written to the watch, kept so the
// settings can be checked after the watch applies it.
type AppliedPlan struct {
	Path    string           `json:"path"`
	Applied time.Time        `json:"applied"`
	Changes []ResolvedChange `json:"changes"`
}

// SnapshotStore keeps settings snapshots and the applied plans in one private
// directory on the computer. It keeps the newest 50 snapshots and 20 plans.
type SnapshotStore struct{ Dir string }

// DefaultSnapshotStore uses the "settings" directory of garminctl's cache.
func DefaultSnapshotStore() *SnapshotStore {
	return &SnapshotStore{Dir: filepath.Join(paths.Cache(), "settings")}
}

// Save writes the files, keyed by watch path, as a new snapshot.
func (s *SnapshotStore) Save(now time.Time, files map[string][]byte) (snap *Snapshot, err error) {
	parent := filepath.Join(s.Dir, snapshotsDir)
	if err := s.ensureDir(parent); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp(parent, now.UTC().Format("20060102-150405")+"-*")
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()

	if err := hostfile.Protect(dir, true); err != nil {
		return nil, err
	}

	snap = &Snapshot{ID: filepath.Base(dir), Created: now.UTC()}

	for _, p := range slices.Sorted(maps.Keys(files)) {
		if err := checkWatchPath(p); err != nil {
			return nil, err
		}

		dst := filepath.Join(dir, snapshotFilesDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}

		if err := os.WriteFile(dst, files[p], 0o600); err != nil {
			return nil, err
		}

		snap.Files = append(snap.Files, SnapshotFile{Path: p, Bytes: len(files[p]), SHA256: digest(files[p])})
	}

	if err := writeJSONFile(filepath.Join(dir, snapshotManifest), snap); err != nil {
		return nil, err
	}

	return snap, s.prune(parent)
}

// Snapshots lists the saved snapshots, newest first. A directory without a
// readable manifest is skipped.
func (s *SnapshotStore) Snapshots() ([]Snapshot, error) {
	entries, err := os.ReadDir(filepath.Join(s.Dir, snapshotsDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var out []Snapshot

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		var snap Snapshot
		if err := readJSONFile(filepath.Join(s.Dir, snapshotsDir, e.Name(), snapshotManifest), &snap); err != nil || snap.ID != e.Name() {
			continue
		}

		out = append(out, snap)
	}

	slices.SortFunc(out, func(a, b Snapshot) int {
		return cmp.Or(b.Created.Compare(a.Created), strings.Compare(b.ID, a.ID))
	})

	return out, nil
}

// Load reads a snapshot and its files, keyed by watch path, and checks each
// file against the digest saved with it.
func (s *SnapshotStore) Load(id string) (*Snapshot, map[string][]byte, error) {
	if id == "" || id != filepath.Base(id) || id == "." || id == ".." || strings.ContainsAny(id, `/\:`) {
		return nil, nil, fmt.Errorf("invalid snapshot id %q", id)
	}

	dir := filepath.Join(s.Dir, snapshotsDir, id)

	var snap Snapshot
	if err := readJSONFile(filepath.Join(dir, snapshotManifest), &snap); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("no snapshot %q", id)
		}

		return nil, nil, err
	}

	files := make(map[string][]byte, len(snap.Files))

	for _, f := range snap.Files {
		if err := checkWatchPath(f.Path); err != nil {
			return nil, nil, fmt.Errorf("snapshot %s: %w", id, err)
		}

		data, err := os.ReadFile(filepath.Join(dir, snapshotFilesDir, filepath.FromSlash(f.Path))) //nolint:gosec // a checked watch path inside our private snapshot directory
		if err != nil {
			return nil, nil, fmt.Errorf("snapshot %s: %w", id, err)
		}

		if digest(data) != f.SHA256 {
			return nil, nil, fmt.Errorf("snapshot %s: %s differs from its saved digest", id, f.Path)
		}

		files[f.Path] = data
	}

	return &snap, files, nil
}

// AddPlan records an applied plan and keeps the newest 20.
func (s *SnapshotStore) AddPlan(plan AppliedPlan) error {
	plans, err := s.Plans()
	if err != nil {
		return err
	}

	plans = append(plans, plan)
	if len(plans) > appliedPlansKeep {
		plans = plans[len(plans)-appliedPlansKeep:]
	}

	if err := s.ensureDir(s.Dir); err != nil {
		return err
	}

	return writeJSONFile(filepath.Join(s.Dir, appliedPlansFile), plans)
}

// Plans returns the recorded applied plans, oldest first.
func (s *SnapshotStore) Plans() ([]AppliedPlan, error) {
	var plans []AppliedPlan

	err := readJSONFile(filepath.Join(s.Dir, appliedPlansFile), &plans)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return plans, err
}

func (s *SnapshotStore) ensureDir(dir string) error {
	if s == nil || s.Dir == "" {
		return errors.New("no settings snapshot directory")
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	if err := hostfile.Protect(s.Dir, true); err != nil {
		return err
	}

	return hostfile.Protect(dir, true)
}

// prune removes the oldest snapshots beyond the kept number.
func (s *SnapshotStore) prune(parent string) error {
	snaps, err := s.Snapshots()
	if err != nil || len(snaps) <= snapshotKeep {
		return err
	}

	var errs []error
	for _, old := range snaps[snapshotKeep:] {
		errs = append(errs, os.RemoveAll(filepath.Join(parent, old.ID)))
	}

	return errors.Join(errs...)
}

// checkWatchPath accepts a clean relative path under GARMIN/ that maps to the
// same path on every host.
func checkWatchPath(p string) error {
	if p != path.Clean(p) || !strings.HasPrefix(p, "GARMIN/") || strings.ContainsAny(p, `\:`) {
		return fmt.Errorf("invalid watch path %q", p)
	}

	for part := range strings.SplitSeq(p, "/") {
		if part == ".." || part == "." || part == "" {
			return fmt.Errorf("invalid watch path %q", p)
		}
	}

	return nil
}

func writeJSONFile(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	temp := name + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}

	if err := hostfile.Protect(temp, false); err != nil {
		return errors.Join(err, os.Remove(temp))
	}

	return hostfile.Replace(temp, name)
}

func readJSONFile(name string, value any) error {
	data, err := os.ReadFile(name) //nolint:gosec // a fixed name inside our private settings directory
	if err != nil {
		return err
	}

	return json.Unmarshal(data, value)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
