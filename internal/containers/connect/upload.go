package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// uploadTarget is one of Garmin's upload endpoints.
type uploadTarget struct {
	URL     string
	Consent bool // needs a privacy consent in Connect; Garmin answers 403 without it
	What    string
}

// uploadTargets maps supported device XML data types to Garmin upload endpoints.
var uploadTargets = map[string]uploadTarget{
	"FIT_TYPE_4":  {URL: "/upload-service/upload/activity", What: "activities"},
	"FIT_TYPE_9":  {URL: "/upload-service/upload/weight", What: "weight"},
	"FIT_TYPE_32": {URL: "/upload-service/upload/wellness", What: "daily monitoring"},
	"FIT_TYPE_35": {URL: "/upload-service/upload/segment-list", What: "segments"},
	"FIT_TYPE_38": {URL: "https://golf.garmin.com/gcs-golfcommunity/api/v2/scorecard/fit", What: "golf scorecards"},
	"FIT_TYPE_41": {URL: "/upload-service/upload/changelog", What: "settings change log"},
	"FIT_TYPE_44": {URL: "/upload-service/upload/metrics", What: "fitness metrics"},
	"FIT_TYPE_49": {URL: "/upload-service/upload/wellness", What: "sleep"},
	"FIT_TYPE_57": {URL: "/upload-service/upload/sport-backup", What: "sport profiles backup"},
	"FIT_TYPE_68": {URL: "/upload-service/upload/hrvstatus", Consent: true, What: "HRV status"},
	"FIT_TYPE_70": {URL: "/upload-service/upload/partner", What: "health snapshot"},
	"FIT_TYPE_72": {URL: "/upload-service/upload/lha-backup", What: "training backup"},
	"FIT_TYPE_73": {URL: "/upload-service/upload/skintemp", Consent: true, What: "skin temperature"},
	"FIT_TYPE_74": {URL: "/upload-service/upload/primary-training-backup", Consent: true, What: "primary training device backup"},
	"FIT_TYPE_77": {URL: "/upload-service/upload/adaptive-coaching-schedule", Consent: true, What: "coaching schedule"},
	"FIT_TYPE_79": {URL: "/upload-service/upload/sleep-disruptions", Consent: true, What: "sleep disruptions"},
}

// Upload statuses of one file.
const (
	uploadStatusUploaded  = "uploaded"
	uploadStatusDuplicate = "duplicate"
	uploadStatusFailed    = "failed"
	uploadStatusSkipped   = "skipped"
)

// UploadedFile is one file sent to Connect.
type UploadedFile struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Status string `json:"status"` // uploaded, duplicate, failed, skipped
	Detail string `json:"detail,omitempty"`
}

// UploadResult summarises a sync-up run.
type UploadResult struct {
	Files     []UploadedFile `json:"files"`
	Uploaded  int            `json:"uploaded"`
	Duplicate int            `json:"duplicate"`
	Failed    int            `json:"failed"`
	Skipped   int            `json:"skipped"`
}

// Progress receives one line per file during an upload.
type Progress func(msg string)

// uploadRun is the state of one upload.
type uploadRun struct {
	c             *Cloud
	led           ledger
	res           *UploadResult
	consentDenied map[string]bool // data types Garmin refused with 403 in this run
	progress      Progress
}

// UploadTask sends what the watch recorded to Connect.
type UploadTask struct{}

// Run sends every file the watch recorded that has not been sent from
// this computer before. Files Garmin already has (synced by the phone) come
// back as duplicates and are remembered too. Nothing is deleted from the
// watch.
func (UploadTask) Run(ctx context.Context, c *Cloud, progress Progress) (*UploadResult, error) {
	dx, err := c.deviceXML(ctx)
	if err != nil {
		return nil, err
	}

	led, err := c.loadLedger(dx.UnitID)
	if err != nil {
		return nil, fmt.Errorf("load upload ledger: %w", err)
	}

	run := &uploadRun{c: c, led: led, res: &UploadResult{}, consentDenied: map[string]bool{}, progress: progress}

	for _, dt := range dx.DataTypes {
		t, ok := uploadTargets[dt.Name]
		if !ok {
			continue
		}

		for _, f := range dt.Files {
			if f.Direction != deviceinfo.DirectionOutput && f.Direction != deviceinfo.DirectionBoth {
				continue
			}

			if err := run.uploadFolder(ctx, dt.Name, t, f); err != nil {
				// Remember what Garmin accepted before the session ended, so
				// the next run does not send it again.
				if saveErr := c.saveLedger(dx.UnitID, run.led); saveErr != nil {
					err = errors.Join(err, fmt.Errorf("save upload ledger: %w", saveErr))
				}

				return run.res, err
			}
		}

		if err := c.saveLedger(dx.UnitID, run.led); err != nil {
			return run.res, fmt.Errorf("save upload ledger: %w", err)
		}
	}

	return run.res, nil
}

// uploadFolder uploads the new files of one data-type location. It returns an error
// only when nothing more can be uploaded, because the Connect session, the watch
// or the job is gone; other failures are recorded.
func (r *uploadRun) uploadFolder(ctx context.Context, dtName string, t uploadTarget, f deviceinfo.DataTypeFile) error {
	dir := strings.TrimRight(f.Path, "/")

	entries, err := r.c.list(ctx, dir)

	switch {
	case errors.Is(err, device.ErrNotFound):
		return nil
	case err != nil:
		return r.fail(ctx, UploadedFile{Path: dir, Kind: t.What}, err)
	}

	slices.SortFunc(entries, func(a, b device.Entry) int { return strings.Compare(a.Name, b.Name) })

	for _, e := range entries {
		if e.Dir || !strings.EqualFold(strings.TrimPrefix(path.Ext(e.Name), "."), strings.TrimPrefix(f.Extension, ".")) {
			continue
		}

		p := dir + "/" + e.Name

		stamp := fmt.Sprintf("%d|%s", e.Size, e.Modified)
		if r.led[p] == stamp {
			r.res.Skipped++
			continue
		}

		if err := r.uploadFile(ctx, dtName, t, p, e.Name, stamp); err != nil {
			return err
		}
	}

	return nil
}

// uploadFile uploads one uploadFile and records the outcome. It returns an error only when
// nothing more can be uploaded.
func (r *uploadRun) uploadFile(ctx context.Context, dtName string, t uploadTarget, p, name, stamp string) error {
	uf := UploadedFile{Path: p, Kind: t.What}
	if r.consentDenied[dtName] {
		uf.Status, uf.Detail = uploadStatusSkipped, "needs a privacy consent in Garmin Connect"
		r.res.Files = append(r.res.Files, uf)
		r.res.Skipped++

		return nil
	}

	data, err := r.c.read(ctx, p)
	if err != nil {
		return r.fail(ctx, uf, err)
	}

	st, body, err := r.c.gc.Upload(ctx, t.URL, name, data)
	switch {
	case errors.Is(err, gc.ErrNotLoggedIn):
		return err
	case err != nil:
		return r.fail(ctx, uf, err)
	case st == http.StatusOK || st == http.StatusCreated || st == http.StatusAccepted:
		uf.Status = uploadStatusUploaded
		if msg := importMessage(body); msg != "" {
			uf.Detail = msg
		}

		r.res.Uploaded++
		r.led[p] = stamp
	case st == http.StatusConflict:
		uf.Status, uf.Detail = uploadStatusDuplicate, "Garmin already has it"
		r.res.Duplicate++
		r.led[p] = stamp
	case st == http.StatusForbidden && t.Consent:
		uf.Status, uf.Detail = uploadStatusSkipped, "needs a privacy consent in Garmin Connect (Settings → Data & privacy)"
		r.consentDenied[dtName] = true
		r.res.Skipped++
	default:
		uf.Status, uf.Detail = uploadStatusFailed, (&gc.HTTPError{Status: st, Body: string(body), URL: t.URL}).Error()
		r.res.Failed++
	}

	r.record(uf)

	return nil
}

func (r *uploadRun) record(uf UploadedFile) {
	r.res.Files = append(r.res.Files, uf)

	line := uf.Path + ": " + uf.Status
	if uf.Detail != "" {
		line += " (" + uf.Detail + ")"
	}

	r.progress(line)
}

// fail records a file that could not be uploaded. When the failure means that no
// other file can be either, it records nothing and returns the reason.
func (r *uploadRun) fail(ctx context.Context, uf UploadedFile, cause error) error {
	if err := r.c.ended(ctx); err != nil {
		return err
	}

	uf.Status, uf.Detail = uploadStatusFailed, cause.Error()
	r.res.Failed++
	r.record(uf)

	return nil
}

// importMessage digs the human line out of an upload-service answer.
func importMessage(body []byte) string {
	var r struct {
		DetailedImportResult struct {
			Successes []struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			} `json:"successes"`
			Failures []struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			} `json:"failures"`
		} `json:"detailedImportResult"`
	}
	if json.Unmarshal(body, &r) != nil {
		return ""
	}

	for _, s := range r.DetailedImportResult.Successes {
		for _, m := range s.Messages {
			if m.Content != "" {
				return m.Content
			}
		}
	}

	for _, f := range r.DetailedImportResult.Failures {
		for _, m := range f.Messages {
			if m.Content != "" {
				return m.Content
			}
		}
	}

	return ""
}
