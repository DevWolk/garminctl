package connect

import (
	"context"
	"fmt"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// runnerFor builds the work of one sync job. progress also receives the lines
// of the job's log; it may be nil.
type runnerFor func(options SyncOptions, progress Progress) SyncRunner

func syncRunner(jobFor JobFor) runnerFor {
	return func(options SyncOptions, progress Progress) SyncRunner {
		cloud := jobFor(options.Epoch)

		return func(ctx context.Context, log Progress) (*SyncResult, error) {
			return cloud.Sync(ctx, options.Upload, options.Download, func(line string) {
				log(line)

				if progress != nil {
					progress(line)
				}
			})
		}
	}
}

// StartSyncAction starts a sync of its own.
type StartSyncAction struct {
	jobs *SyncCoordinator
	run  runnerFor
}

// Run returns ErrSyncBusy while another sync runs.
func (a StartSyncAction) Run(ctx context.Context, options SyncOptions, progress Progress) (*SyncJob, error) {
	job, _, err := a.jobs.Start(ctx, options, a.run(options, progress))

	return job, err
}

// JoinSyncAction starts a sync or joins the running one with the same options.
type JoinSyncAction struct {
	jobs *SyncCoordinator
	run  runnerFor
}

// Run returns ErrSyncBusy while a sync with other options runs.
func (a JoinSyncAction) Run(ctx context.Context, options SyncOptions) (*SyncJob, error) {
	return joinSync(ctx, a.jobs, a.run, options)
}

func joinSync(ctx context.Context, jobs *SyncCoordinator, run runnerFor, options SyncOptions) (*SyncJob, error) {
	job, _, err := jobs.JoinOrStart(ctx, options, run(options, nil))

	return job, err
}

// SyncStateAction reports the running or the last sync.
type SyncStateAction struct{ jobs *SyncCoordinator }

// Run starts nothing.
func (a SyncStateAction) Run() SyncSnapshot { return a.jobs.Snapshot() }

// AutoSyncAction syncs a watch that was just plugged in.
type AutoSyncAction struct {
	signedIn func() bool
	jobs     *SyncCoordinator
	run      runnerFor
}

// Run runs or joins the sync of epoch and describes its outcome. Without a
// signed-in account it has nothing to do and starts no sync. ok is false when
// ctx ended before the sync finished.
func (a AutoSyncAction) Run(ctx context.Context, epoch watchsession.ConnectionEpoch) (notes []string, ok bool) {
	if !a.signedIn() {
		return nil, true
	}

	job, err := joinSync(ctx, a.jobs, a.run, SyncOptions{Upload: true, Download: true, Epoch: epoch})
	if err != nil {
		return []string{"sync failed: " + err.Error()}, true
	}

	select {
	case <-job.Done():
		return syncNotes(job.Snapshot()), true
	case <-ctx.Done():
		return nil, false
	}
}

// syncNotes describes the outcome of a finished sync in a few phrases.
func syncNotes(state SyncSnapshot) []string {
	res := state.Result

	if state.Error != "" {
		return []string{"sync failed: " + state.Error}
	}

	if res == nil {
		return nil
	}

	var parts []string

	if res.Upload != nil && res.Upload.Uploaded > 0 {
		parts = append(parts, fmt.Sprintf("%d file(s) uploaded to Garmin Connect", res.Upload.Uploaded))
	}

	if res.Upload != nil && res.Upload.Failed > 0 {
		parts = append(parts, fmt.Sprintf("%d upload(s) failed", res.Upload.Failed))
	}

	written, failure := Written(res.Pulled)
	if written > 0 {
		parts = append(parts, fmt.Sprintf("%d item(s) from Connect written to the watch", written))
	}

	if failed := len(res.Pulled) - written; failure != "" {
		parts = append(parts, fmt.Sprintf("%d item(s) from Connect not written: %s", failed, failure))
	}

	if len(res.Errors) > 0 {
		parts = append(parts, fmt.Sprintf("%d sync error(s)", len(res.Errors)))
	}

	return parts
}
