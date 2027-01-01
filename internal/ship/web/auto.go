package web

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Auto-sync watches for USB connections, syncs when signed in to Connect,
// checks software updates and sends desktop notifications.

const (
	watchTick    = 5 * time.Second
	probeTimeout = 30 * time.Second
	maxEvents    = 30
)

type autoEvent struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"` // plugged, unplugged, synced, error; the last two tell what came of a plug-in
	Text string    `json:"text"`
}

type autoState struct {
	mu      sync.Mutex
	Enabled bool        `json:"enabled"`
	Events  []autoEvent `json:"events"`
}

func (s *Server) autoSnapshot() map[string]any {
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()

	ev := make([]autoEvent, len(s.auto.Events))
	copy(ev, s.auto.Events)

	return map[string]any{"enabled": s.auto.Enabled, "events": ev}
}

func (s *Server) autoNote(ctx context.Context, kind, text string, notifyUser bool) {
	s.auto.mu.Lock()

	s.auto.Events = append(s.auto.Events, autoEvent{At: time.Now(), Kind: kind, Text: text})
	if len(s.auto.Events) > maxEvents {
		s.auto.Events = s.auto.Events[len(s.auto.Events)-maxEvents:]
	}

	s.auto.mu.Unlock()

	if notifyUser && s.notify != nil {
		s.notify(ctx, "garminctl", text)
	}
}

type watchState struct {
	connected bool
	misses    int
	observed  watchsession.ConnectionEpoch
}

// watch polls for the watch and reacts to plug and unplug. It returns when
// ctx ends.
func (s *Server) watch(ctx context.Context) {
	var (
		state   watchState
		actions sync.WaitGroup
	)
	defer actions.Wait()

	tick := time.NewTicker(s.watchEvery)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}

		epoch, name, ok := s.pollConnection(ctx, &state)
		if !ok {
			continue
		}

		s.autoNote(ctx, "plugged", name+" connected over USB", false)

		release, err := s.manager.Gate().EnterJob(ctx)
		if err != nil {
			continue
		}

		actions.Go(func() { defer release(); s.autoActions(ctx, epoch, name) })
	}
}

func (s *Server) pollConnection(ctx context.Context, state *watchState) (watchsession.ConnectionEpoch, string, bool) {
	epoch := s.manager.CurrentEpoch()
	if epoch != 0 {
		state.connected = s.probe(ctx, state.connected && state.observed == epoch)
		if !state.connected || state.observed == epoch {
			return 0, "", false
		}
	} else {
		if state.connected {
			s.autoNote(ctx, "unplugged", "Watch unplugged", false)
		}

		state.connected = false

		state.misses++
		if state.misses%2 != 0 {
			return 0, "", false
		}
	}

	epoch, name, ok := s.tryOpen(ctx, epoch)
	if !ok {
		return 0, "", false
	}

	state.observed, state.connected = epoch, true

	return epoch, name, true
}

// probe checks that an open device still answers. Only a broken transport
// drops the session; other errors retain the previous connection state.
// It returns the new connected state.
func (s *Server) probe(ctx context.Context, connected bool) bool {
	cctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	observation, _ := s.manager.ProbeIfIdle(cctx, s.probeQuiet)
	switch observation {
	case watchsession.ProbeDisconnected:
		if connected {
			s.autoNote(ctx, "unplugged", "Watch unplugged", false)
		}

		return false
	case watchsession.ProbeConnected:
		return true
	default:
		return connected
	}
}

func (s *Server) tryOpen(ctx context.Context, expected watchsession.ConnectionEpoch) (watchsession.ConnectionEpoch, string, bool) {
	var epoch watchsession.ConnectionEpoch

	s.manager.Allow() // automatic sync takes every watch that is there

	name, err := s.manager.UseAt(ctx, expected, func(ctx context.Context, sess *watchsession.Session) (string, error) {
		epoch = sess.Epoch()

		ctx, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()

		model, err := s.features.WatchModel(ctx, sess)
		if errors.Is(err, device.ErrDisconnected) {
			return "", err
		}

		return cmp.Or(model, "Watch"), nil // a watch that does not tell its model is connected all the same
	})

	return epoch, name, err == nil && ctx.Err() == nil
}

// autoActions syncs a watch that was plugged in, checks for updates and tells what came
// of both.
func (s *Server) autoActions(ctx context.Context, epoch watchsession.ConnectionEpoch, name string) {
	parts, failed := s.features.AutoSync(ctx, epoch)
	updates, err := s.features.SoftwareUpdates(ctx, epoch)

	if ctx.Err() != nil {
		return // the server ends, which cut them short
	}

	switch {
	case err != nil:
		if len(parts) == 0 {
			parts = append(parts, "synced")
		}

		parts = append(parts, "update check failed: "+reason(err))
	case len(updates) > 0:
		parts = append(parts, "update available: "+strings.Join(updates, ", "))
	case len(parts) == 0:
		parts = append(parts, "synced, nothing new")
	}

	kind := "synced"
	if failed {
		kind = "error"
	}

	s.autoNote(ctx, kind, name+": "+strings.Join(parts, "; "), true)
}

// reason is why an update check failed, short enough for a notification: without the
// address of the request, and of a lost watch only that.
func reason(err error) string {
	if errors.Is(err, device.ErrDisconnected) {
		return device.ErrDisconnected.Error()
	}

	if request, ok := errors.AsType[*url.Error](err); ok {
		return request.Err.Error()
	}

	return err.Error()
}
