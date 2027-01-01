package activities

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
)

// cacheName is the file with the summaries of one watch, by its unit ID.
const cacheName = "activities-%s.json"

// summaryCache keeps the summaries of the activities of each watch in a file of its folder,
// also of those the watch has deleted since. To add one means to read and write the whole
// file, so its methods take turns.
type summaryCache struct {
	folder string
	mu     sync.Mutex
}

// watchSummaries is what the cache has of one watch: the summary of every file by its name.
type watchSummaries struct {
	Entries map[string]keptSummary `json:"entries"`
	Pending int                    `json:"pending,omitempty"` // files of the watch that have no summary yet
}

type keptSummary struct {
	ActivitySummary

	Size int64 `json:"size"` // of the file; another size means another recording
}

func (c *summaryCache) path(unitID uint64) string {
	return filepath.Join(c.folder, fmt.Sprintf(cacheName, strconv.FormatUint(unitID, 10)))
}

// read returns what is kept of a watch.
func (c *summaryCache) read(unitID uint64) watchSummaries {
	c.mu.Lock()
	defer c.mu.Unlock()

	return readSummaries(c.path(unitID))
}

// readAll returns what is kept of every watch.
func (c *summaryCache) readAll() []watchSummaries {
	c.mu.Lock()
	defer c.mu.Unlock()

	files, _ := fs.Glob(os.DirFS(c.folder), fmt.Sprintf(cacheName, "*")) // the pattern is right
	kept := make([]watchSummaries, len(files))

	for i, file := range files {
		kept[i] = readSummaries(filepath.Join(c.folder, file))
	}

	return kept
}

// add adds a summary to what the file holds now, which another process may have changed
// since it was read.
func (c *summaryCache) add(unitID uint64, a keptSummary) error {
	return c.change(unitID, func(kept *watchSummaries) bool {
		kept.Entries[a.File] = a
		kept.Pending = max(0, kept.Pending-1)

		return true
	})
}

// notePending remembers how many files a listing of the watch found without a summary, so
// that an answer without the watch can say what it lacks.
func (c *summaryCache) notePending(unitID uint64, files int) error {
	return c.change(unitID, func(kept *watchSummaries) bool {
		changed := kept.Pending != files
		kept.Pending = files

		return changed
	})
}

// change replaces the file of a watch when edit says that it changed something.
func (c *summaryCache) change(unitID uint64, edit func(*watchSummaries) bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	kept := readSummaries(c.path(unitID))
	if !edit(&kept) {
		return nil
	}

	b, err := json.MarshalIndent(kept, "", " ")
	if err != nil {
		return err
	}

	return hostfile.WriteFile(c.path(unitID), b)
}

// readSummaries reads a file; one that is missing or damaged is empty.
func readSummaries(path string) watchSummaries {
	var kept watchSummaries

	b, err := os.ReadFile(path) //nolint:gosec // path is inside garminctl's cache directory
	if err == nil {
		_ = json.Unmarshal(b, &kept)
	}

	if kept.Entries == nil {
		kept.Entries = map[string]keptSummary{}
	}

	return kept
}
