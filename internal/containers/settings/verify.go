package settings

import (
	"context"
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

// NewVerifyAction reads plans from the store.
func NewVerifyAction(profile *fit.Profile, store *SnapshotStore) *VerifyAction {
	return &VerifyAction{profile: profile, store: store}
}

// Run reports for each recorded change whether the watch has its value. A
// change that a newer applied plan changes again is marked replaced.
func (a *VerifyAction) Run(ctx context.Context, sess *watchsession.Session) (*VerifyResult, error) {
	plans, err := a.store.Plans()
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
	pending, missed := false, false

	for _, plan := range slices.Backward(plans) {
		vp := VerifiedPlan{Path: plan.Path, Applied: plan.Applied.UTC().Format("2006-01-02T15:04:05Z"), Changes: []VerifiedChange{}}

		_, err := sess.Stat(ctx, plan.Path)
		switch {
		case err == nil:
			vp.Pending, pending = true, true
		case !errors.Is(err, device.ErrNotFound):
			return nil, err
		}

		for _, rc := range plan.Changes {
			vc := VerifiedChange{ResolvedChange: rc, Current: previousValue(view, rc)}
			key := keyOf(rc)

			switch {
			case vp.Pending:
				vc.Status = StatusPending
			case seen[key]:
				vc.Status = StatusReplaced
			case sameRaw(previousRaw(view, rc), rc.Raw):
				vc.Status = StatusApplied
			default:
				vc.Status, missed = StatusNotApplied, true
			}

			if !vp.Pending {
				seen[key] = true
			}

			vp.Changes = append(vp.Changes, vc)
		}

		res.Plans = append(res.Plans, vp)
	}

	switch {
	case pending:
		res.Note = "Some changes are still waiting in GARMIN/NewFiles. Unplug the watch to apply them, then check again."
	case missed:
		res.Note = "The watch did not take some changes; it may have refused the value."
	default:
		res.Note = "The watch has every recorded change."
	}

	return res, nil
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
