package connect

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Actions are the operations of the connect feature, ready to call.
type Actions struct {
	Account    AccountAction
	Login      LoginAction
	VerifyCode VerifyCodeAction
	Logout     LogoutAction
	Request    RequestAction

	Status        StatusAction
	Settings      SettingsAction
	ApplySettings ApplySettingsAction
	Messages      MessagesAction

	StartSync StartSyncAction
	JoinSync  JoinSyncAction
	SyncState SyncStateAction
	AutoSync  AutoSyncAction
}

// ForgetCopies deletes the copies of the saved session that are kept outside
// the account store, such as application data backups.
type ForgetCopies func(context.Context) error

// New builds the actions over one account client and the runtime's one sync slot.
func New(account *gc.Client, cloudFor CloudFor, jobFor JobFor, jobs *SyncCoordinator, forget ForgetCopies) Actions {
	run := syncRunner(jobFor)

	return Actions{
		Account:    AccountAction{account},
		Login:      LoginAction{account},
		VerifyCode: VerifyCodeAction{account},
		Logout:     LogoutAction{account: account, forget: forget},
		Request:    RequestAction{account},

		Status:        StatusAction{cloudFor},
		Settings:      SettingsAction{cloudFor},
		ApplySettings: ApplySettingsAction{cloudFor},
		Messages:      MessagesAction{cloudFor},

		StartSync: StartSyncAction{jobs: jobs, run: run},
		JoinSync:  JoinSyncAction{jobs: jobs, run: run},
		SyncState: SyncStateAction{jobs},
		AutoSync:  AutoSyncAction{signedIn: account.LoggedIn, jobs: jobs, run: run},
	}
}

// Account is the sign-in saved on this computer.
type Account struct {
	SignedIn bool
	Email    string
}

// AccountAction reads the saved sign-in.
type AccountAction struct{ account *gc.Client }

// Run asks Garmin nothing.
func (a AccountAction) Run() Account {
	return Account{SignedIn: a.account.LoggedIn(), Email: a.account.Email()}
}

// LoginAction starts the account client's SSO and verification workflow.
type LoginAction struct{ account *gc.Client }

// Run preserves token/challenge persistence and client error policy.
func (a LoginAction) Run(ctx context.Context, email, password string) (*gc.LoginResult, error) {
	return a.account.Login(ctx, email, password)
}

// VerifyCodeAction completes the current persisted challenge.
type VerifyCodeAction struct{ account *gc.Client }

// Run leaves code validation and account locking with gc.
func (a VerifyCodeAction) Run(ctx context.Context, code string) error {
	return a.account.ResumeMFA(ctx, code)
}

// LogoutAction clears the account client's owned state and its copies.
type LogoutAction struct {
	account *gc.Client
	forget  ForgetCopies
}

// Run retains account-store protection and cleanup errors. Copies are deleted
// even when the store itself could not be cleared, and both failures are reported.
func (a LogoutAction) Run(ctx context.Context) error {
	return errors.Join(a.account.Logout(), a.forget(ctx))
}

// Request is one call of a Connect API that garminctl has no action for.
type Request struct {
	Method      string
	URL         string
	ContentType string
	Body        []byte
	OAuth1      bool // sign with OAuth1 instead of the bearer token
}

// RequestAction sends a raw request with the account's credentials.
type RequestAction struct{ account *gc.Client }

// Run returns the status and body of any answer.
func (a RequestAction) Run(ctx context.Context, r Request) (int, []byte, error) {
	if r.OAuth1 {
		return a.account.DoOAuth1(ctx, r.Method, r.URL, r.ContentType, r.Body)
	}

	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}

	return a.account.Do(ctx, r.Method, r.URL, r.ContentType, body)
}

// StatusAction reports the sign-in and whether the watch is on the account.
type StatusAction struct{ cloudFor CloudFor }

// Run needs no watch: without one sess is nil and the registration is unknown.
func (a StatusAction) Run(ctx context.Context, sess *watchsession.Session) *CloudStatus {
	return a.cloudFor(sess).Status(ctx)
}

// SettingsAction reads the device settings Connect keeps for the watch.
type SettingsAction struct{ cloudFor CloudFor }

// Run leaves out the keys the device does not support.
func (a SettingsAction) Run(ctx context.Context, sess *watchsession.Session) ([]CloudSetting, error) {
	return a.cloudFor(sess).Settings(ctx)
}

// ApplySettingsAction changes device settings in Connect.
type ApplySettingsAction struct{ cloudFor CloudFor }

// Run saves the changes and fetches the settings file Connect queues for them.
func (a ApplySettingsAction) Run(ctx context.Context, sess *watchsession.Session, changes map[string]any) (*CloudApplyResult, error) {
	return a.cloudFor(sess).SetSettings(ctx, changes)
}

// MessagesAction lists what Connect has queued for the watch.
type MessagesAction struct{ cloudFor CloudFor }

// Run delivers nothing.
func (a MessagesAction) Run(ctx context.Context, sess *watchsession.Session) ([]DeviceMessage, error) {
	return a.cloudFor(sess).Messages(ctx)
}
