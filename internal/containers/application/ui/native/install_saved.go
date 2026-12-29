package native

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/application"
)

// SavedPackage is display metadata, not proof of authenticated retained bytes.
type SavedPackage struct {
	Tag        string `json:"tag"`
	CacheID    string `json:"cacheId"`
	Prerelease bool   `json:"prerelease"`
}

// SavedPackages uses local metadata only, so a retained update can be chosen offline.
func (s *Service) SavedPackages(prerelease bool) ([]SavedPackage, error) {
	result, err := invokeRead(s, func(ctx context.Context, a *application.Actions) (*[]SavedPackage, error) {
		rows, err := a.ListUpdates.Run(ctx, prerelease)
		if err != nil {
			return nil, err
		}

		values := make([]SavedPackage, 0, len(rows))
		for _, row := range rows {
			values = append(values, SavedPackage{Tag: row.Tag, CacheID: row.ID, Prerelease: row.Prerelease})
		}

		return &values, nil
	})
	if err != nil {
		return nil, err
	}

	return *result, nil
}

// UnusableEntry is a saved package or data backup this build cannot read or
// accept. Kind is "package" or "backup". Without an ID the whole list of that
// kind could not be read.
type UnusableEntry struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// UnusableSaved names what the other lists leave out. The entries are kept:
// another build may read them, and only the command line deletes one.
func (s *Service) UnusableSaved() ([]UnusableEntry, error) {
	result, err := invokeRead(s, func(ctx context.Context, a *application.Actions) (*[]UnusableEntry, error) {
		_, packages, packagesErr := a.ListPackages.Run(ctx)
		_, backups, backupsErr := a.ListBackups.Run(ctx)

		values := append(unusableEntries("package", packages, packagesErr), unusableEntries("backup", backups, backupsErr)...)

		return &values, nil
	})
	if err != nil {
		return nil, err
	}

	return *result, nil
}

func unusableEntries(kind string, entries []application.UnusableEntry, err error) []UnusableEntry {
	if err != nil {
		return []UnusableEntry{{Kind: kind, Reason: err.Error()}}
	}

	values := make([]UnusableEntry, 0, len(entries))
	for _, entry := range entries {
		values = append(values, UnusableEntry{Kind: kind, ID: entry.ID, Reason: entry.Reason})
	}

	return values
}
