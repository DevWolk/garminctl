package http

import (
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
)

func TestSendNoteNamesWhatWasWrittenAndWhatWasNot(t *testing.T) {
	t.Parallel()

	written, failed := workouts.PulledFile{Path: "GARMIN/NewFiles/1.FIT"}, workouts.PulledFile{Error: "watch is full"}

	for name, tt := range map[string]struct {
		pulled []workouts.PulledFile
		err    error
		want   string
	}{
		"written":              {pulled: []workouts.PulledFile{written}, want: "Written to the watch; unplug it to see the workout under Training > Workouts."},
		"one of two":           {pulled: []workouts.PulledFile{written, failed}, want: "Written to the watch; unplug it to see the workout under Training > Workouts. Another file from the queue was not delivered: watch is full."},
		"not written":          {pulled: []workouts.PulledFile{failed}, want: "The delivery to the watch is not complete: watch is full. Sync later to try again."},
		"nothing came yet":     {want: "Queued for the watch; Sync later or let the phone deliver it."},
		"ended early":          {pulled: []workouts.PulledFile{written, failed}, err: errors.New("watch disconnected"), want: "Sending to the watch failed: watch disconnected."},
		"ended before a file":  {err: errors.New("no watch"), want: "Sending to the watch failed: no watch."},
		"ended after the last": {pulled: []workouts.PulledFile{written}, err: errors.New("watch disconnected"), want: "Sending to the watch failed: watch disconnected."},
	} {
		if got := sendNote(tt.pulled, tt.err); got != tt.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
