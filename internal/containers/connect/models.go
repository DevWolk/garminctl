// Package connect owns Garmin Connect synchronization contracts.
package connect

import (
	"cmp"
	"fmt"
)

// PulledFile is one message delivered to the watch.
type PulledFile struct {
	MessageID int64  `json:"messageId"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Bytes     int    `json:"bytes"`
	Error     string `json:"error,omitempty"`
	Skipped   string `json:"skipped,omitempty"` // why a message was acknowledged without writing it
	Waited    bool   `json:"waited,omitempty" jsonschema:"it was queued before the file that was asked for"`
}

// Outcome is what became of a file that Connect was asked to queue. It is empty while
// Connect has not queued the file.
type Outcome struct {
	Written bool
	Failure string // why the file is not on the watch, or Connect not told that it is
	Waited  string // why a file that waited before it is not
}

// OutcomeOf reads the files of a delivery.
func OutcomeOf(files []PulledFile) Outcome {
	var out Outcome

	for _, f := range files {
		switch {
		case f.Waited:
			out.Waited = cmp.Or(out.Waited, f.Error)
		case f.Error != "":
			out.Failure = cmp.Or(out.Failure, f.Error)
		case f.Path != "":
			out.Written = true
		}
	}

	return out
}

// line describes the delivery in the log of a sync.
func (p PulledFile) line() string {
	switch {
	case p.Error != "":
		return fmt.Sprintf("%s (%s): %s", p.Name, p.Type, p.Error)
	case p.Skipped != "":
		return fmt.Sprintf("%s (%s): skipped, %s", p.Name, p.Type, p.Skipped)
	default:
		return fmt.Sprintf("%s (%s) -> %s", p.Name, p.Type, p.Path)
	}
}

// Written counts the deliveries that are complete and returns the first error of the
// others. A file that was written, but not reported to Connect, has a Path and an Error.
func Written(files []PulledFile) (count int, failure string) {
	for _, f := range files {
		switch {
		case f.Error == "" && f.Path != "":
			count++
		case failure == "" && f.Error != "":
			failure = f.Error
		}
	}

	return count, failure
}
