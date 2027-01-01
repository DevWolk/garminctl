package wpd

import (
	"context"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// bridgeStarts gives a Host test processes instead of PowerShell and remembers them.
type bridgeStarts struct {
	t       *testing.T
	bridges []*Bridge
}

func (s *bridgeStarts) start(context.Context) (*Bridge, error) {
	b := testProcessBridge(s.t, "normal")
	s.bridges = append(s.bridges, b)

	return b, nil
}

func (s *bridgeStarts) findNoWatch(h *Host) {
	s.t.Helper()

	if d, err := h.Open(s.t.Context(), ""); err == nil {
		s.t.Fatalf("opened %+v although no device is listed", d.Info())
	}
}

func TestHostAsksTheSameBridgeUntilAWatchIsThere(t *testing.T) {
	t.Parallel()

	starts := &bridgeStarts{t: t}
	h := &Host{start: starts.start}

	for range 3 {
		starts.findNoWatch(h)
	}

	if len(starts.bridges) != 1 {
		t.Fatalf("%d bridges started for three attempts", len(starts.bridges))
	}

	if err := h.Close(); err != nil {
		t.Fatal(err)
	}

	assertBridgeStopped(t, starts.bridges[0])

	// A call that is still under way when the program ends leaves nothing behind.
	starts.findNoWatch(h)
	assertBridgeStopped(t, starts.bridges[1])
}

func TestHostReplacesAnIdleBridgeWhoseProcessEnded(t *testing.T) {
	t.Parallel()

	starts := &bridgeStarts{t: t}
	h := &Host{start: starts.start}

	starts.findNoWatch(h)

	if err := starts.bridges[0].kill(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-starts.bridges[0].processDone:
	case <-time.After(testdump.Patience):
		t.Fatal("the killed process did not end")
	}

	starts.findNoWatch(h)

	if len(starts.bridges) != 2 {
		t.Fatalf("%d bridges started, want a new one", len(starts.bridges))
	}

	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestHostGivesItsBridgeToTheOpenedWatch(t *testing.T) {
	t.Parallel()

	b, _ := scriptedBridge(`{"id":1,"ok":true,"devices":[]}` + "\n" +
		`{"id":2,"ok":true,"devices":[{"id":"usb#vid_091e","name":" Watch "}]}` + "\n" +
		`{"id":3,"ok":true}` + "\n")
	h := &Host{start: func(context.Context) (*Bridge, error) { return b, nil }}

	if _, err := h.Open(t.Context(), ""); err == nil {
		t.Fatal("opened a watch that is not listed")
	}

	d, err := h.Open(t.Context(), "")
	if err != nil || d.Info().Name != "Watch" {
		t.Fatalf("Open = %+v, %v", d, err)
	}

	if err := h.Close(); err != nil {
		t.Fatal(err)
	}

	if b.closed.Load() {
		t.Fatal("closing the host closed the bridge of an open watch")
	}

	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}
