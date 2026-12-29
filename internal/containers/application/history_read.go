package application

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// ReadReleaseHistoryAction reads saved metadata without contacting a feed.
type ReadReleaseHistoryAction struct {
	version string
	store   ReleaseHistoryStore
}

// Run reapplies channel policy to saved metadata and never refreshes the feed.
// Before the first check nothing is saved and it returns nil; a record that
// cannot be read is an error.
func (a ReadReleaseHistoryAction) Run(ctx context.Context, includePrerelease bool) (*ReleaseHistoryResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if a.store == nil {
		return nil, errors.New("application release history is not configured")
	}

	check := releaseCheck{version: a.version, prerelease: includePrerelease}

	current := semanticVersion(check.version)
	if current == "" {
		return nil, fmt.Errorf("invalid current application version %q", check.version)
	}

	result, err := readReleaseHistory(ctx, a.store, check, current, nil)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return result, err
}
