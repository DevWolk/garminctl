package updates

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// InstalledApps reads the apps-owned registry within the caller's watch lease.
type InstalledApps func(context.Context, *watchsession.Session) ([]apps.App, error)

// InvalidateFor returns what drops the app schemas cached for a watch session.
// The result must not retain the Session or do I/O.
type InvalidateFor func(*watchsession.Session) func(generation uint64)

// Actions are the operations of the updates feature, ready to call.
type Actions struct {
	CheckSoftware    CheckSoftwareAction
	InstallSoftware  InstallSoftwareAction
	RemoveUpdateFile RemoveUpdateFileAction
	Inventory        InventoryAction
	CheckApps        CheckAppsAction
}

// New builds the actions over the update service in config.
func New(config Config, installed InstalledApps, invalidateFor InvalidateFor) Actions {
	return Actions{
		CheckSoftware:    CheckSoftwareAction{config},
		InstallSoftware:  InstallSoftwareAction{config: config, invalidateFor: invalidateFor},
		RemoveUpdateFile: RemoveUpdateFileAction{config},
		Inventory:        InventoryAction{},
		CheckApps:        CheckAppsAction{installed},
	}
}

// CheckSoftwareAction reads Garmin's offered watch updates.
type CheckSoftwareAction struct{ config Config }

// Run checks firmware/data updates without writing to the watch and marks
// those whose file is already on it.
func (a CheckSoftwareAction) Run(ctx context.Context, sess *watchsession.Session) ([]SoftwareUpdate, error) {
	offered, err := checkSoftwareUpdates(ctx, sess, a.config)
	if err != nil {
		return nil, err
	}

	for i := range offered {
		target, ok := stagedPath(&offered[i])
		if !ok {
			continue
		}

		switch _, err := sess.Stat(ctx, target); {
		case err == nil:
			offered[i].OnWatch = true
		case !errors.Is(err, device.ErrNotFound):
			return nil, err
		}
	}

	return offered, nil
}

// stagedPath is where an update's file goes on the watch.
func stagedPath(u *SoftwareUpdate) (string, bool) {
	dir := strings.Trim(strings.ReplaceAll(u.InstallPath, "\\", "/"), "/")
	if dir == "" || u.FileName == "" {
		return "", false
	}

	return path.Join(dir, u.FileName), true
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
type RemoveUpdateFileAction struct{ config Config }

// Preview names the file Run would remove.
func (a RemoveUpdateFileAction) Preview(ctx context.Context, sess *watchsession.Session, partNumber string) (*RemovedUpdateFile, error) {
	offered, err := checkSoftwareUpdates(ctx, sess, a.config)
	if err != nil {
		return nil, err
	}

	var u *SoftwareUpdate

	for i := range offered {
		if offered[i].PartNumber == partNumber {
			u = &offered[i]
		}
	}

	if u == nil {
		return nil, refusal.Missingf("no update with part number %s is offered for this watch", partNumber)
	}

	target, ok := stagedPath(u)
	if !ok {
		return nil, refusal.Unsupportedf("%s: Garmin gives no install location", u.ProductName)
	}

	if err := removable(target); err != nil {
		return nil, err
	}

	e, err := sess.Stat(ctx, target)
	if errors.Is(err, device.ErrNotFound) {
		return nil, refusal.Missingf("%s is not on the watch", target)
	}

	if err != nil {
		return nil, err
	}

	return &RemovedUpdateFile{PartNumber: partNumber, Path: target, Bytes: e.Size}, nil
}

// Run removes the file Preview names.
func (a RemoveUpdateFileAction) Run(ctx context.Context, sess *watchsession.Session, partNumber string) (*RemovedUpdateFile, error) {
	r, err := a.Preview(ctx, sess, partNumber)
	if err != nil {
		return nil, err
	}

	if err := sess.DeleteFile(ctx, r.Path); err != nil {
		return nil, err
	}

	return r, nil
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
type InstallSoftwareAction struct {
	config        Config
	invalidateFor InvalidateFor
}

// Run stages an update using the existing lease and invalidation generation.
func (a InstallSoftwareAction) Run(ctx context.Context, sess *watchsession.Session, partNumber string) (*InstallResult, error) {
	updates, err := checkSoftwareUpdates(ctx, sess, a.config)
	if err != nil {
		return nil, err
	}

	u, err := findUpdate(updates, partNumber)
	if err != nil {
		return nil, err
	}

	data, err := downloadUpdate(ctx, a.config.Client, u)
	if err != nil {
		return nil, err
	}

	target, _ := stagedPath(u)
	if err := sess.EnsureDir(ctx, path.Dir(target)); err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, target, data); err != nil {
		return nil, fmt.Errorf("write %s: %w", target, err)
	}

	a.invalidateFor(sess)(sess.Invalidate(watchsession.PathDeviceXML))

	restart := u.IsRestartRequired || u.IsPrimaryFirmware

	note := "Written to the watch. It installs the update when the USB session ends: unplug the watch."
	if restart {
		note += " The watch restarts to apply it; keep it charged and do not interrupt the restart."
	}

	return &InstallResult{PartNumber: u.PartNumber, Path: target, Bytes: len(data), Restart: restart, Note: note}, nil
}

// InventoryAction reads installed components from device.fit.
type InventoryAction struct{}

// Run retains software message order and deduplicates identical part/version pairs.
func (InventoryAction) Run(ctx context.Context, sess *watchsession.Session) ([]SoftwarePart, error) {
	b, err := sess.ReadThrough(ctx, watchsession.PathDeviceFIT, true)
	if err != nil {
		return nil, err
	}

	f, err := fit.Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", watchsession.PathDeviceFIT, err)
	}

	seen := map[string]bool{}

	var out []SoftwarePart

	for _, m := range f.MessagesByNum(35) { // software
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

// CheckAppsAction compares the installed registry against public store metadata.
type CheckAppsAction struct{ installed InstalledApps }

// Run preserves per-app errors and deduplicates registry ids without regard to case.
func (a CheckAppsAction) Run(ctx context.Context, sess *watchsession.Session) ([]AppUpdate, error) {
	entries, err := a.installed(ctx, sess)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}

	var out []AppUpdate

	for _, a := range entries {
		key := apps.IDKey(a.ID)
		if a.FileName == "" || a.ID == "" || seen[key] {
			continue
		}

		seen[key] = true
		au := AppUpdate{App: a, InstalledVersion: a.Version, StoreURL: "https://apps.garmin.com/apps/" + a.ID}

		info, err := ciqstore.AppInfo(ctx, a.ID)
		if err != nil {
			au.Error = err.Error()
		} else {
			au.LatestVersion, au.LatestName = info.LatestInternalVersion, info.LatestExternalVersion
			au.UpdateAvailable = a.UpdateAvailable(info.LatestInternalVersion)
		}

		out = append(out, au)
	}

	return out, nil
}
