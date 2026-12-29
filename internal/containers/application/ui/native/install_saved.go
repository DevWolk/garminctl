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
// accept. Kind is "package" or "backup".
type UnusableEntry struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// UnusableSaved names what the other lists leave out. The entries are kept:
// another build may read them, and only the command line deletes one.
func (s *Service) UnusableSaved() ([]UnusableEntry, error) {
	result, err := invokeRead(s, func(ctx context.Context, a *application.Actions) (*[]UnusableEntry, error) {
		_, packages, err := a.ListPackages.Run(ctx)
		if err != nil {
			return nil, err
		}

		_, backups, err := a.ListBackups.Run(ctx)
		if err != nil {
			return nil, err
		}

		values := make([]UnusableEntry, 0, len(packages)+len(backups))
		for _, entry := range packages {
			values = append(values, UnusableEntry{Kind: "package", ID: entry.ID, Reason: entry.Reason})
		}

		for _, entry := range backups {
			values = append(values, UnusableEntry{Kind: "backup", ID: entry.ID, Reason: entry.Reason})
		}

		return &values, nil
	})
	if err != nil {
		return nil, err
	}

	return *result, nil
}
