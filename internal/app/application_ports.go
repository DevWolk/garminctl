package app

import (
	"runtime"
	"slices"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/hostfile"
	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
)

// nativePorts supplies the actions of the native window. backend is the one the
// window owns or found running; only an owned one can be stopped, backed up and
// replaced.
func (b *ApplicationBackend) nativePorts(config ApplicationReadConfig, compiledKey string) (application.Ports, error) {
	return b.nativePortsWith(config, compiledKey, nil)
}

// nativePortsWith composes the installation over the given OS helper; nil
// selects the production helper.
func (b *ApplicationBackend) nativePortsWith(config ApplicationReadConfig, compiledKey string, prepare applicationInstallPrepare) (application.Ports, error) {
	ports, err := ApplicationReadPorts(config)
	if err != nil {
		return application.Ports{}, err
	}

	address, owned := "", config.Inventory.BackendOwned
	if config.Inventory.BackendURL != nil {
		address = config.Inventory.BackendURL.String()
	}

	ports.Maintenance = b.maintenanceFor(address, owned)
	ports.LastInstallation = LastApplicationInstallation
	ports.Retained, ports.OS, ports.Arch = newApplicationRecoveryPackages(config.Inventory.DesktopVersion, compiledKey), runtime.GOOS, runtime.GOARCH
	ports.Backups = newApplicationRecoverySnapshots()

	ports.Disabled = applicationPackagesDisabled(compiledKey)
	if ports.Disabled != "" {
		return ports, nil
	}

	ports.Downloads = applicationPackageDownload{source: updatetransport.NewGitHub(config.ReleaseClient), key: compiledKey}
	ports.Packages = applicationPackageStore{key: compiledKey}
	ports.Snapshots = ownedDataSnapshots{build: config.Inventory.DesktopVersion, bind: b.snapshotContextFor(address, owned)}
	ports.Installer = applicationInstallerPort{key: compiledKey, args: slices.Clone(config.RestartArgs), prepare: prepare}
	ports.StopOwned = b.stopFor(address, owned)
	ports.Stopped = b.joinedFor(address, owned)
	ports.Prune = pruneApplicationBackups
	ports.Compatibility = applicationDataCompatibility{backend: b, address: address, owned: owned}

	if config, directory, ok := applicationDataRoot(); ok {
		ports.Restorations = applicationDataRestorations{backend: b, address: address, owned: owned, reader: hostfile.NewSnapshotReader(directory), restorer: hostfile.NewSnapshotRestorer(directory, applicationSnapshotSources(config), applicationSnapshotPath)}
	}

	return ports, nil
}

// applicationPackagesDisabled says why a build without a usable key verifies no
// package; it is empty for a release build.
func applicationPackagesDisabled(compiledKey string) string {
	if _, err := applicationStageKey(compiledKey); err != nil {
		return "This build has no trusted update verification key. Use the Releases link for manual downloads."
	}

	return ""
}

// ApplicationRecoveryPorts supplies the actions of the command line: the saved
// packages, the data backups and the last result. They need no backend, watch,
// account or release feed.
func ApplicationRecoveryPorts(version, compiledKey string) application.Ports {
	return application.Ports{
		OS: runtime.GOOS, Arch: runtime.GOARCH,
		Retained:         newApplicationRecoveryPackages(version, compiledKey),
		Backups:          newApplicationRecoverySnapshots(),
		LastInstallation: LastApplicationInstallation,
	}
}
