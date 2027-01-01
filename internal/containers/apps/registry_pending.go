package apps

import (
	"context"
	"errors"
	"slices"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ErrUnreadableQueue means that something waits in IN.BIN, but not what it changes.
var ErrUnreadableQueue = errors.New("the app changes that wait in " + PathAppsIn + " cannot be read; cancel them first")

// parseQueue reads the registry that waits in IN.BIN.
func parseQueue(pending []byte) ([]App, error) {
	next, err := parseAppsConfig(pending)
	if err != nil {
		return nil, refusal.Conflictf("%w (%w)", ErrUnreadableQueue, err)
	}

	return next, nil
}

// PendingRegistryAction lists what IN.BIN will change when the watch is unplugged.
type PendingRegistryAction struct{}

// Run compares the current and pending registries.
func (PendingRegistryAction) Run(ctx context.Context, sess *watchsession.Session) (*PendingChanges, error) {
	none := &PendingChanges{Entries: []AppChange{}, Order: []KindOrder{}}

	pending, err := sess.ReadFile(ctx, PathAppsIn)
	if err != nil && !isNotFound(err) {
		return nil, err
	}

	if len(pending) == 0 {
		return none, nil
	}

	cur, err := readRegistry(ctx, sess)
	if err != nil {
		return nil, err
	}

	if req, ok := parseRequestLayout(pending); ok {
		return registryChanges(cur, requestedApps(cur, req)), nil
	}

	next, err := parseQueue(pending)
	if err != nil {
		return nil, err
	}

	return registryChanges(cur, next), nil
}

// requestedApps is the registry a request-layout IN.BIN asks for.
func requestedApps(cur []App, req []requestEntry) []App {
	var next []App

	for _, r := range req {
		i := slices.IndexFunc(cur, func(a App) bool { return a.ID == r.id && a.Type == r.kind })
		if i < 0 {
			continue
		}

		a := cur[i]
		a.Hidden = r.disabled

		if r.set {
			a.Favourite = r.favourite
		}

		next = append(next, a)
	}

	return next
}

// registryChanges compares the entries both registries have.
func registryChanges(cur, next []App) *PendingChanges {
	changes := &PendingChanges{Entries: []AppChange{}, Order: []KindOrder{}}

	was := map[string]App{}
	for _, a := range cur {
		was[entryRef(a)] = a
	}

	will := map[string]bool{}

	var kinds []string

	for _, a := range next {
		w, ok := was[entryRef(a)]
		if !ok {
			continue
		}

		will[entryRef(a)] = true

		if !slices.Contains(kinds, a.TypeName) {
			kinds = append(kinds, a.TypeName)
		}

		c := AppChange{ID: a.ID, Name: a.Name, TypeName: a.TypeName}
		if w.Hidden != a.Hidden {
			c.Hidden = &a.Hidden
		}

		if w.Favourite != a.Favourite {
			c.Favourite = &a.Favourite
		}

		if c.Hidden != nil || c.Favourite != nil {
			changes.Entries = append(changes.Entries, c)
		}
	}

	for _, kind := range kinds {
		before := orderOf(cur, kind, func(a App) bool { return will[entryRef(a)] })
		after := orderOf(next, kind, func(a App) bool { _, ok := was[entryRef(a)]; return ok })

		if !slices.Equal(before, after) {
			changes.Order = append(changes.Order, KindOrder{TypeName: kind, Apps: after})
		}
	}

	return changes
}

func orderOf(apps []App, kind string, both func(App) bool) []OrderApp {
	var order []OrderApp

	for _, a := range apps {
		if a.TypeName == kind && both(a) {
			order = append(order, OrderApp{ID: a.ID, Name: a.Name})
		}
	}

	return order
}
