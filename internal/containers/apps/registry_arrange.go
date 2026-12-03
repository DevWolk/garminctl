package apps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// IN.BIN layouts an arrangement can be written in. Which one the watch
// follows for order and favourites is still to be tested; see docs/formats.md.
const (
	// LayoutRegistry is OUT.BIN's own shape with the entries of one kind
	// reordered; it has no known favourite field.
	LayoutRegistry = "registry"
	// LayoutRequest is root.3 -> 5 -> repeated 1 {1 id, 2 type, 3 disabled,
	// 4 favourite}, listing every entry in the new order.
	LayoutRequest = "request"
)

// Arrangement places entries of one kind first, in the given order, and marks
// favourites.
type Arrangement struct {
	Layout      string
	Kind        string   // app, glance, activity, ...
	Order       []string // refs placed first; the others keep their order after them
	Favourite   []string
	Unfavourite []string
}

// ArrangeResult is what IN.BIN now holds for the kind.
type ArrangeResult struct {
	Layout    string   `json:"layout"`
	Kind      string   `json:"kind"`
	Order     []string `json:"order"` // names of the kind's entries in the new order
	Favourite []string `json:"favourite,omitempty"`
	Backup    string   `json:"backup"`
}

// ArrangeAction writes an arrangement to IN.BIN. It refuses while an IN.BIN
// is pending, since the two layouts cannot be combined, and backs up OUT.BIN
// first as VisibilityAction does.
type ArrangeAction struct{}

type registryEntry struct {
	app    App
	fields []pbField
}

// Run stages the arrangement using the caller's leased Session.
func (ArrangeAction) Run(ctx context.Context, sess *watchsession.Session, a Arrangement) (*ArrangeResult, error) {
	if a.Layout == "" {
		a.Layout = LayoutRegistry
	}

	if err := a.validate(); err != nil {
		return nil, err
	}

	if pending, err := sess.ReadFile(ctx, PathAppsIn); err == nil && len(pending) > 0 {
		return nil, errors.New("GARMIN/Apps/IN.BIN is waiting for the unplug; unplug the watch or cancel it first")
	} else if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("read pending %s: %w", PathAppsIn, err)
	}

	out, err := sess.ReadThrough(ctx, PathAppsConfig, false)
	if err != nil {
		return nil, err
	}

	in, ordered, favourites, err := a.encode(out)
	if err != nil {
		return nil, err
	}

	backup, err := backupRegistry(out, nil)
	if err != nil {
		return nil, fmt.Errorf("back up app registry before staging changes: %w", err)
	}

	if err := sess.WriteFile(ctx, PathAppsIn, in); err != nil {
		return nil, err
	}

	res := &ArrangeResult{Layout: a.Layout, Kind: ordered[0].app.TypeName, Backup: backup}

	for _, e := range ordered {
		res.Order = append(res.Order, e.app.Name)

		if favourites[entryRef(e.app)] {
			res.Favourite = append(res.Favourite, e.app.Name)
		}
	}

	return res, nil
}

func (a Arrangement) validate() error {
	switch {
	case a.Layout != LayoutRegistry && a.Layout != LayoutRequest:
		return fmt.Errorf("layout is %s or %s", LayoutRegistry, LayoutRequest)
	case a.Layout == LayoutRegistry && len(a.Favourite)+len(a.Unfavourite) > 0:
		return errors.New("the registry layout has no known favourite field; use the request layout for favourites")
	case len(a.Order)+len(a.Favourite)+len(a.Unfavourite) == 0:
		return errors.New("name entries to order or mark as favourites")
	}

	return nil
}

// encode builds the IN.BIN for the arrangement from OUT.BIN.
func (a Arrangement) encode(out []byte) ([]byte, []registryEntry, map[string]bool, error) {
	entries, err := registryEntries(out)
	if err != nil {
		return nil, nil, nil, err
	}

	ordered, err := arrange(entries, a.Kind, a.Order)
	if err != nil {
		return nil, nil, nil, err
	}

	favourites, err := favouriteFlags(ordered, a)
	if err != nil {
		return nil, nil, nil, err
	}

	var in []byte

	if a.Layout == LayoutRegistry {
		in, err = reorderRegistry(out, ordered)
	} else {
		in, err = requestLayout(entries, ordered, favourites)
	}

	return in, ordered, favourites, err
}

// registryEntries lists the entries of OUT.BIN in order with their raw
// fields, after checking that the registry re-encodes byte for byte.
func registryEntries(out []byte) ([]registryEntry, error) {
	var entries []registryEntry

	identity, err := rewriteApps(out, func(app App, f []pbField) ([]pbField, error) {
		entries = append(entries, registryEntry{app: app, fields: f})
		return f, nil
	})
	if err != nil {
		return nil, err
	}

	if string(identity) != string(out) {
		return nil, errors.New("the app registry does not re-encode byte for byte; refusing to write one the watch might not recognise")
	}

	return entries, nil
}

// arrange returns the entries of kind with the named ones first, in the
// given order, and the rest after them in their current order.
func arrange(entries []registryEntry, kind string, refs []string) ([]registryEntry, error) {
	var of []registryEntry

	for _, e := range entries {
		if strings.EqualFold(e.app.TypeName, kind) {
			of = append(of, e)
		}
	}

	if len(of) == 0 {
		return nil, fmt.Errorf("the watch's app registry has no %q entries", kind)
	}

	var first []registryEntry

	for _, ref := range refs {
		i, err := findEntry(of, ref)
		if err != nil {
			return nil, err
		}

		if slices.ContainsFunc(first, func(e registryEntry) bool { return entryRef(e.app) == entryRef(of[i].app) }) {
			return nil, fmt.Errorf("%q is named twice", ref)
		}

		first = append(first, of[i])
	}

	rest := slices.DeleteFunc(slices.Clone(of), func(e registryEntry) bool {
		return slices.ContainsFunc(first, func(f registryEntry) bool { return entryRef(f.app) == entryRef(e.app) })
	})

	return append(first, rest...), nil
}

// findEntry finds the one entry ref names among entries of one kind.
func findEntry(of []registryEntry, ref string) (int, error) {
	found := -1

	for i, e := range of {
		if !matchesApp(e.app, ref) {
			continue
		}

		if found >= 0 {
			return 0, fmt.Errorf("%q matches several %s entries; use its id", ref, e.app.TypeName)
		}

		found = i
	}

	if found < 0 {
		return 0, fmt.Errorf("%q is not a %s in the watch's app registry", ref, of[0].app.TypeName)
	}

	return found, nil
}

// favouriteFlags resolves the favourite and unfavourite refs to entry refs.
func favouriteFlags(of []registryEntry, a Arrangement) (map[string]bool, error) {
	flags := map[string]bool{}

	for _, set := range []struct {
		refs []string
		on   bool
	}{{a.Favourite, true}, {a.Unfavourite, false}} {
		for _, ref := range set.refs {
			i, err := findEntry(of, ref)
			if err != nil {
				return nil, err
			}

			key := entryRef(of[i].app)
			if _, dup := flags[key]; dup {
				return nil, fmt.Errorf("%q is named twice", ref)
			}

			flags[key] = set.on
		}
	}

	return flags, nil
}

// reorderRegistry writes the kind's entries into their slots in the new
// order; every other byte of OUT.BIN is kept.
func reorderRegistry(out []byte, ordered []registryEntry) ([]byte, error) {
	kind := ordered[0].app.TypeName
	next := 0

	return rewriteApps(out, func(app App, f []pbField) ([]pbField, error) {
		if app.TypeName != kind {
			return f, nil
		}

		e := ordered[next]
		next++

		return e.fields, nil
	})
}

// requestLayout lists every entry, the kind's in the new order, as
// {1 id, 2 type, 3 disabled, 4 favourite}. Favourite is written only for the
// entries named; the others leave it out.
func requestLayout(entries, ordered []registryEntry, favourites map[string]bool) ([]byte, error) {
	kind := ordered[0].app.TypeName
	next := 0

	var list []pbField

	for _, e := range entries {
		if e.app.TypeName == kind {
			e = ordered[next]
			next++
		}

		id := fieldBytes(e.fields, 1)
		if len(id) != 16 {
			return nil, fmt.Errorf("%s has no 16-byte id in the registry", e.app.Name)
		}

		item := []pbField{
			{num: 1, wire: 2, data: id},
			{num: 2, wire: 0, varint: uint64(e.app.Type)}, //nolint:gosec // registry types are small non-negative numbers parsed from a varint
			{num: 3, wire: 0, varint: boolVarint(e.app.Hidden)},
		}

		if fav, ok := favourites[entryRef(e.app)]; ok {
			item = append(item, pbField{num: 4, wire: 0, varint: boolVarint(fav)})
		}

		list = append(list, pbField{num: 1, wire: 2, data: pbEncode(item)})
	}

	return pbEncode([]pbField{{num: 3, wire: 2, data: pbEncode([]pbField{{num: 5, wire: 2, data: pbEncode(list)}})}}), nil
}

func fieldBytes(f []pbField, num uint64) []byte {
	for _, x := range f {
		if x.num == num && x.wire == 2 {
			return x.data
		}
	}

	return nil
}

func boolVarint(b bool) uint64 {
	if b {
		return 1
	}

	return 0
}

// requestEntry is one entry of a request-layout IN.BIN.
type requestEntry struct {
	id             string
	kind           int
	disabled       bool
	favourite, set bool
}

// parseRequestLayout reads a request-layout IN.BIN; ok is false for any other
// shape.
func parseRequestLayout(b []byte) ([]requestEntry, bool) {
	root, err := pbFields(b)
	if err != nil {
		return nil, false
	}

	var out []requestEntry

	found := false

	for _, r := range root {
		cfg, err := pbFields(r.data)
		if r.num != 3 || r.wire != 2 || err != nil {
			continue
		}

		for _, c := range cfg {
			list, err := pbFields(c.data)
			if c.num != 5 || c.wire != 2 || err != nil {
				continue
			}

			found = true

			for _, item := range list {
				if e, ok := parseRequestEntry(item); ok {
					out = append(out, e)
				}
			}
		}
	}

	return out, found
}

func parseRequestEntry(item pbField) (requestEntry, bool) {
	fields, err := pbFields(item.data)
	if item.num != 1 || item.wire != 2 || err != nil {
		return requestEntry{}, false
	}

	var app App

	var e requestEntry

	for _, f := range fields {
		switch {
		case f.num == 1:
			_ = app.setField(f)
			e.id = app.ID
		case f.num == 2 && f.wire == 0:
			if app.setField(f) == nil {
				e.kind = app.Type
			}
		case f.num == 3 && f.wire == 0:
			e.disabled = f.varint != 0
		case f.num == 4 && f.wire == 0:
			e.favourite, e.set = f.varint != 0, true
		}
	}

	return e, e.id != ""
}
