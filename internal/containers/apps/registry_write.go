package apps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// PathAppsIn is the pending app registry, encoded like OUT.BIN. The watch
// applies and deletes it when the USB session ends. Field 4 controls entry
// visibility; see docs/formats.md.
const PathAppsIn = "GARMIN/Apps/IN.BIN"

// PathAppsConfig is the current installed registry.
const PathAppsConfig = watchsession.PathAppsConfig

func pbAppendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}

	return append(b, byte(v))
}

func pbEncode(fields []pbField) []byte {
	var b []byte
	for _, f := range fields {
		b = pbAppendVarint(b, f.num<<3|f.wire)
		switch f.wire {
		case 0:
			b = pbAppendVarint(b, f.varint)
		case 2:
			b = pbAppendVarint(b, uint64(len(f.data)))
			b = append(b, f.data...)
		default:
			b = append(b, f.data...)
		}
	}

	return b
}

// appEdit changes one app entry of the registry; returning nil drops it.
type appEdit func(app App, fields []pbField) ([]pbField, error)

// rewriteApps re-encodes an OUT.BIN image, letting edit change each app entry.
// Everything else is emitted as it was, a number in as few bytes as it needs.
func rewriteApps(out []byte, edit appEdit) ([]byte, error) {
	root, err := pbFields(out)
	if err != nil {
		return nil, err
	}

	for i, f := range root {
		if f.num != 3 || f.wire != 2 {
			continue
		}

		cfg, err := pbFields(f.data)
		if err != nil {
			return nil, err
		}

		for j, c := range cfg {
			if c.num != 2 || c.wire != 2 {
				continue
			}

			list, err := rewriteAppList(c.data, edit)
			if err != nil {
				return nil, err
			}

			cfg[j] = pbField{num: 2, wire: 2, data: list}
		}

		root[i] = pbField{num: 3, wire: 2, data: pbEncode(cfg)}
	}

	return pbEncode(root), nil
}

// rewriteAppList re-encodes one list message, applying edit to its App entries.
func rewriteAppList(data []byte, edit appEdit) ([]byte, error) {
	list, err := pbFields(data)
	if err != nil {
		return nil, err
	}

	var kept []pbField

	for _, e := range list {
		if e.num != 3 || e.wire != 2 {
			kept = append(kept, e)
			continue
		}

		app, err := parseApp(e.data)
		if err != nil {
			return nil, err
		}

		af, err := pbFields(e.data)
		if err != nil {
			return nil, err
		}

		nf, err := edit(app, af)
		if err != nil {
			return nil, err
		}

		if nf == nil {
			continue
		}

		kept = append(kept, pbField{num: 3, wire: 2, data: pbEncode(nf)})
	}

	return pbEncode(kept), nil
}

// matchesApp reports whether ref names the entry: its name, file id or store
// id, optionally prefixed with the entry's kind and a colon ("glance:Weather").
// The app, glance and activity entries of one app share name and ids; the kind
// tells them apart.
func matchesApp(app App, ref string) bool {
	if kind, rest, ok := strings.Cut(ref, ":"); ok && strings.EqualFold(kind, app.TypeName) && matchesEntry(app, rest) {
		return true
	}

	return matchesEntry(app, ref)
}

func matchesEntry(app App, ref string) bool {
	return strings.EqualFold(app.Name, ref) || strings.EqualFold(app.FileName, ref) || strings.EqualFold(app.ID, ref)
}

// entryRef is the ref that addresses exactly this registry entry: its kind
// and store id.
func entryRef(app App) string { return app.TypeName + ":" + app.ID }

// setFlag writes a flag field of an app entry and reports whether it exists.
func setFlag(f []pbField, num uint64, on bool) bool {
	found := false

	for i := range f {
		if f[i].num == num && f[i].wire == 0 {
			f[i].varint = boolVarint(on)
			found = true
		}
	}

	return found
}

// VisibilityAction hides an activity, glance or app from the watch's lists or
// shows it again, by writing IN.BIN with that one flag changed. A pending
// IN.BIN is used as the base, so several changes can be queued before the
// unplug that applies them. A private OUT.BIN backup in the cache directory must
// be written and read back successfully before IN.BIN is changed.
// ref matches the entry's name, file id or store id, optionally prefixed with
// its kind ("glance:", "activity:"); a ref that matches several entries is
// refused.
type VisibilityAction struct{ backups BackupDir }

// Run stages one visibility change using the caller's leased Session.
func (a VisibilityAction) Run(ctx context.Context, sess *watchsession.Session, ref string, hidden bool) (backup string, err error) {
	out, pending, err := readRegistryQueue(ctx, sess)
	if err != nil {
		return "", err
	}

	base := queueBase(out, pending)

	entries, err := registryEntries(base)
	if err != nil {
		return "", err
	}

	entries = slices.DeleteFunc(entries, func(e registryEntry) bool { return !matchesApp(e.app, ref) })

	switch len(entries) {
	case 0:
		return "", inQueue(refusal.Missingf("%q is not in the app list", ref), pending)
	case 1:
	default:
		return "", severalEntries(ref, entries)
	}

	in, err := rewriteApps(base, func(app App, f []pbField) ([]pbField, error) {
		if matchesApp(app, ref) && !setFlag(f, fieldHidden, hidden) {
			return nil, refusal.Unsupportedf("%s has no flag field in the registry", app.Name)
		}

		return f, nil
	})
	if err != nil {
		return "", err
	}

	return stageRegistry(ctx, a.backups, sess, out, pending, in)
}

// severalEntries refuses a ref and lists the refs that name one entry each.
func severalEntries(ref string, found []registryEntry) error {
	refs := make([]string, len(found))
	for i, e := range found {
		refs[i] = entryRef(e.app)
	}

	return refusal.Invalidf("%q matches %d registry entries; name one as kind:id: %s", ref, len(found), strings.Join(refs, ", "))
}

// inQueue adds to a lookup error that the entries come from the pending file,
// which may differ from the watch's own list.
func inQueue(err error, pending []byte) error {
	if pending == nil {
		return err
	}

	return fmt.Errorf("%w; looked in the changes waiting in %s", err, PathAppsIn)
}

// stageRegistry saves a private copy of the registry and of the queue, then
// replaces IN.BIN. A transport deletes the old IN.BIN before it writes the new
// one, so a failed write names the copy.
func stageRegistry(ctx context.Context, backups BackupDir, sess *watchsession.Session, out, pending, in []byte) (backup string, err error) {
	backup, err = backups.registry(out, pending)
	if err != nil {
		return "", fmt.Errorf("back up app registry before staging changes: %w", err)
	}

	if err := sess.WriteFile(ctx, PathAppsIn, in); err != nil {
		return backup, fmt.Errorf("write %s (the registry and the changes that were waiting are saved in %s): %w", PathAppsIn, filepath.Dir(backup), err)
	}

	return backup, nil
}

// readRegistryFiles reads OUT.BIN and the IN.BIN that waits, nil when there is none.
// Only a missing IN.BIN means an empty queue; any other read failure would silently
// drop the changes already queued there. A file that changes nothing counts as an
// empty queue.
func readRegistryFiles(ctx context.Context, sess *watchsession.Session) (out, pending []byte, err error) {
	out, err = sess.ReadFresh(ctx, PathAppsConfig)
	if err != nil {
		return nil, nil, err
	}

	pending, err = sess.ReadFile(ctx, PathAppsIn)
	if err != nil && !isNotFound(err) {
		return nil, nil, fmt.Errorf("read pending %s: %w", PathAppsIn, err)
	}

	if len(pending) == 0 || bytes.Equal(pending, out) {
		return out, nil, nil
	}

	return out, pending, nil
}

// readRegistryQueue is readRegistryFiles for a change that builds on what waits.
// A request-layout IN.BIN and one that cannot be read take no change.
func readRegistryQueue(ctx context.Context, sess *watchsession.Session) (out, pending []byte, err error) {
	out, pending, err = readRegistryFiles(ctx, sess)
	if err != nil || pending == nil {
		return out, nil, err
	}

	if _, ok := parseRequestLayout(pending); ok {
		return nil, nil, refusal.Conflictf("GARMIN/Apps/IN.BIN holds a request-layout arrangement, which takes no further changes; unplug the watch or cancel it first")
	}

	if _, err := parseQueue(pending); err != nil {
		return nil, nil, err
	}

	return out, pending, nil
}

// queueBase is the registry a change builds on.
func queueBase(out, pending []byte) []byte {
	if pending != nil {
		return pending
	}

	return out
}

// isNotFound reports a missing path. Every transport maps absence to
// device.ErrNotFound; matching the message text would also accept transport
// failures whose text contains "not found" and silently drop a queued IN.BIN.
func isNotFound(err error) bool {
	return errors.Is(err, device.ErrNotFound)
}

// ReadRegistryAction reads the current installed application registry.
type ReadRegistryAction struct{}

// Run asks the watch again only after a write or a refresh.
func (ReadRegistryAction) Run(ctx context.Context, sess *watchsession.Session) ([]App, error) {
	return readRegistry(ctx, sess)
}

func readRegistry(ctx context.Context, sess *watchsession.Session) ([]App, error) {
	b, err := sess.ReadCached(ctx, PathAppsConfig)
	if err != nil {
		return nil, err
	}

	return parseAppsConfig(b)
}
