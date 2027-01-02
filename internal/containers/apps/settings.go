package apps

import (
	"context"
	"fmt"
	"path"
	"slices"

	"github.com/DevWolk/garminctl/internal/ship/ciq"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// ReadSettingsAction reads the settings of one app.
type ReadSettingsAction struct{ store *ciqstore.Client }

// Run reads the app's settings with the labels of the store's form.
func (a ReadSettingsAction) Run(ctx context.Context, sess *watchsession.Session, ref string) (*AppSettings, error) {
	settings, err := readSettings(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	settings.describe(loadSchema(ctx, a.store, sess, &settings.App))

	return settings, nil
}

// ApplySettingsAction changes settings of one app.
type ApplySettingsAction struct {
	store   *ciqstore.Client
	backups BackupDir
}

// readSettings reads the .SET file of an app.
func readSettings(ctx context.Context, sess *watchsession.Session, ref string) (*AppSettings, error) {
	app, err := findApp(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	p := path.Join(watchsession.PathAppSettings, app.FileName+".SET")

	b, err := sess.ReadFresh(ctx, p)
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

	return &AppSettings{App: *app, Path: p, values: d, raw: b}, nil
}

// Run updates keys of an app's .SET file, writes it back and returns these keys
// as the watch now has them. Values are coerced to the type of the existing value.
func (a ApplySettingsAction) Run(ctx context.Context, sess *watchsession.Session, ref string, updates map[string]any) (*AppSettings, error) {
	if len(updates) == 0 {
		return nil, refusal.Invalidf("no values given")
	}

	settings, err := readSettings(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	schema, schemaErr := loadSchema(ctx, a.store, sess, &settings.App)
	for k, v := range updates {
		cur, ok := settings.values.Get(k)
		if !ok {
			return nil, refusal.Invalidf("%s has no setting %q", settings.App.Name, k)
		}

		var (
			converted any
			err       error
		)
		if st, found := schemaSetting(schema, k); found {
			converted, err = convertWithSchema(st, cur, v)
		} else {
			converted, err = ciq.Coerce(cur, v)
		}

		if err != nil {
			return nil, refusal.Invalidf("%s: %w", k, err)
		}

		settings.values.Set(k, converted)
	}

	data, err := ciq.Encode(settings.values)
	if err != nil {
		return nil, err
	}

	// The watch replaces the file in place, so a failed transfer can leave
	// the app without settings; the private copy is the only recovery path.
	backup, err := a.backups.saveSettings(path.Base(settings.Path), settings.raw)
	if err != nil {
		return nil, fmt.Errorf("back up %s before writing: %w", settings.Path, err)
	}

	if err := sess.WriteFile(ctx, settings.Path, data); err != nil {
		return nil, fmt.Errorf("write %s (backup %s): %w", settings.Path, backup, err)
	}

	saved, err := readSettings(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	saved.describe(schema, schemaErr)
	saved.Items = slices.DeleteFunc(saved.Items, func(i AppSettingItem) bool {
		_, changed := updates[i.Key]
		return !changed
	})

	return saved, nil
}

func schemaSetting(sc *ciqstore.Schema, key string) (*ciqstore.Setting, bool) {
	if sc == nil {
		return nil, false
	}

	return sc.Get(key)
}
