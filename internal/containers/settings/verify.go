package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Statuses of a verified change.
const (
	StatusApplied    = "applied"
	StatusNotApplied = "not applied"
	StatusChanged    = "changed since"
	StatusPending    = "pending"
	StatusReplaced   = "replaced"
)

// VerifiedChange is an applied change with the value the watch has now.
type VerifiedChange struct {
	ResolvedChange
	Current any    `json:"current"`
	Status  string `json:"status"`
}

// VerifiedPlan is an applied plan checked against the watch. It is pending
// while its file is still in GARMIN/NewFiles.
type VerifiedPlan struct {
	Path    string           `json:"path"`
	Applied string           `json:"applied"`
	Pending bool             `json:"pending"`
	Changes []VerifiedChange `json:"changes"`
}

// VerifyResult lists the recorded plans, newest first.
type VerifyResult struct {
	Plans []VerifiedPlan `json:"plans"`
	Note  string         `json:"note"`
}

// VerifyAction checks the recorded applied plans against Settings.fit.
type VerifyAction struct {
	profile *fit.Profile
	store   *SnapshotStore
}

// Run tells what became of each recorded change: the watch has its value (applied), still
// the one from before it (not applied), or another one that was set later (changed since).
// A change that a newer applied plan changes again is marked replaced.
func (a VerifyAction) Run(ctx context.Context, sess *watchsession.Session) (*VerifyResult, error) {
	plans, err := a.store.plans()
	if err != nil {
		return nil, err
	}

	res := &VerifyResult{Plans: []VerifiedPlan{}}
	if len(plans) == 0 {
		res.Note = "No applied settings changes are recorded."
		return res, nil
	}

	sess.Invalidate(PathSettings)

	view, err := loadSettingsTask(ctx, sess, a.profile)
	if err != nil {
		return nil, err
	}

	seen := map[changeKey]bool{}

	for i, plan := range slices.Backward(plans) {
		vp := VerifiedPlan{Path: plan.Path, Applied: plan.Applied.UTC().Format("2006-01-02T15:04:05Z"), Changes: []VerifiedChange{}}

		_, err := sess.Stat(ctx, plan.Path)
		switch {
		case err == nil:
			vp.Pending = true
		case !errors.Is(err, device.ErrNotFound):
			return nil, err
		}

		for _, rc := range plan.Changes {
			vc := VerifiedChange{ResolvedChange: rc, Current: previousValue(view, rc)}
			key := keyOf(rc)
			raw := previousRaw(view, rc)

			switch {
			case vp.Pending:
				vc.Status = StatusPending
			case seen[key]:
				vc.Status = StatusReplaced
			case sameRaw(raw, rc.Raw):
				vc.Status = StatusApplied
			case sameValue(rc.Previous, vc.Current), sentEarlier(plans[:i], key, raw):
				vc.Status = StatusNotApplied
			default:
				vc.Status = StatusChanged
			}

			if !vp.Pending {
				seen[key] = true
			}

			vp.Changes = append(vp.Changes, vc)
		}

		res.Plans = append(res.Plans, vp)
	}

	res.Note = verifyNote(res.Plans)

	return res, nil
}

// sameValue compares a value of the record, which was JSON in between, with one of the
// watch.
func sameValue(recorded, current any) bool {
	before, err := json.Marshal(recorded)
	now, nowErr := json.Marshal(current)

	return err == nil && nowErr == nil && bytes.Equal(before, now)
}

// sentEarlier tells whether an earlier plan set the value that the watch has. It waited for
// the same unplug as the later one then, and the watch kept the earlier value.
func sentEarlier(earlier []AppliedPlan, key changeKey, current any) bool {
	for _, plan := range earlier {
		for _, rc := range plan.Changes {
			if keyOf(rc) == key && sameRaw(current, rc.Raw) {
				return true
			}
		}
	}

	return false
}

// verifyNote says what to do about the changes that the watch does not have.
func verifyNote(plans []VerifiedPlan) string {
	has := map[string]bool{}

	for _, p := range plans {
		for _, c := range p.Changes {
			has[c.Status] = true
		}
	}

	switch {
	case has[StatusPending]:
		return "Some changes are still waiting in GARMIN/NewFiles. Unplug the watch to apply them, then check again."
	case has[StatusNotApplied]:
		return "The watch did not take some changes; it may have refused the value."
	case has[StatusChanged]:
		return "Some settings were changed since, for example on the watch or by a Garmin Connect sync. Set them again if you want your values back."
	default:
		return "The watch has every recorded change."
	}
}

type changeKey struct {
	mesg    uint16
	index   int
	field   uint8
	element int
}

func keyOf(rc ResolvedChange) changeKey {
	k := changeKey{mesg: rc.MesgNum, index: rc.Index, field: rc.FieldNum, element: -1}
	if rc.ArrayIndex != nil {
		k.element = *rc.ArrayIndex
	}

	return k
}
