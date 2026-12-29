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
