package store

import (
	"context"
	"sync"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

var (
	deviceTypeMu    sync.Mutex
	deviceTypeCache = map[string]string{}
)

func storeDeviceType(ctx context.Context, part string) string {
	if part == "" {
		return ""
	}

	deviceTypeMu.Lock()
	id, ok := deviceTypeCache[part]
	deviceTypeMu.Unlock()

	if ok {
		return id
	}

	id, err := ciqstore.DeviceTypeID(ctx, part)
	if err != nil {
		// A failed lookup is asked again next time; only answers are cached.
		return ""
	}

	deviceTypeMu.Lock()
	deviceTypeCache[part] = id
	deviceTypeMu.Unlock()

	return id
}

// owned is what the watch adds to the catalog. All of it is empty without a watch.
type owned struct {
	part    string              // the store lists what suits this part number
	apps    map[string]apps.App // installed store apps by apps.IDKey
	failure string              // why a watch was not asked
}

// ownedTask asks the watch what it adds to the catalog.
type ownedTask struct {
	watch     *watchsession.Manager
	installed InstalledApps
}

// read borrows the watch before the store is asked, not meanwhile. open lets it open
// a watch; else it asks the one that is open, if any.
func (t ownedTask) read(ctx context.Context, open bool) owned {
	borrow := t.watch.UseCurrent[owned]
	if open {
		borrow = t.watch.Use[owned]
	}

	mine, err := borrow(ctx, func(ctx context.Context, sess *watchsession.Session) (owned, error) {
		if sess == nil {
			return owned{}, nil
		}

		part := ""

		dx, err := sess.DeviceXML(ctx)
		if err == nil {
			part = dx.PartNumber
		}

		return owned{part: part, apps: installedMap(ctx, sess, t.installed)}, err
	})
	if err != nil {
		mine.failure = err.Error()
	}

	return mine
}

// installedMap returns the installed store apps of sess by apps.IDKey.
func installedMap(ctx context.Context, sess *watchsession.Session, read InstalledApps) map[string]apps.App {
	m := map[string]apps.App{}

	entries, err := read(ctx, sess)
	if err != nil {
		return m
	}

	for _, a := range entries {
		if a.FileName != "" {
			m[apps.IDKey(a.ID)] = a
		}
	}

	return m
}

func decorateStore(inst map[string]apps.App, records []ciqstore.StoreApp) []App {
	out := make([]App, 0, len(records))
	for _, a := range records {
		v := App{StoreApp: a}
		if ia, ok := inst[apps.IDKey(a.ID)]; ok {
			v.Installed, v.InstalledVersion = true, ia.Version
			v.UpdateAvailable = ia.UpdateAvailable(a.InternalVersion)
		}

		out = append(out, v)
	}

	return out
}
