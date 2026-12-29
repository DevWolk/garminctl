package native_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/application"
	applicationnative "github.com/DevWolk/garminctl/internal/containers/application/ui/native"
)

const (
	installTestTag   = "v4.5.6"
	runningTestTag   = "v1.0.0"
	olderTestTag     = "v0.9.0"
	selectedTestTag  = "v1.2.0"
	successorTestTag = "v1.3.0"
)

var errComputerUnexpected = errors.New("the window asked for something the test does not have")

// computer supplies the ports of the actions a window runs: v1.0.0 is installed
// from a package that is saved together with a newer and an older one, and the
// older one has a data backup. A hook stands for the work at that point; the
// steps themselves are the real ones.
type computer struct {
	running  string
	disabled string
	outcome  func(context.Context) (*application.InstallationOutcome, error)

	inspect  func(context.Context) error
	download func(context.Context, application.Release, application.DownloadTarget, func(application.DownloadProgress)) (*application.DownloadResult, error)
	// maintain sees the context that owns a preparation; resume runs as the
	// preparation gives the maintenance back.
	maintain func(context.Context)
	resume   func()
	backup   func(context.Context) error
	stop     func(context.Context) error
	commit   func(context.Context) error

	feedChecks, preparations, resumes, stops atomic.Int32
}

func (c *computer) factory(string, bool) (application.Actions, error) {
	return application.New(c.ports()), nil
}

func (c *computer) ports() application.Ports {
	return application.Ports{
		Version: c.version(), Disabled: c.disabled,
		Inventory: c, Feed: computerFeed{c}, History: computerHistory{}, Downloads: computerDownloads{c}, Packages: computerPackages{},
		Maintenance: func(ctx context.Context) (func(), error) {
			c.preparations.Add(1)

			if c.maintain != nil {
				c.maintain(ctx)
			}

			return func() {
				c.resumes.Add(1)

				if c.resume != nil {
					c.resume()
				}
			}, nil
		},
		Prune: func(context.Context) {},
		StopOwned: func(ctx context.Context) error {
			c.stops.Add(1)

			return hook(ctx, c.stop)
		},
		Stopped:          func(context.Context) error { return nil },
		Snapshots:        computerSnapshots{c},
		Installer:        computerInstaller{c},
		Restorations:     computerRestorations{},
		Backups:          computerBackups{},
		Retained:         computerRetained{},
		OS:               "linux",
		Arch:             "amd64",
		LastInstallation: c.outcome,
	}
}

func (c *computer) version() string {
	if c.running == "" {
		return runningTestTag
	}

	return c.running
}

func hook(ctx context.Context, run func(context.Context) error) error {
	if run == nil {
		return nil
	}

	return run(ctx)
}

func (c *computer) Info(ctx context.Context) (*application.InventoryResult, error) {
	if err := hook(ctx, c.inspect); err != nil {
		return nil, err
	}

	version := c.version()

	return &application.InventoryResult{
		OS: "linux", Arch: "amd64", VersionAgreement: "matching",
		Desktop:      application.BinaryVersion{Path: "/trusted/garmin-desktop", Version: version},
		CLI:          application.BinaryVersion{Path: "/trusted/garminctl", Version: version},
		Backend:      application.BackendInfo{Owned: true, Version: version},
		Installation: application.InstallationInfo{Kind: "deb", Package: "garminctl"},
	}, nil
}

type computerFeed struct{ c *computer }

func (f computerFeed) Releases(context.Context) ([]application.Release, error) {
	f.c.feedChecks.Add(1)

	return []application.Release{{Tag: selectedTestTag}, {Tag: successorTestTag}, {Tag: "v2.0.0-beta.1", Prerelease: true}}, nil
}

type computerHistory struct{}

func (computerHistory) Load(context.Context) (*application.ReleaseSnapshot, error) {
	return &application.ReleaseSnapshot{CheckedAt: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC), Releases: []application.Release{{Tag: selectedTestTag}}}, nil
}

func (computerHistory) Save(context.Context, application.ReleaseSnapshot) error { return nil }

type computerDownloads struct{ c *computer }

func (d computerDownloads) Download(ctx context.Context, release application.Release, target application.DownloadTarget, progress func(application.DownloadProgress)) (*application.DownloadResult, error) {
	if d.c.download == nil {
		return nil, errComputerUnexpected
	}

	return d.c.download(ctx, release, target, progress)
}

func savedPackage(tag string) application.PackageRecord {
	id := map[string]string{runningTestTag: "a", installTestTag: "b", olderTestTag: "c"}[tag]

	return application.PackageRecord{ID: strings.Repeat(id, 64), Tag: tag, Digest: strings.Repeat("d", 64), OS: "linux", Arch: "amd64", Installation: "deb", Bytes: 10}
}

type computerPackages struct{}

func (computerPackages) List(context.Context, application.DownloadTarget) ([]application.PackageRecord, error) {
	return []application.PackageRecord{savedPackage(runningTestTag), savedPackage(installTestTag), savedPackage(olderTestTag)}, nil
}

func (p computerPackages) Open(ctx context.Context, target application.DownloadTarget, id string) (application.VerifiedPackage, error) {
	rows, err := p.List(ctx, target)
	for _, row := range rows {
		if row.ID == id {
			return computerPackage{row}, err
		}
	}

	return nil, errComputerUnexpected
}

type computerPackage struct{ record application.PackageRecord }

func (p computerPackage) Record() application.PackageRecord { return p.record }
func (computerPackage) Close() error                        { return nil }

var (
	olderBackupID  = strings.Repeat("e", 64)
	safetyBackupID = strings.Repeat("f", 64)
)

type computerSnapshots struct{ c *computer }

func (s computerSnapshots) Create(ctx context.Context, _ application.PreflightInfo) (*application.DataSnapshot, error) {
	if err := hook(ctx, s.c.backup); err != nil {
		return nil, err
	}

	return &application.DataSnapshot{ID: safetyBackupID, Directory: "/private/backup", Files: 1, Bytes: 12}, nil
}

type computerBackups struct{}

func (computerBackups) backup(id, digest, from, to string) application.RecoverySnapshot {
	return application.RecoverySnapshot{ID: id, CreatedAt: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC), Current: savedPackage(from), Update: savedPackage(to), Files: []application.SnapshotFileRecord{{Area: application.StateAreaConfig, Path: "garmin-connect.json", Digest: strings.Repeat(digest, 64), Bytes: 12}}}
}

func (b computerBackups) List(context.Context) ([]application.RecoverySnapshot, error) {
	return []application.RecoverySnapshot{b.backup(olderBackupID, "1", olderTestTag, runningTestTag)}, nil
}

func (b computerBackups) Verify(_ context.Context, id string) (*application.RecoverySnapshot, error) {
	value := b.backup(olderBackupID, "1", olderTestTag, runningTestTag)
	if id == safetyBackupID {
		value = b.backup(safetyBackupID, "2", runningTestTag, olderTestTag)
	}

	return &value, nil
}

// Another build wrote one more backup and one more package.
func (computerBackups) Unusable(context.Context) ([]application.UnusableEntry, error) {
	return []application.UnusableEntry{{ID: strings.Repeat("9", 64), Reason: "later format"}}, nil
}

func (computerBackups) Remove(context.Context, string) error { return errComputerUnexpected }

type computerRetained struct{}

func (computerRetained) List(ctx context.Context) ([]application.PackageRecord, error) {
	return computerPackages{}.List(ctx, application.DownloadTarget{})
}

func (computerRetained) Export(context.Context, string) (*application.RecoveryExport, error) {
	return nil, errComputerUnexpected
}

func (computerRetained) Unusable(context.Context) ([]application.UnusableEntry, error) {
	return []application.UnusableEntry{{ID: strings.Repeat("8", 64), Reason: "another key"}}, nil
}

func (computerRetained) Remove(context.Context, string) error { return errComputerUnexpected }

type computerRestorations struct{}

func (computerRestorations) Restore(_ context.Context, target, safety application.RecoverySnapshot) (*application.DataRestoreResult, error) {
	return &application.DataRestoreResult{TargetSnapshotID: target.ID, SafetySnapshotID: safety.ID, Attempted: true, Completed: true, Replaced: 1}, nil
}

type computerInstaller struct{ c *computer }

func (i computerInstaller) Prepare(context.Context, application.InstallationInput) (application.PendingInstallation, error) {
	return i, nil
}

func (i computerInstaller) Commit(ctx context.Context) error { return hook(ctx, i.c.commit) }
func (computerInstaller) Close() error                       { return nil }

func TestNativeSavedPackagesAndRollbacksComeFromLocalMetadata(t *testing.T) {
	t.Parallel()

	c := new(computer)
	s := applicationnative.NewService(&windowFixture{current: t.Context}, c.factory)

	updates, err := s.SavedPackages(false)
	if err != nil || len(updates) != 1 || updates[0] != (applicationnative.SavedPackage{Tag: installTestTag, CacheID: savedPackage(installTestTag).ID}) {
		t.Fatalf("updates=%+v error=%v", updates, err)
	}

	rollbacks, err := s.SavedRollbacks(false)
	want := applicationnative.SavedRollback{Tag: olderTestTag, CacheID: savedPackage(olderTestTag).ID, SnapshotID: olderBackupID, CreatedAt: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC), Files: 1, Bytes: 12}

	if err != nil || len(rollbacks) != 1 || rollbacks[0] != want {
		t.Fatalf("rollbacks=%+v error=%v", rollbacks, err)
	}

	if c.feedChecks.Load() != 0 || c.preparations.Load() != 0 {
		t.Fatal("listing saved packages contacted the feed or took maintenance")
	}
}

func TestNativeUnusableSavedNamesWhatTheListsLeaveOut(t *testing.T) {
	t.Parallel()

	s := applicationnative.NewService(&windowFixture{current: t.Context}, new(computer).factory)

	got, err := s.UnusableSaved()
	want := []applicationnative.UnusableEntry{{Kind: "package", ID: strings.Repeat("8", 64), Reason: "another key"}, {Kind: "backup", ID: strings.Repeat("9", 64), Reason: "later format"}}

	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("unusable=%+v error=%v", got, err)
	}
}
