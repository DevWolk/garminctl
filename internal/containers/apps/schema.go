package apps

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/ciq"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// loadSchema returns the settings form of an app: the one of the installed version,
// which stays on this computer once read, else the one of the store's latest version.
// ciqstore.ErrNoForm means that the store said it has neither.
func loadSchema(ctx context.Context, sess *watchsession.Session, app *App) (*ciqstore.Schema, error) {
	if app.ID == "" || app.FileName == "" {
		return nil, refusal.Unsupportedf("%s is not a Connect IQ store app", app.Name)
	}

	dx, err := sess.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	form, err := ciqstore.Load(ctx, app.ID, app.Version, dx.PartNumber)
	if err == nil {
		return form, nil
	}

	latest, latestErr := ciqstore.LatestVersion(ctx, app.ID)
	if latestErr == nil && latest != app.Version {
		if form, latestErr = ciqstore.Load(ctx, app.ID, latest, dx.PartNumber); latestErr == nil {
			return form, nil
		}
	}

	if latestErr != nil && refusal.KindOf(latestErr) != refusal.Missing {
		return nil, latestErr
	}

	return nil, err
}

// SchemaAction reads the settings form of an app.
type SchemaAction struct{}

// Run resolves an app and loads its form, with key only the setting it names.
func (SchemaAction) Run(ctx context.Context, sess *watchsession.Session, ref, key string) (*ciqstore.Schema, error) {
	app, err := findApp(ctx, sess, ref)
	if err != nil {
		return nil, err
	}

	form, err := loadSchema(ctx, sess, app)
	if err != nil || key == "" {
		return form, err
	}

	setting, ok := form.Get(key)
	if !ok {
		return nil, refusal.Invalidf("%s has no setting %q", app.Name, key)
	}

	form.Settings = []ciqstore.Setting{*setting}

	return form, nil
}

// describe lists the settings in the order of the file, with what the form of
// the store says about them.
func (as *AppSettings) describe(sc *ciqstore.Schema, err error) {
	if err != nil {
		as.SchemaError, as.SchemaMissing = err.Error(), errors.Is(err, ciqstore.ErrNoForm)
	} else {
		as.SchemaSource = sc.Source
	}

	for _, k := range as.Order {
		v := as.Values[k]

		item := AppSettingItem{Key: k, Value: v, Type: goTypeName(v)}
		if st, ok := schemaSetting(sc, k); ok {
			item.Label, item.Type, item.ReadOnly, item.Options = st.Label, st.Type, st.ReadOnly, len(st.Options)
			if st.Type == "select" {
				item.ValueLabel = st.OptionLabel(valueString(v))
			}
		}

		as.Items = append(as.Items, item)
	}
}

func goTypeName(v any) string {
	switch v.(type) {
	case bool:
		return "bool"
	case string:
		return "string"
	case float32, float64:
		return "float"
	case nil:
		return "null"
	}

	return "int"
}

func valueString(v any) string {
	switch x := v.(type) {
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	}

	return fmt.Sprint(v)
}

// convertWithSchema turns a user supplied value into the stored type using
// the schema: option labels become values, toggles accept on/off words,
// numbers are range-checked, read-only fields are rejected.
func convertWithSchema(st *ciqstore.Setting, existing, input any) (any, error) {
	if st.ReadOnly {
		return nil, fmt.Errorf("%s is read-only (informational)", st.Key)
	}

	in := valueString(input)

	switch st.Type {
	case "select":
		return convertSelect(st, existing, input, in)
	case "toggle":
		return convertToggle(st, existing, in)
	case "number":
		return convertNumber(st, existing, in)
	default:
		if st.MaxLength > 0 && len([]rune(in)) > st.MaxLength {
			return nil, fmt.Errorf("%s: longer than %d characters", st.Key, st.MaxLength)
		}

		return ciq.Coerce(existing, in)
	}
}

// convertSelect accepts an option label or one of the option values.
func convertSelect(st *ciqstore.Setting, existing, input any, in string) (any, error) {
	if _, isNum := input.(float64); !isNum {
		v, err := st.OptionValue(in)
		if err != nil {
			return nil, err
		}

		return ciq.Coerce(existing, v)
	}

	if st.OptionLabel(in) == "" {
		return nil, fmt.Errorf("%s: %s is not one of the allowed values", st.Key, in)
	}

	return ciq.Coerce(existing, in)
}

func convertToggle(st *ciqstore.Setting, existing any, in string) (any, error) {
	switch strings.ToLower(in) {
	case "true", "1", "on", "yes", "enabled":
		return ciq.Coerce(existing, true)
	case "false", "0", "off", "no", "disabled":
		return ciq.Coerce(existing, false)
	}

	return nil, fmt.Errorf("%s: expected on/off, got %q", st.Key, in)
}

func convertNumber(st *ciqstore.Setting, existing any, in string) (any, error) {
	f, err := strconv.ParseFloat(in, 64)
	if err != nil {
		return nil, fmt.Errorf("%s: number expected, got %q", st.Key, in)
	}

	if st.Min != "" {
		if mn, err := strconv.ParseFloat(st.Min, 64); err == nil && f < mn {
			return nil, fmt.Errorf("%s: %v is below the minimum %s", st.Key, f, st.Min)
		}
	}

	if st.Max != "" {
		if mx, err := strconv.ParseFloat(st.Max, 64); err == nil && f > mx {
			return nil, fmt.Errorf("%s: %v is above the maximum %s", st.Key, f, st.Max)
		}
	}

	if _, isInt := existing.(int32); isInt && f != math.Trunc(f) {
		return nil, fmt.Errorf("%s: whole number expected", st.Key)
	}

	return ciq.Coerce(existing, f)
}
