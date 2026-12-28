package upkeep

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// MaxDumpCopyBytes bounds one dump copied to the computer before removal; a
// larger dump stays on the watch.
const MaxDumpCopyBytes = 100 << 20

// Freed reports memory dumps copied to the computer and removed from the watch.
type Freed struct {
	CopiedTo   string   `json:"copiedTo,omitempty"`
	Removed    []Dump   `json:"removed"`
	FreedBytes int64    `json:"freedBytes"`
	Kept       []Dump   `json:"kept"`
	Notes      []string `json:"notes,omitempty"`
}

// FreeSpaceAction removes the memory dumps listDumps marks removable. Each
// is copied under the cache directory first, and removed only when the copy
// has the size the watch reported.
type FreeSpaceAction struct {
	CacheDir string
	Now      func() time.Time
}

// Preview lists the dumps and which of them Run would remove.
func (FreeSpaceAction) Preview(ctx context.Context, sess *watchsession.Session) (*Dumps, error) {
	return listDumps(ctx, sess)
}

// Run copies and removes every removable dump.
func (a FreeSpaceAction) Run(ctx context.Context, sess *watchsession.Session) (*Freed, error) {
	dumps, err := listDumps(ctx, sess)
	if err != nil {
		return nil, err
	}

	out := &Freed{Removed: []Dump{}, Kept: []Dump{}, Notes: dumps.Notes}

	now := time.Now
	if a.Now != nil {
		now = a.Now
	}

	dir := filepath.Join(a.CacheDir, "dumps", now().UTC().Format("20060102-150405"))

	for _, d := range dumps.Dumps {
		if !d.Removable {
			out.Kept = append(out.Kept, d)
			continue
		}

		if d.Size > MaxDumpCopyBytes {
			out.Kept = append(out.Kept, d)
			out.Notes = append(out.Notes, fmt.Sprintf("%s is larger than %d MiB and was kept", d.Path, MaxDumpCopyBytes>>20))

			continue
		}

		if err := copyDump(ctx, sess, d, dir); err != nil {
			return out, err
		}

		out.CopiedTo = dir

		if err := sess.DeleteFile(ctx, d.Path); err != nil {
			return out, fmt.Errorf("remove %s after copying it to %s: %w", d.Path, dir, err)
		}

		out.Removed = append(out.Removed, d)
		out.FreedBytes += d.Size
	}

	return out, nil
}

func copyDump(ctx context.Context, sess *watchsession.Session, d Dump, dir string) error {
	data, err := sess.ReadFile(ctx, d.Path)
	if err != nil {
		return err
	}

	if int64(len(data)) != d.Size {
		return fmt.Errorf("%s: read %d bytes, the watch listed %d; nothing was removed", d.Path, len(data), d.Size)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	target := filepath.Join(dir, strings.ReplaceAll(strings.TrimPrefix(d.Path, debugDir+"/"), "/", "_"))
	if err := os.WriteFile(target, data, 0o600); err != nil {
		return err
	}

	st, err := os.Stat(target)
	if err != nil {
		return err
	}

	if st.Size() != d.Size {
		return fmt.Errorf("copy of %s has %d bytes, expected %d; nothing was removed", d.Path, st.Size(), d.Size)
	}

	return nil
}
