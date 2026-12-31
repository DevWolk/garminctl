package apps

import (
	"context"
	"fmt"
	"path"

	"github.com/DevWolk/garminctl/internal/ship/ciq"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ReadSettingsAction reads the settings of one app.
type ReadSettingsAction struct{}

// Run reads the app's settings with the labels of the store's form.
func (ReadSettingsAction) Run(ctx context.Context, sess *watchsession.Session, ref string) (*AppSettings, error) {
	as, err := readSettings(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	as.describe(loadSchema(ctx, sess, &as.App))

	return as, nil
}

// ApplySettingsAction changes settings of one app.
type ApplySettingsAction struct{}

// readSettings reads the .SET file of an app.
func readSettings(ctx context.Context, sess *watchsession.Session, ref string) (*AppSettings, error) {
	app, err := findApp(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	p := path.Join(watchsession.PathAppSettings, app.FileName+".SET")

	b, err := sess.ReadThrough(ctx, p, false)
	if err != nil {
		return nil, err
	}

	v, err := ciq.Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}

	d, ok := v.(ciq.Dict)
	if !ok {
		return nil, fmt.Errorf("%s: settings are a %T, not a dictionary", p, v)
	}

	as := &AppSettings{App: *app, Path: p, Settings: d, Values: map[string]any{}, Hints: AppHintsFor(app.ID), raw: b}
	for _, pair := range d {
		k := fmt.Sprint(pair.Key)
		as.Order = append(as.Order, k)
		as.Values[k] = ciq.ToJSONValue(pair.Value)
	}

	return as, nil
}

// Run updates keys of an app's .SET file, writes it back and reads it again.
// Values are coerced to the type of the existing value.
func (ApplySettingsAction) Run(ctx context.Context, sess *watchsession.Session, ref string, updates map[string]any) (*AppSettings, error) {
	if len(updates) == 0 {
		return nil, refusal.Invalidf("no values given")
	}

	as, err := readSettings(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	sc, schemaErr := loadSchema(ctx, sess, &as.App)
	for k, v := range updates {
		cur, ok := as.Settings.Get(k)
		if !ok {
			return nil, refusal.Invalidf("%s has no setting %q", as.App.Name, k)
		}

		var (
			nv  any
			err error
		)
		if st, found := schemaSetting(sc, k); found {
			nv, err = convertWithSchema(st, cur, v)
		} else {
			nv, err = ciq.Coerce(cur, v)
		}

		if err != nil {
			return nil, refusal.Invalidf("%s: %w", k, err)
		}

		as.Settings.Set(k, nv)
	}

	data, err := ciq.Encode(as.Settings)
	if err != nil {
		return nil, err
	}

	// The watch replaces the file in place, so a failed transfer can leave
	// the app without settings; the private copy is the only recovery path.
	backup, err := backupSettings(path.Base(as.Path), as.raw)
	if err != nil {
		return nil, fmt.Errorf("back up %s before writing: %w", as.Path, err)
	}

	if err := sess.WriteFile(ctx, as.Path, data); err != nil {
		return nil, fmt.Errorf("write %s (backup %s): %w", as.Path, backup, err)
	}

	saved, err := readSettings(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	saved.describe(sc, schemaErr)

	return saved, nil
}

func schemaSetting(sc *ciqstore.Schema, key string) (*ciqstore.Setting, bool) {
	if sc == nil {
		return nil, false
	}

	return sc.Get(key)
}
