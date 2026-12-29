package app

import (
	"cmp"
	"context"
	"os"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
)

// newApplicationRecoveryPackages opens the saved packages with this program's
// compiled trust key. A build without a usable key still lists and removes them;
// only export reports the missing verifier.
func newApplicationRecoveryPackages(version, compiledKey string) applicationRecoveryPackages {
	packages := applicationRecoveryPackages{directory: filepath.Join(paths.Cache(), "application-recovery")}

	cli, err := os.Executable()
	if err != nil {
		return applicationRecoveryPackages{unavailable: err}
	}

	packages.cache, packages.unverified = NewApplicationPackageCache(cli, version, compiledKey)
	if packages.unverified != nil {
		packages.cache, packages.unavailable = updatetransport.NewPackageCatalog(applicationPackageDirectory())
	}

	return packages
}

// applicationRecoveryPackages fails every call with unavailable when the saved
// packages cannot be opened at all.
type applicationRecoveryPackages struct {
	cache       *updatetransport.PackageCache
	directory   string
	unverified  error
	unavailable error
}

func (s applicationRecoveryPackages) List(ctx context.Context) ([]application.PackageRecord, error) {
	if s.unavailable != nil {
		return nil, s.unavailable
	}

	rows, err := s.cache.List(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]application.PackageRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, applicationPackageRecord(row))
	}

	return result, nil
}

func (s applicationRecoveryPackages) Export(ctx context.Context, id string) (*application.RecoveryExport, error) {
	if err := cmp.Or(s.unavailable, s.unverified); err != nil {
		return nil, err
	}

	value, err := s.cache.Export(ctx, id, s.directory, nil)
	if err != nil {
		return nil, err
	}

	return &application.RecoveryExport{Record: applicationPackageRecord(value.Entry), Directory: value.Directory, Path: value.Path, SignaturePath: value.SignaturePath}, nil
}

func (s applicationRecoveryPackages) Unusable(ctx context.Context) ([]application.UnusableEntry, error) {
	if s.unavailable != nil {
		return nil, s.unavailable
	}

	_, skipped, err := s.cache.Catalog(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]application.UnusableEntry, 0, len(skipped))
	for _, entry := range skipped {
		result = append(result, application.UnusableEntry{ID: entry.ID, Reason: entry.Reason})
	}

	return result, nil
}

func (s applicationRecoveryPackages) Remove(ctx context.Context, id string) error {
	if s.unavailable != nil {
		return s.unavailable
	}

	return s.cache.Remove(ctx, id)
}
