package connect

import (
	"context"
	"errors"
	"fmt"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// SyncResult is a full sync: upload, then pull.
type SyncResult struct {
	Upload *UploadResult `json:"upload,omitempty"`
	Pulled []PulledFile  `json:"pulled"`
	Errors []string      `json:"errors,omitempty"`
}

// SyncSubAction runs a sync as the one job of the process: it uploads what the
// watch recorded, then delivers what Connect has queued. Starting a sync,
// joining one and syncing a watch that was plugged in share it.
type SyncSubAction struct {
	account  OpenAccount
	watch    *watchsession.Manager
	jobs     *SyncCoordinator
	cloudFor CloudFor
	upload   UploadTask
	pull     PullTask
}

// ready opens the watch for a sync that names no connection. Who is not signed in
// hears that first.
func (s SyncSubAction) ready(ctx context.Context, options *SyncOptions) error {
	if !s.account().LoggedIn() {
		return gc.ErrNotLoggedIn
	}

	if options.Epoch != 0 {
		return nil
	}

	epoch, err := s.watch.Connect(ctx)
	options.Epoch = epoch

	return err
}

// start runs a job of its own. progress also receives the lines of the job's
// log; it may be nil.
func (s SyncSubAction) start(ctx context.Context, options SyncOptions, progress Progress) (*SyncJob, error) {
	if s.jobs.Snapshot().Running {
		return nil, ErrSyncBusy // the running sync may hold the watch for long
	}

	if err := s.ready(ctx, &options); err != nil {
		return nil, err
	}

	return s.jobs.Start(ctx, options, s.runner(options, progress))
}

// join also accepts the running job if it has the same options.
func (s SyncSubAction) join(ctx context.Context, options SyncOptions) (*SyncJob, error) {
	if err := s.ready(ctx, &options); err != nil {
		return nil, err
	}

	return s.jobs.JoinOrStart(ctx, options, s.runner(options, nil))
}

func (s SyncSubAction) runner(options SyncOptions, progress Progress) SyncRunner {
	cloud := s.cloudFor(options.Epoch)

	return func(ctx context.Context, log Progress) (*SyncResult, error) {
		return s.run(ctx, cloud, options, func(line string) {
			log(line)

			if progress != nil {
				progress(line)
			}
		})
	}
}

// run ends with the watch connection the job was started for.
func (s SyncSubAction) run(ctx context.Context, c *Cloud, options SyncOptions, progress Progress) (*SyncResult, error) {
	bound, release, err := c.watch.BindEpoch(ctx, c.epoch)
	if err != nil {
		return nil, err
	}
	defer release()

	result, err := s.steps(bound, c, options, progress)
	if ended := c.ended(bound); ended != nil && !errors.Is(err, ended) {
		err = errors.Join(err, ended)
	}

	return result, err
}

func (s SyncSubAction) steps(ctx context.Context, c *Cloud, options SyncOptions, progress Progress) (*SyncResult, error) {
	if !c.gc.LoggedIn() {
		return nil, gc.ErrNotLoggedIn
	}

	res := &SyncResult{}

	if options.Upload {
		up, err := s.upload.Run(ctx, c, progress)
		res.Upload = up

		switch {
		case errors.Is(err, gc.ErrNotLoggedIn), c.ended(ctx) != nil:
			return res, err // run adds why the connection to the watch ended
		case err != nil:
			res.Errors = append(res.Errors, "upload: "+err.Error())
		}
	}

	if options.Download {
		pulled, err := s.pull.Run(ctx, c, progress)
		res.Pulled = pulled

		switch {
		case errors.Is(err, gc.ErrNotLoggedIn), c.ended(ctx) != nil:
			return res, err // run adds why the connection to the watch ended
		case err != nil:
			res.Errors = append(res.Errors, "download: "+err.Error())
		}
	}

	return res, nil
}

// StartSyncAction starts a sync of its own.
type StartSyncAction struct{ sync SyncSubAction }

// Run returns ErrSyncBusy while another sync runs. progress may be nil.
func (a StartSyncAction) Run(ctx context.Context, options SyncOptions, progress Progress) (*SyncJob, error) {
	return a.sync.start(ctx, options, progress)
}

// JoinSyncAction starts a sync or joins the running one with the same options.
type JoinSyncAction struct{ sync SyncSubAction }

// Run returns ErrSyncBusy while a sync with other options runs.
func (a JoinSyncAction) Run(ctx context.Context, options SyncOptions) (*SyncJob, error) {
	return a.sync.join(ctx, options)
}

// SyncStateAction reports the running or the last sync.
type SyncStateAction struct{ jobs *SyncCoordinator }

// Run starts nothing.
func (a SyncStateAction) Run() SyncSnapshot { return a.jobs.Snapshot() }

// AutoSyncAction syncs a watch that was just plugged in.
type AutoSyncAction struct {
	account OpenAccount
	sync    SyncSubAction
}

// signedOut says that no sync ran. It is no failure: who stays signed out has turned the
// sync off that way.
const signedOut = "nothing synced, you are signed out of Garmin Connect"

// Run runs or joins the sync of epoch and describes its outcome in a few phrases, none
// when there was nothing to do. Without a signed-in account it starts no sync and says
// so. failed tells that the sync ended early, or brought nothing because something went
// wrong. When ctx ends first, there is nothing to describe.
func (a AutoSyncAction) Run(ctx context.Context, epoch watchsession.ConnectionEpoch) (notes []string, failed bool) {
	account := a.account()
	if err := account.StoreError(); err != nil {
		return []string{"sync failed: " + err.Error()}, true
	}

	if !account.LoggedIn() {
		return []string{signedOut}, false
	}

	job, err := a.sync.join(ctx, SyncOptions{Upload: true, Download: true, Epoch: epoch})
	if err != nil {
		return []string{"sync failed: " + err.Error()}, true
	}

	select {
	case <-job.Done():
		return syncNotes(job.Snapshot())
	case <-ctx.Done():
		return nil, false
	}
}

// syncNotes describes a finished sync in the terms of AutoSyncAction.Run.
func syncNotes(state SyncSnapshot) (notes []string, failed bool) {
	// Somebody has signed out while the sync ran, here or in another process.
	left := state.Error == gc.ErrNotLoggedIn.Error()
	if state.Error != "" && !left {
		return []string{"sync failed: " + state.Error}, true
	}

	moved := false
	if state.Result != nil {
		notes, moved = state.Result.notes()
	}

	switch {
	case left && len(notes) == 0:
		return []string{signedOut}, false
	case left:
		notes = append(notes, "the rest waits, you are signed out of Garmin Connect")
	}

	return notes, len(notes) > 0 && !moved
}

// notes names what a sync moved and what failed, and tells whether it moved anything.
func (r *SyncResult) notes() (notes []string, moved bool) {
	if r.Upload != nil && r.Upload.Uploaded > 0 {
		moved = true

		notes = append(notes, fmt.Sprintf("%d file(s) uploaded to Garmin Connect", r.Upload.Uploaded))
	}

	if r.Upload != nil && r.Upload.Failed > 0 {
		notes = append(notes, fmt.Sprintf("%d upload(s) failed", r.Upload.Failed))
	}

	written, failure := Written(r.Pulled)
	if written > 0 {
		moved = true

		notes = append(notes, fmt.Sprintf("%d item(s) from Connect written to the watch", written))
	}

	if missing := len(r.Pulled) - written; failure != "" {
		notes = append(notes, fmt.Sprintf("%d item(s) from Connect failed: %s", missing, failure))
	}

	if len(r.Errors) > 0 {
		notes = append(notes, fmt.Sprintf("%d sync error(s)", len(r.Errors)))
	}

	return notes, moved
}
