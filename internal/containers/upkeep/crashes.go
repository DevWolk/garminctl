// Package upkeep owns watch upkeep over USB: crash reports, storage by kind,
// memory dumps and satellite (ephemeris) data.
package upkeep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Watch folders and limits this feature uses.
const (
	debugDir    = "Garmin/Debug"
	dumpDir     = debugDir + "/dump"
	maxLogBytes = 1 << 20
	mergeWindow = time.Minute
	maxDepth    = 6
	minEpochMs  = 1_000_000_000_000 // 2001-09-09; smaller values are not wall-clock times
)

var errLogs = []string{"err_log.txt", "err_log.bak"}

// Crash is one entry of the watch's error log. Entries of the same cause and
// software version within one minute are merged into one with a count.
type Crash struct {
	Time            string `json:"time,omitempty"` // RFC 3339, UTC; empty when the log gives no wall-clock time
	Cause           string `json:"cause"`
	SoftwareVersion string `json:"softwareVersion,omitempty"`
	Count           int    `json:"count"`
}

// DebugFile is a file in the watch's debug folder.
type DebugFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified,omitempty"`
	Kind     string `json:"kind"` // crash log, memory dump, event log or other
}

// CrashReport is what the watch recorded about its own failures.
type CrashReport struct {
	Crashes []Crash     `json:"crashes"`
	Files   []DebugFile `json:"files"`
	Notes   []string    `json:"notes,omitempty"`
}

// CrashesAction reads the error logs in Garmin/Debug. Unit IDs, program
// counters and backtraces (proprietary_info) are left out.
type CrashesAction struct{}

// Run reads err_log.txt and err_log.bak and lists the debug folder.
func (CrashesAction) Run(ctx context.Context, sess *watchsession.Session) (*CrashReport, error) {
	files, err := walk(ctx, sess, debugDir, 0)
	if err != nil && !errors.Is(err, device.ErrNotFound) {
		return nil, err
	}

	report := &CrashReport{Crashes: []Crash{}, Files: []DebugFile{}}

	var raw []Crash

	for _, f := range files {
		df := DebugFile{Path: f.path, Size: f.Size, Modified: f.Modified, Kind: debugKind(f.path)}
		report.Files = append(report.Files, df)

		if df.Kind != kindCrashLog || path.Dir(f.path) != debugDir {
			continue
		}

		if f.Size > maxLogBytes {
			report.Notes = append(report.Notes, f.path+" is larger than 1 MiB and was not read")
			continue
		}

		data, err := sess.ReadFile(ctx, f.path)
		if err != nil {
			return nil, err
		}

		entries, err := parseErrLog(data)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: %v", f.path, err))
			continue
		}

		raw = append(raw, entries...)
	}

	report.Crashes = mergeCrashes(raw)

	return report, nil
}

// Kinds of debug files.
const (
	kindCrashLog = "crash log"
	kindDump     = "memory dump"
	kindEventLog = "event log"
	kindOther    = "other"
)

func debugKind(p string) string {
	name := strings.ToLower(path.Base(p))

	switch {
	case isDump(p):
		return kindDump
	case slices.Contains(errLogs, name):
		return kindCrashLog
	case strings.Contains(strings.ToLower(p), "eventlog") || strings.HasSuffix(name, ".evt"):
		return kindEventLog
	}

	return kindOther
}

// parseErrLog reads the JSON list the watch keeps. Only the cause, software
// version and time are kept.
func parseErrLog(data []byte) ([]Crash, error) {
	// An empty log has no entries; a watch was seen with an empty err_log.txt.
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}

	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("not a JSON list of error entries: %w", err)
	}

	out := make([]Crash, 0, len(entries))

	for _, e := range entries {
		c := Crash{Cause: text(e["error_cause"]), SoftwareVersion: text(e["system_version"]), Count: 1}
		if c.Cause == "" {
			c.Cause = "unknown"
		}

		if ms, ok := number(e["ms_since_epoch"]); ok && ms >= minEpochMs {
			c.Time = time.UnixMilli(ms).UTC().Format(time.RFC3339)
		}

		out = append(out, c)
	}

	return out, nil
}

// text returns a JSON string or number as text.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}

	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}

	return ""
}

func number(raw json.RawMessage) (int64, bool) {
	s := text(raw)
	if s == "" {
		return 0, false
	}

	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}

	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f > math.MaxInt64 || f < 0 {
		return 0, false
	}

	return int64(f), true
}

// mergeCrashes sorts entries newest first and merges those of the same cause
// and version less than a minute apart; entries without a time are merged
// only with identical ones.
func mergeCrashes(in []Crash) []Crash {
	slices.SortStableFunc(in, func(a, b Crash) int { return strings.Compare(b.Time, a.Time) })

	out := []Crash{}

	for _, c := range in {
		if n := len(out); n > 0 && sameCrash(out[n-1], c) {
			out[n-1].Count++
			continue
		}

		out = append(out, c)
	}

	return out
}

func sameCrash(a, b Crash) bool {
	if a.Cause != b.Cause || a.SoftwareVersion != b.SoftwareVersion {
		return false
	}

	if a.Time == "" || b.Time == "" {
		return a.Time == b.Time
	}

	ta, errA := time.Parse(time.RFC3339, a.Time)
	tb, errB := time.Parse(time.RFC3339, b.Time)

	return errA == nil && errB == nil && ta.Sub(tb).Abs() < mergeWindow
}

// found is a file found by walk.
type found struct {
	device.Entry

	path string
}

// walk lists the files under dir, depth folders deep at most.
func walk(ctx context.Context, sess *watchsession.Session, dir string, depth int) ([]found, error) {
	entries, err := sess.List(ctx, dir)
	if err != nil {
		return nil, err
	}

	// Listing order depends on the file system; name order keeps reports stable.
	entries = slices.Clone(entries)
	slices.SortFunc(entries, func(a, b device.Entry) int { return strings.Compare(a.Name, b.Name) })

	var out []found

	for _, e := range entries {
		p := dir + "/" + e.Name
		if !e.Dir {
			out = append(out, found{Entry: e, path: p})
			continue
		}

		if depth+1 >= maxDepth {
			continue
		}

		sub, err := walk(ctx, sess, p, depth+1)
		if err != nil && !errors.Is(err, device.ErrNotFound) {
			return nil, err
		}

		out = append(out, sub...)
	}

	return out, nil
}
