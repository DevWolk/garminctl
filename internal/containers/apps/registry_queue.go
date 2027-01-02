package apps

import (
	"context"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// RestoreRegistryAction validates and stages a saved registry unchanged, in place of
// the changes that were waiting. These and the registry are copied first.
type RestoreRegistryAction struct{ backups BackupDir }

// Run borrows the caller's Session. Source names the input in validation errors;
// the caller reads that source, and this Action performs no host file access.
func (a RestoreRegistryAction) Run(ctx context.Context, sess *watchsession.Session, source string, data []byte) (backup string, err error) {
	if _, err := parseAppsConfig(data); err != nil {
		return "", refusal.Invalidf("%s is not an app registry: %w", source, err)
	}

	out, pending, err := readRegistryFiles(ctx, sess)
	if err != nil {
		return "", err
	}

	return stageRegistry(ctx, a.backups, sess, out, pending, data)
}

// CancelRegistryAction removes the pending registry without changing OUT.BIN.
type CancelRegistryAction struct{}

// Run refuses when nothing waits.
func (CancelRegistryAction) Run(ctx context.Context, sess *watchsession.Session) error {
	err := sess.DeleteFile(ctx, PathAppsIn)
	if isNotFound(err) {
		return refusal.Missingf("no app changes are waiting")
	}

	return err
}
