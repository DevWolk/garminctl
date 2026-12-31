package apps

import "github.com/DevWolk/garminctl/internal/ship/ciqstore"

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

// New builds the actions over the store, which knows the settings forms, and the
// folder for copies made before a change.
func New(store *ciqstore.Client, backups BackupDir) Actions {
	return Actions{
		Registry:   ReadRegistryAction{},
		Visibility: VisibilityAction{backups},
		Arrange:    ArrangeAction{backups},
		Pending:    PendingRegistryAction{},
		Restore:    RestoreRegistryAction{backups},
		Cancel:     CancelRegistryAction{},

		ReadSettings:  ReadSettingsAction{store},
		ApplySettings: ApplySettingsAction{store: store, backups: backups},
		Schema:        SchemaAction{store},

		Install: InstallPRGAction{},
		Remove:  RemoveAction{},
	}
}
