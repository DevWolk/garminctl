// Package apps owns the installed application registry and app operations.
package apps

import (
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/ciq"
)

// App is an installed application listed in GARMIN/Apps/OUT.BIN.
type App struct {
	ID       string `json:"id"`
	Type     int    `json:"type"`
	TypeName string `json:"typeName"`
	Name     string `json:"name"`
	Hidden   bool   `json:"hidden"` // field 4: hidden from activity, glance or app lists
	// Field 9. Some watches show no favourite mark.
	Favourite bool   `json:"favourite,omitempty"`
	Version   int    `json:"version,omitempty"`
	FileName  string `json:"fileName,omitempty"` // Connect IQ apps only, e.g. A1B2C3D4
	Size      int    `json:"size,omitempty"`
	NativeID  int    `json:"nativeId,omitempty"` // built-in apps only
	Native    bool   `json:"native"`
}

// IDKey is the form of an app id that store records and installed apps are
// matched on: ids compare without regard to case.
func IDKey(id string) string { return strings.ToLower(id) }

// UpdateAvailable reports whether the store's internal version latest is newer
// than the installed build.
func (a App) UpdateAvailable(latest int) bool { return latest > a.Version }

// PendingChanges is what the pending IN.BIN changes in the registry.
type PendingChanges struct {
	Entries []AppChange `json:"entries"`
	Order   []KindOrder `json:"order"` // kinds whose entries change places
}

// AppChange holds the flags of one entry that change on unplug, with the
// values they get.
type AppChange struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TypeName  string `json:"typeName"`
	Hidden    *bool  `json:"hidden,omitempty"`
	Favourite *bool  `json:"favourite,omitempty"`
}

// KindOrder is the order the entries of one kind get on unplug.
type KindOrder struct {
	TypeName string     `json:"typeName"`
	Apps     []OrderApp `json:"apps"`
}

// OrderApp names one entry of a KindOrder.
type OrderApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AppSettingItem is one setting with its label and current value.
type AppSettingItem struct {
	Key        string `json:"key"`
	Label      string `json:"label,omitempty"`
	Type       string `json:"type"` // select, toggle, text, number, or the raw Go type when no schema
	Value      any    `json:"value"`
	ValueLabel string `json:"valueLabel,omitempty"`
	ReadOnly   bool   `json:"readOnly,omitempty"`
	Options    int    `json:"options,omitempty"` // number of dropdown options (see schema)
}

// AppSettings is the settings of one Connect IQ app.
type AppSettings struct {
	App          App              `json:"app"`
	Path         string           `json:"path"`
	Settings     ciq.Dict         `json:"-"`
	Values       map[string]any   `json:"values"`
	Order        []string         `json:"order"`
	Items        []AppSettingItem `json:"items"`
	SchemaSource string           `json:"schemaSource,omitempty"`
	SchemaError  string           `json:"schemaError,omitempty"`
	// SchemaMissing says that the store has no settings page for the app, so its
	// values have no known limits.
	SchemaMissing bool      `json:"schemaMissing,omitempty"`
	Hints         *AppHints `json:"hints,omitempty"`

	raw []byte // the .SET bytes as read, kept for the backup before a rewrite
}
