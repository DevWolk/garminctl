package application

import (
	"context"
	"errors"
)

// ListUpdatesAction lists saved packages that are newer than the program.
type ListUpdatesAction struct {
	disabled  string
	preflight *PreflightTask
}

// Run reads local metadata only, so an update can be chosen offline.
func (a ListUpdatesAction) Run(ctx context.Context, includePrerelease bool) ([]PackageRecord, error) {
	if a.disabled != "" {
		return nil, errors.New(a.disabled)
	}

	return a.preflight.RetainedUpdates(ctx, includePrerelease)
}

// InstallAction installs a saved package over the running program.
type InstallAction struct {
	disabled  string
	preflight *PreflightTask
	backup    *BackupDataTask
	handoff   *InstallHandoffTask
	prune     func(context.Context)
}

// Run verifies the package, backs up the program's data, stops the owned backend
// and hands the package to the installer helper. progress names each step. It
// fetches nothing; an accepted handoff does not prove an installation.
func (a InstallAction) Run(ctx context.Context, request PreflightRequest, consent InstallConsent, progress func(phase string)) (result *InstallHandoffResult, err error) {
	if !consent.Confirmed || !consent.EditsResolved {
		return nil, errors.New("confirm installation and resolve unsaved edits first")
	}

	if a.disabled != "" {
		return nil, errors.New(a.disabled)
	}

	progress("verifying")

	prepared, err := a.preflight.Run(ctx, request)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, prepared.Close()) }()

	progress("backing-up")

	if _, err := a.backup.Run(ctx, prepared); err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	progress("handoff")

	result, err = a.handoff.Run(ctx, prepared, consent)
	// A rollback restores an older backup chosen before its safety copy was
	// made, so only an accepted forward update removes old backups.
	if err == nil && a.prune != nil && !prepared.Info().Downgrade() {
		a.prune(ctx)
	}

	return result, err
}

// ListRollbacksAction pairs older saved packages with the data backups made
// before they were replaced.
type ListRollbacksAction struct {
	disabled string
	rollback *RollbackSubAction
}

// Run reads local metadata only; preparation verifies both.
func (a ListRollbacksAction) Run(ctx context.Context, includePrerelease bool) ([]RollbackOption, error) {
	if a.disabled != "" {
		return nil, errors.New(a.disabled)
	}

	return a.rollback.Options(ctx, includePrerelease)
}

// PrepareRollbackAction verifies a rollback and shows what it would change.
type PrepareRollbackAction struct {
	disabled string
	rollback *RollbackSubAction
}

// Run changes no live data. The caller reviews the preparation, passes it to
// RollbackAction at most once and closes it in any case.
func (a PrepareRollbackAction) Run(ctx context.Context, request RollbackRequest) (*PreparedRollback, error) {
	if a.disabled != "" {
		return nil, errors.New(a.disabled)
	}

	return a.rollback.Prepare(ctx, request)
}

// RollbackAction restores the reviewed data and installs the older package.
type RollbackAction struct{ rollback *RollbackSubAction }

// Run stops the owned backend, restores and commits the installer at most once.
func (a RollbackAction) Run(ctx context.Context, prepared *PreparedRollback, consent RollbackConsent) (*RollbackResult, error) {
	return a.rollback.Run(ctx, prepared, consent)
}
