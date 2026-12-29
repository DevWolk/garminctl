package application

import (
	"context"
	"errors"
)

// Ports are what the feature needs from the computer, the release feed and the
// process that offers it. An action whose ports are missing refuses to run, so a
// process supplies the ports of the actions it offers.
type Ports struct {
	// Version is the compiled version of the running program.
	Version   string
	Inventory InventoryReader
	Feed      ReleaseFeed
	History   ReleaseHistoryStore

	// Disabled says why this build can verify no package, and so neither
	// downloads nor installs one. It is empty in a release build.
	Disabled  string
	Downloads PackageDownloader
	Packages  PreflightPackages

	// The owned backend: admission for maintenance, its end, and proof of it.
	Maintenance func(context.Context) (func(), error)
	StopOwned   func(context.Context) error
	Stopped     func(context.Context) error

	Snapshots     DataSnapshots
	Installer     InstallerPreparation
	Restorations  DataRestorations
	Compatibility DataCompatibility
	// Prune removes old data backups after an accepted update.
	Prune func(context.Context)

	// LastInstallation reads what the installer helper recorded last; nil means
	// there is no record.
	LastInstallation func(context.Context) (*InstallationOutcome, error)
	// Retained and Backups are the saved packages and data backups, which a
	// person can also list, export and delete without a window.
	Retained RecoveryPackages
	Backups  RecoverySnapshots
	OS, Arch string
}

// Actions are the operations of the application feature, ready to call.
type Actions struct {
	ReadInventory       ReadInventoryAction
	CheckReleaseHistory CheckReleaseHistoryAction
	ReadReleaseHistory  ReadReleaseHistoryAction

	CheckDownloads  CheckDownloadsAction
	DownloadRelease DownloadReleaseAction
	ListUpdates     ListUpdatesAction
	Install         InstallAction
	ReadLastResult  ReadLastResultAction

	ListRollbacks   ListRollbacksAction
	PrepareRollback PrepareRollbackAction
	Rollback        RollbackAction

	ListPackages  ListPackagesAction
	ExportPackage ExportPackageAction
	RemovePackage RemovePackageAction
	ListBackups   ListBackupsAction
	VerifyBackup  VerifyBackupAction
	RemoveBackup  RemoveBackupAction
}

// New builds the actions. It performs no IO. An update and a rollback share the
// tasks that verify, back up and hand over, so both follow the same order and
// refuse for the same reasons.
func New(ports Ports) Actions {
	preflight := NewPreflightTask(ports.Inventory, ports.Packages, ports.Maintenance)
	backup := NewBackupDataTask(ports.Snapshots)
	handoff := NewInstallHandoffTask(ports.Inventory, ports.Installer, ports.StopOwned)
	packages := NewPackageRecoveryTask(ports.Retained, ports.OS, ports.Arch)
	backups := NewSnapshotRecoveryTask(ports.Backups)
	rollback := &RollbackSubAction{
		preflight: preflight, backup: backup, snapshots: backups, handoff: handoff,
		restore:       NewRestoreDataTask(ports.Backups, ports.Restorations, ports.Stopped),
		compatibility: ports.Compatibility,
	}

	return Actions{
		ReadInventory:       ReadInventoryAction{ports.Inventory},
		CheckReleaseHistory: CheckReleaseHistoryAction{version: ports.Version, feed: ports.Feed, store: ports.History},
		ReadReleaseHistory:  ReadReleaseHistoryAction{version: ports.Version, store: ports.History},

		CheckDownloads:  CheckDownloadsAction{ports.Disabled},
		DownloadRelease: DownloadReleaseAction{disabled: ports.Disabled, inventory: ports.Inventory, feed: ports.Feed, packages: ports.Downloads},
		ListUpdates:     ListUpdatesAction{disabled: ports.Disabled, preflight: preflight},
		Install:         InstallAction{disabled: ports.Disabled, preflight: preflight, backup: backup, handoff: handoff, prune: ports.Prune},
		ReadLastResult:  ReadLastResultAction{ports.LastInstallation},

		ListRollbacks:   ListRollbacksAction{disabled: ports.Disabled, rollback: rollback},
		PrepareRollback: PrepareRollbackAction{disabled: ports.Disabled, rollback: rollback},
		Rollback:        RollbackAction{rollback},

		ListPackages:  ListPackagesAction{packages},
		ExportPackage: ExportPackageAction{packages},
		RemovePackage: RemovePackageAction{packages},
		ListBackups:   ListBackupsAction{backups},
		VerifyBackup:  VerifyBackupAction{backups},
		RemoveBackup:  RemoveBackupAction{backups},
	}
}

// ReadInventoryAction reads the versions and the installation on this computer.
type ReadInventoryAction struct{ inventory InventoryReader }

// Run grants no permission to update or roll back.
func (a ReadInventoryAction) Run(ctx context.Context) (*InventoryResult, error) {
	if a.inventory == nil {
		return nil, errors.New("application inventory source is not configured")
	}

	return a.inventory.Info(ctx)
}

// CheckDownloadsAction says whether this build can download and install.
type CheckDownloadsAction struct{ disabled string }

// Run returns the reason it cannot, or "".
func (a CheckDownloadsAction) Run() string { return a.disabled }

// ReadLastResultAction reads how the last installation ended. The program was
// closed at that moment, so a failure is first seen here.
type ReadLastResultAction struct {
	read func(context.Context) (*InstallationOutcome, error)
}

// Run returns nil when no installation left a record.
func (a ReadLastResultAction) Run(ctx context.Context) (*InstallationOutcome, error) {
	if a.read == nil {
		return nil, errors.New("the record of installations is not configured")
	}

	return a.read(ctx)
}

// ListPackagesAction lists the packages saved for manual recovery.
type ListPackagesAction struct{ packages *PackageRecoveryTask }

// Run returns unverified metadata and names the entries this build cannot use.
func (a ListPackagesAction) Run(ctx context.Context) ([]PackageRecord, []UnusableEntry, error) {
	return a.packages.Catalog(ctx)
}

// ExportPackageAction copies one saved package out for manual recovery.
type ExportPackageAction struct{ packages *PackageRecoveryTask }

// Run verifies the package it copies. It asserts nothing about user data.
func (a ExportPackageAction) Run(ctx context.Context, id string) (*RecoveryExport, error) {
	return a.packages.Export(ctx, id)
}

// RemovePackageAction deletes one saved package, readable or not.
type RemovePackageAction struct{ packages *PackageRecoveryTask }

// Run installs nothing and restores no data.
func (a RemovePackageAction) Run(ctx context.Context, id string) error {
	return a.packages.Remove(ctx, id)
}

// ListBackupsAction lists the backups of the program's own data.
type ListBackupsAction struct{ backups *SnapshotRecoveryTask }

// Run returns metadata and names the backups this build cannot use.
func (a ListBackupsAction) Run(ctx context.Context) ([]RecoverySnapshot, []UnusableEntry, error) {
	return a.backups.Catalog(ctx)
}

// VerifyBackupAction checks the files of one backup against their hashes.
type VerifyBackupAction struct{ backups *SnapshotRecoveryTask }

// Run restores nothing.
func (a VerifyBackupAction) Run(ctx context.Context, id string) (*RecoverySnapshot, error) {
	return a.backups.Verify(ctx, id)
}

// RemoveBackupAction deletes one backup, readable or not.
type RemoveBackupAction struct{ backups *SnapshotRecoveryTask }

// Run restores nothing.
func (a RemoveBackupAction) Run(ctx context.Context, id string) error {
	return a.backups.Remove(ctx, id)
}
