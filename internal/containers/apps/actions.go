package apps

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

// New builds the actions.
func New() Actions {
	return Actions{
		Registry:   ReadRegistryAction{},
		Visibility: VisibilityAction{},
		Arrange:    ArrangeAction{},
		Pending:    PendingRegistryAction{},
		Restore:    RestoreRegistryAction{},
		Cancel:     CancelRegistryAction{},

		ReadSettings:  ReadSettingsAction{},
		ApplySettings: ApplySettingsAction{},
		Schema:        SchemaAction{},

		Install: InstallPRGAction{},
		Remove:  RemoveAction{},
	}
}
