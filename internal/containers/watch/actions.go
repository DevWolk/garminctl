// Package watch reads the connected watch: its summary, its files and the raw
// operations for diagnosis.
package watch

import (
	"context"
	"errors"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// AppCount supplies the installed-registry count for this same leased Session.
// Its owner defines registry parsing; Summary keeps the current optional-error policy.
type AppCount func(context.Context, *watchsession.Session) (int, error)

// BackupRoot is the folder on the computer that takes backups nobody chose a
// place for.
type BackupRoot string

// Discover lists the devices the computer sees.
type Discover func(context.Context) ([]device.Info, error)

// Actions are the operations of the watch feature, ready to call.
type Actions struct {
	ListDevices ListDevicesAction

	Summary      SummaryAction
	Info         InfoAction
	PendingFiles PendingFilesAction
	Decode       DecodeAction

	ListFiles     ListFilesAction
	ReadFile      ReadFileAction
	WriteFile     WriteFileAction
	DeleteFile    DeleteFileAction
	MakeDirectory MakeDirectoryAction

	Backup        BackupAction
	BackupToCache BackupToCacheAction

	ListHidden      ListHiddenAction
	TestHiddenWrite HiddenWriteTestAction
	ReadMTP         ReadMTPAction
}

// New builds the actions. The manager lends the watch to a backup, the profile
// names FIT records, apps counts the installed entries of a session.
func New(manager *watchsession.Manager, profile *fit.Profile, apps AppCount, changes SettingsChanges, backups BackupRoot, discover Discover) Actions {
	summary, pending := summaryTask{profile: profile, apps: apps}, pendingFilesTask{changes}

	return Actions{
		ListDevices: ListDevicesAction{discover},

		Summary:      SummaryAction{summary},
		Info:         InfoAction{summary: summary, files: pending},
		PendingFiles: PendingFilesAction{pending},
		Decode:       DecodeAction{profile},

		ListFiles:     ListFilesAction{},
		ReadFile:      ReadFileAction{},
		WriteFile:     WriteFileAction{},
		DeleteFile:    DeleteFileAction{},
		MakeDirectory: MakeDirectoryAction{},

		Backup:        BackupAction{manager},
		BackupToCache: BackupToCacheAction{watch: manager, root: backups},

		ListHidden:      ListHiddenAction{},
		TestHiddenWrite: HiddenWriteTestAction{},
		ReadMTP:         ReadMTPAction{},
	}
}

// ListDevicesAction lists the devices the computer sees.
type ListDevicesAction struct{ discover Discover }

// Run opens none of them.
func (a ListDevicesAction) Run(ctx context.Context) ([]device.Info, error) { return a.discover(ctx) }

// SummaryAction combines required metadata with optional headline counts/storage.
type SummaryAction struct{ summary summaryTask }

// Run gathers the headline facts about the watch.
func (a SummaryAction) Run(ctx context.Context, sess *watchsession.Session) (*Summary, error) {
	return a.summary.run(ctx, sess)
}

// InfoAction is the summary with what waits for the unplug.
type InfoAction struct {
	summary summaryTask
	files   pendingFilesTask
}

// Run reads every waiting file, so it is for a question and not for a poll. Unlike the
// summary it does not pass over a folder that cannot be listed: "nothing waits" would be
// wrong.
func (a InfoAction) Run(ctx context.Context, sess *watchsession.Session) (*Info, error) {
	sum, err := a.summary.run(ctx, sess)
	if err != nil {
		return nil, err
	}

	files, err := a.files.run(ctx, sess)
	if err != nil {
		return nil, err
	}

	sum.NewFiles = len(files)

	return &Info{Summary: sum, Pending: files}, nil
}

type summaryTask struct {
	profile *fit.Profile
	apps    AppCount
}

// run gathers the headline facts about the watch without owning its Session.
// A count or the storage may be missing, but a lost watch is an error: the
// metadata comes from the cache and does not show it.
func (a summaryTask) run(ctx context.Context, sess *watchsession.Session) (*Summary, error) {
	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	sum := &Summary{Device: sess.Info(), Model: dx.Description, PartNumber: dx.PartNumber, UnitID: dx.UnitID, Software: dx.SoftwareVersionString(), ProfileVers: a.profile.Version}

	count, appsErr := a.apps(ctx, sess)
	if appsErr == nil {
		sum.AppCount = count
	}

	entries, listErr := sess.List(ctx, watchsession.PathNewFiles)
	if listErr == nil {
		sum.NewFiles = len(entries)
	}

	st, storageErr := sess.StorageInfo(ctx)
	if storageErr == nil && st.CapacityBytes > 0 {
		sum.Storage = st
	}

	if lost := device.Lost(ctx, errors.Join(appsErr, listErr, storageErr)); lost != nil {
		return nil, lost
	}

	return sum, nil
}

// DecodeAction names FIT records through the supplied profile.
type DecodeAction struct{ profile *fit.Profile }

// Run reads fresh FIT bytes while retaining the existing cache-population policy.
func (a DecodeAction) Run(ctx context.Context, sess *watchsession.Session, p string) ([]fit.NamedMessage, error) {
	b, err := sess.ReadFresh(ctx, p)
	if err != nil {
		return nil, err
	}

	f, err := fit.Decode(b)
	if err != nil {
		return nil, refusal.Unsupportedf("%s: %w", p, err)
	}

	return a.profile.Describe(f), nil
}
