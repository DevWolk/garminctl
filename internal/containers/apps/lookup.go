package apps

import (
	"context"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// findApp resolves a store app by file id, store id or name. It matches exactly
// first, then by part of the name; a ref that matches more than one app is
// refused.
func findApp(ctx context.Context, sess *watchsession.Session, ref string) (*App, error) {
	apps, err := readRegistry(ctx, sess)
	if err != nil {
		return nil, err
	}

	ref = strings.TrimSpace(ref)

	var exact, partial []*App

	for i := range apps {
		a := &apps[i]
		if a.FileName == "" {
			continue
		}

		if strings.EqualFold(a.FileName, ref) || strings.EqualFold(a.ID, ref) || strings.EqualFold(a.Name, ref) {
			exact = append(exact, a)
		} else if strings.Contains(strings.ToLower(a.Name), strings.ToLower(ref)) {
			partial = append(partial, a)
		}
	}

	found := exact
	if len(found) == 0 {
		found = partial
	}

	if len(found) == 0 {
		return nil, refusal.Missingf("no Connect IQ app matches %q", ref)
	}

	if err := oneApp(ref, found); err != nil {
		return nil, err
	}

	return found[0], nil
}
