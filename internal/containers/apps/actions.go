package apps

import "github.com/DevWolk/garminctl/internal/ship/watchsession"

// SchemaCacheFor returns the schema cache of a watch session. The caller holds
// the session's lease.
type SchemaCacheFor func(*watchsession.Session) *SchemaCache

// Actions are the operations of the apps feature, ready to call.
type Actions struct {
	Registry   ReadRegistryAction
	Visibility VisibilityAction
	Arrange    ArrangeAction
	Pending    PendingRegistryAction
	Restore    RestoreRegistryAction
	Cancel     CancelRegistryAction

	ReadSettings  ReadSettingsAction
	ApplySettings ApplySettingsAction
	Schema        SchemaAction

	Install InstallPRGAction
	Remove  RemoveAction
}

// New builds the actions. cacheFor returns the schema cache of the watch
// session an action runs in; the actions share it.
func New(cacheFor SchemaCacheFor) Actions {
	return Actions{
		Registry:   ReadRegistryAction{},
		Visibility: VisibilityAction{},
		Arrange:    ArrangeAction{},
		Pending:    PendingRegistryAction{},
		Restore:    RestoreRegistryAction{},
		Cancel:     CancelRegistryAction{},

		ReadSettings:  ReadSettingsAction{cacheFor},
		ApplySettings: ApplySettingsAction{cacheFor},
		Schema:        SchemaAction{cacheFor},

		Install: InstallPRGAction{cacheFor},
		Remove:  RemoveAction{cacheFor},
	}
}
