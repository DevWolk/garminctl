package updates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// InstalledApps reads the apps-owned registry within the caller's watch lease.
type InstalledApps func(context.Context, *watchsession.Session) ([]apps.App, error)

// Actions are the operations of the updates feature, ready to call.
type Actions struct {
	CheckSoftware    CheckSoftwareAction
	InstallSoftware  InstallSoftwareAction
	RemoveUpdateFile RemoveUpdateFileAction
	Inventory        InventoryAction
	CheckApps        CheckAppsAction
}

// New builds the actions over the update service, which transport reaches (nil is the
// network), and the store. Those that ask Garmin borrow the watch by themselves and
// give it back while Garmin answers.
func New(transport http.RoundTripper, store *ciqstore.Client, watch *watchsession.Manager, installed InstalledApps) Actions {
	client := &http.Client{Timeout: 10 * time.Minute, Transport: transport} // firmware takes minutes
	offer := offerTask{client: client, watch: watch}

	return Actions{
		CheckSoftware:    CheckSoftwareAction{offer},
		InstallSoftware:  InstallSoftwareAction{offer},
		RemoveUpdateFile: RemoveUpdateFileAction{offer},
		Inventory:        InventoryAction{},
		CheckApps:        CheckAppsAction{store: store, watch: watch, installed: installed},
	}
}

// CheckSoftwareAction reads Garmin's offered watch updates.
type CheckSoftwareAction struct{ offer offerTask }

// Run checks firmware/data updates without writing to the watch and marks
// those whose file is already on it. epoch is the connection to check; zero is
// the watch that is there.
func (a CheckSoftwareAction) Run(ctx context.Context, epoch watchsession.ConnectionEpoch) ([]SoftwareUpdate, error) {
	offered, epoch, err := a.offer.run(ctx, epoch)
	if err != nil {
		return nil, err
	}

	return a.offer.watch.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) ([]SoftwareUpdate, error) {
		for i := range offered {
			target, ok := stagedPath(&offered[i])
			if !ok {
				continue
			}

			switch file, err := sess.Stat(ctx, target); {
			case err == nil:
				offered[i].OnWatch = offered[i].is(file)
			case !errors.Is(err, device.ErrNotFound):
				return nil, err
			}
		}

		return offered, nil
	})
}

// stagedPath is where an update's file goes on the watch.
func stagedPath(u *SoftwareUpdate) (string, bool) {
	dir := strings.Trim(strings.ReplaceAll(u.InstallPath, "\\", "/"), "/")
	if dir == "" || u.FileName == "" {
		return "", false
	}

	return path.Join(dir, u.FileName), true
}

// is tells whether the file at the update's place is the update, waiting to be installed.
// Of data like a language, the installed version lies there.
func (u *SoftwareUpdate) is(file device.Entry) bool {
	return !u.IsProductInstalled && u.SizeBytes == file.Size
}

// RemovedUpdateFile is an update file removed, or one a preview would remove.
type RemovedUpdateFile struct {
	PartNumber string `json:"partNumber"`
	Path       string `json:"path"`
	Bytes      int64  `json:"bytes"`
}

// RemoveUpdateFileAction removes an offered update's file that stayed on the
// watch after an unplug: the watch did not install it. Files in the main
// Garmin folder (GUPDATE.GCD/GSP waiting to install), Garmin/SID, Garmin/GPS
// and .sid files are never touched.
type RemoveUpdateFileAction struct{ offer offerTask }

// Preview names the file Run would remove.
func (a RemoveUpdateFileAction) Preview(ctx context.Context, partNumber string) (*RemovedUpdateFile, error) {
	file, _, err := a.find(ctx, partNumber)

	return file, err
}

// Run removes the file Preview names.
func (a RemoveUpdateFileAction) Run(ctx context.Context, partNumber string) (*RemovedUpdateFile, error) {
	file, epoch, err := a.find(ctx, partNumber)
	if err != nil {
		return nil, err
	}

	return a.offer.watch.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (*RemovedUpdateFile, error) {
		return file, sess.DeleteFile(ctx, file.Path)
	})
}

// find names the file of an offered update on the watch, and the connection.
func (a RemoveUpdateFileAction) find(ctx context.Context, partNumber string) (*RemovedUpdateFile, watchsession.ConnectionEpoch, error) {
	offered, epoch, err := a.offer.run(ctx, 0)
	if err != nil {
		return nil, 0, err
	}

	u, err := offeredPart(offered, partNumber)
	if err != nil {
		return nil, 0, err
	}

	target, ok := stagedPath(u)
	if !ok {
		return nil, 0, refusal.Unsupportedf("%s: Garmin gives no install location", u.ProductName)
	}

	if err := removable(target); err != nil {
		return nil, 0, err
	}

	entry, err := a.offer.watch.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (device.Entry, error) {
		return sess.Stat(ctx, target)
	})

	switch {
	case errors.Is(err, device.ErrNotFound):
		return nil, 0, refusal.Missingf("%s is not on the watch", target)
	case err == nil && !u.is(entry):
		return nil, 0, refusal.Unsupportedf("%s is the version that is installed; it is not removed", target)
	}

	return &RemovedUpdateFile{PartNumber: partNumber, Path: target, Bytes: entry.Size}, epoch, err
}

func removable(target string) error {
	dir := strings.ToLower(path.Dir(target))
	name := strings.ToLower(path.Base(target))

	switch {
	case !strings.Contains(dir, "/"):
		return refusal.Unsupportedf("%s waits in the main folder for the watch to install it; it is not removed", target)
	case dir == "garmin/sid" || strings.HasPrefix(dir, "garmin/sid/") || dir == "garmin/gps" || strings.HasPrefix(dir, "garmin/gps/") || strings.HasSuffix(name, ".sid"):
		return refusal.Unsupportedf("%s holds system or GPS data; it is not removed", target)
	}

	return nil
}

// InstallSoftwareAction downloads, verifies and stages one offered update.
type InstallSoftwareAction struct{ offer offerTask }

// Run writes the update to the watch that it was offered for: a watch that was
// unplugged during the download ends it.
func (a InstallSoftwareAction) Run(ctx context.Context, partNumber string) (*InstallResult, error) {
	return a.offer.watch.Job(ctx, func(ctx context.Context, epoch watchsession.ConnectionEpoch) (*InstallResult, error) {
		offered, _, err := a.offer.run(ctx, epoch)
		if err != nil {
			return nil, err
		}

		u, err := findUpdate(offered, partNumber)
		if err != nil {
			return nil, err
		}

		data, err := downloadUpdate(ctx, a.offer.client, u)
		if err != nil {
			return nil, err
		}

		return a.offer.watch.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (*InstallResult, error) {
			return stage(ctx, sess, u, data)
		})
	})
}

// stage writes the file of an update to where the watch looks for it.
func stage(ctx context.Context, sess *watchsession.Session, u *SoftwareUpdate, data []byte) (*InstallResult, error) {
	target, _ := stagedPath(u)
	if err := sess.EnsureDir(ctx, path.Dir(target)); err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, target, data); err != nil {
		return nil, device.Named("write", target, err)
	}

	restart := u.IsRestartRequired || u.IsPrimaryFirmware

	note := "Written to the watch. It installs the update when the USB session ends: unplug the watch."
	if restart {
		note += " The watch restarts to apply it; keep it charged and do not interrupt the restart."
	}

	return &InstallResult{PartNumber: u.PartNumber, Path: target, Bytes: len(data), RestartRequired: restart, Note: note}, nil
}

// InventoryAction reads installed components from device.fit.
type InventoryAction struct{}

// Run retains software message order and deduplicates identical part/version pairs.
func (InventoryAction) Run(ctx context.Context, sess *watchsession.Session) ([]SoftwarePart, error) {
	b, err := sess.ReadCached(ctx, watchsession.PathDeviceFIT)
	if err != nil {
		return nil, err
	}

	f, err := fit.Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", watchsession.PathDeviceFIT, err)
	}

	seen := map[string]bool{}

	var out []SoftwarePart

	for _, m := range f.MessagesByNum(fit.MesgSoftware) {
		pn, _ := m.Value(5).(string)

		ver := m.Value(3)
		if pn == "" || ver == nil {
			continue
		}

		fv, _ := ver.(uint64)

		key := fmt.Sprintf("%s@%d", pn, fv)
		if seen[key] {
			continue
		}

		seen[key] = true

		out = append(out, SoftwarePart{PartNumber: pn, Version: float64(fv) / 100})
	}

	return out, nil
}

// storeRequests bounds how many apps the store is asked about at the same time.
const storeRequests = 4

// CheckAppsAction compares the installed registry against public store metadata.
type CheckAppsAction struct {
	store     *ciqstore.Client
	watch     *watchsession.Manager
	installed InstalledApps
}

// Run lists every store app once, in the order of the registry, with its own error
// when the store does not answer for it.
func (a CheckAppsAction) Run(ctx context.Context) ([]AppUpdate, error) {
	entries, err := a.watch.Use(ctx, a.installed)
	if err != nil {
		return nil, err
	}

	var (
		seen = map[string]bool{}
		out  []AppUpdate
	)

	for _, app := range entries {
		key := apps.IDKey(app.ID)
		if app.FileName == "" || app.ID == "" || seen[key] {
			continue
		}

		seen[key] = true

		out = append(out, AppUpdate{App: app, InstalledVersion: app.Version, StoreURL: "https://apps.garmin.com/apps/" + app.ID})
	}

	var wg sync.WaitGroup

	slots := make(chan struct{}, storeRequests)

	for i := range out {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			out[i].fillFrom(ctx, a.store)
		})
	}

	wg.Wait()

	return out, nil
}

// fillFrom fills in what the store has.
func (u *AppUpdate) fillFrom(ctx context.Context, store *ciqstore.Client) {
	latest, err := store.Latest(ctx, u.App.ID)
	if err != nil {
		u.Error = err.Error()
		return
	}

	u.LatestVersion, u.LatestName = latest.Number, latest.Name
	u.UpdateAvailable = u.App.UpdateAvailable(latest.Number)
}
