package apps

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// IN.BIN layouts an arrangement can be written in; see docs/formats.md.
const (
	// LayoutRegistry is OUT.BIN's own shape, so changes to order, visibility and
	// favourites add up in one pending file.
	LayoutRegistry = "registry"
	// LayoutRequest is root.3 -> 5 -> repeated 1 {1 id, 2 type, 3 disabled,
	// 4 favourite}, listing every entry in the new order. It takes one
	// arrangement per unplug.
	LayoutRequest = "request"
)

// Arrangement places entries of one kind first, or right before another entry,
// in the given order, and marks favourites.
type Arrangement struct {
	Layout      string
	Kind        string   // app, glance, activity, ...
	Order       []string // refs placed first; the others keep their order after them
	Before      string   // ref the entries of Order go before instead of first
	Favourite   []string
	Unfavourite []string
}

// ArrangeResult is what IN.BIN now holds for the kind.
type ArrangeResult struct {
	Layout    string   `json:"layout"`
	Kind      string   `json:"kind"`
	Order     []string `json:"order"`               // names of the kind's entries in the new order
	Favourite []string `json:"favourite,omitempty"` // names of the kind's entries the file marks
	Backup    string   `json:"backup"`
}

// ArrangeAction writes an arrangement to IN.BIN. The registry layout builds on
// a pending IN.BIN as VisibilityAction does; the request layout refuses one,
// since the two layouts cannot be combined. The registry and the pending file
// are backed up first.
type ArrangeAction struct{ backups BackupDir }

type registryEntry struct {
	app    App
	fields []pbField
	slot   int // place in the registry, which tells entries apart
}

// Run stages the arrangement using the caller's leased Session.
func (act ArrangeAction) Run(ctx context.Context, sess *watchsession.Session, a Arrangement) (*ArrangeResult, error) {
	if a.Layout == "" {
		a.Layout = LayoutRegistry
	}

	if err := a.validate(); err != nil {
		return nil, err
	}

	out, pending, err := readRegistryQueue(ctx, sess)
	if err != nil {
		return nil, err
	}

	if a.Layout == LayoutRequest && pending != nil {
		return nil, refusal.Conflictf("the request layout cannot be added to the changes waiting in GARMIN/Apps/IN.BIN; unplug the watch or cancel them first")
	}

	in, ordered, err := a.encode(queueBase(out, pending))
	if err != nil {
		return nil, inQueue(err, pending)
	}

	backup, err := stageRegistry(ctx, act.backups, sess, out, pending, in)
	if err != nil {
		return nil, err
	}

	res := &ArrangeResult{Layout: a.Layout, Kind: ordered[0].app.TypeName, Backup: backup}

	for _, e := range ordered {
		res.Order = append(res.Order, e.app.Name)

		if e.app.Favourite {
			res.Favourite = append(res.Favourite, e.app.Name)
		}
	}

	return res, nil
}

func (a Arrangement) validate() error {
	switch {
	case a.Layout != LayoutRegistry && a.Layout != LayoutRequest:
		return refusal.Invalidf("layout is %s or %s", LayoutRegistry, LayoutRequest)
	case len(a.Order)+len(a.Favourite)+len(a.Unfavourite) == 0:
		return refusal.Invalidf("name entries to order or mark as favourites")
	case a.Before != "" && len(a.Order) == 0:
		return refusal.Invalidf("name the entries to move before %s", a.Before)
	}

	return nil
}

// encode builds the IN.BIN for the arrangement from the registry it changes.
// The returned entries carry the favourite marks the file sets.
func (a Arrangement) encode(base []byte) ([]byte, []registryEntry, error) {
	entries, err := registryEntries(base)
	if err != nil {
		return nil, nil, err
	}

	ordered, err := arrange(entries, a)
	if err != nil {
		return nil, nil, err
	}

	favourites, err := favouriteFlags(ordered, a)
	if err != nil {
		return nil, nil, err
	}

	if a.Layout == LayoutRequest {
		in, err := requestLayout(entries, ordered, favourites)

		for i := range ordered {
			ordered[i].app.Favourite = favourites[ordered[i].slot]
		}

		return in, ordered, err
	}

	for i, e := range ordered {
		on, named := favourites[e.slot]
		if !named {
			continue
		}

		if !setFlag(e.fields, fieldFavourite, on) {
			return nil, nil, refusal.Unsupportedf("%s has no favourite field in the registry", e.app.Name)
		}

		ordered[i].app.Favourite = on
	}

	in, err := reorderRegistry(base, ordered)

	return in, ordered, err
}

// registryEntries lists the entries of a registry in order with their raw
// fields, after checking that the registry re-encodes byte for byte.
func registryEntries(out []byte) ([]registryEntry, error) {
	var entries []registryEntry

	identity, err := rewriteApps(out, func(app App, f []pbField) ([]pbField, error) {
		entries = append(entries, registryEntry{app: app, fields: f, slot: len(entries)})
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

// arrange returns the entries of the kind with the named ones first, or right
// before a.Before, in the given order; the rest keep their current order.
func arrange(entries []registryEntry, a Arrangement) ([]registryEntry, error) {
	var ofKind []registryEntry

	for _, e := range entries {
		if strings.EqualFold(e.app.TypeName, a.Kind) {
			ofKind = append(ofKind, e)
		}
	}

	if len(ofKind) == 0 {
		return nil, refusal.Invalidf("the app list has no %q entries", a.Kind)
	}

	var named []registryEntry

	sameAs := func(e registryEntry) func(registryEntry) bool {
		return func(o registryEntry) bool { return o.slot == e.slot }
	}

	for _, ref := range a.Order {
		e, err := findEntry(ofKind, ref)
		if err != nil {
			return nil, err
		}

		if slices.ContainsFunc(named, sameAs(e)) {
			return nil, refusal.Invalidf("%q is named twice", ref)
		}

		named = append(named, e)
	}

	rest := slices.DeleteFunc(slices.Clone(ofKind), func(e registryEntry) bool { return slices.ContainsFunc(named, sameAs(e)) })
	position := 0

	if a.Before != "" {
		e, err := findEntry(ofKind, a.Before)
		if err != nil {
			return nil, err
		}

		if position = slices.IndexFunc(rest, sameAs(e)); position < 0 {
			return nil, refusal.Invalidf("%q cannot go before itself", a.Before)
		}
	}

	return slices.Insert(rest, position, named...), nil
}

// findEntry finds the one entry ref names among entries of one kind.
func findEntry(entries []registryEntry, ref string) (registryEntry, error) {
	var found []registryEntry

	for _, e := range entries {
		if matchesApp(e.app, ref) {
			found = append(found, e)
		}
	}

	switch len(found) {
	case 0:
		return registryEntry{}, refusal.Missingf("the app list has no %s entry %q", entries[0].app.TypeName, ref)
	case 1:
		return found[0], nil
	}

	return registryEntry{}, severalEntries(ref, found)
}

// favouriteFlags resolves the favourite and unfavourite refs to slots.
func favouriteFlags(of []registryEntry, a Arrangement) (map[int]bool, error) {
	flags := map[int]bool{}

	for _, set := range []struct {
		refs []string
		on   bool
	}{{a.Favourite, true}, {a.Unfavourite, false}} {
		for _, ref := range set.refs {
			e, err := findEntry(of, ref)
			if err != nil {
				return nil, err
			}

			if _, dup := flags[e.slot]; dup {
				return nil, refusal.Invalidf("%q is named twice", ref)
			}

			flags[e.slot] = set.on
		}
	}

	return flags, nil
}

// reorderRegistry writes the kind's entries into their slots in the new
// order; every other byte is kept.
func reorderRegistry(base []byte, ordered []registryEntry) ([]byte, error) {
	kind := ordered[0].app.TypeName
	next := 0

	return rewriteApps(base, func(app App, f []pbField) ([]pbField, error) {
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
func requestLayout(entries, ordered []registryEntry, favourites map[int]bool) ([]byte, error) {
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
			return nil, refusal.Unsupportedf("%s has no 16-byte id in the registry", e.app.Name)
		}

		item := []pbField{
			{num: 1, wire: 2, data: id},
			{num: 2, wire: 0, varint: uint64(e.app.Type)}, //nolint:gosec // registry types are small non-negative numbers parsed from a varint
			{num: 3, wire: 0, varint: boolVarint(e.app.Hidden)},
		}

		if fav, ok := favourites[e.slot]; ok {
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
