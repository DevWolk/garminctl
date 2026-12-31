package connect

import (
	"bytes"
	"context"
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

// New builds the actions over one account, the watch and the runtime's one sync slot.
func New(account OpenAccount, watch *watchsession.Manager, cloudFor CloudFor, jobFor JobFor, jobs *SyncCoordinator) Actions {
	sync := SyncSubAction{account: account, watch: watch, jobs: jobs, jobFor: jobFor}

	return Actions{
		Account:    AccountAction{account},
		Login:      LoginAction{account},
		VerifyCode: VerifyCodeAction{account},
		Logout:     LogoutAction{account},
		Request:    RequestAction{account},

		Status:        StatusAction{cloudFor: cloudFor, watch: watch},
		Settings:      SettingsAction{cloudFor},
		ApplySettings: ApplySettingsAction{cloudFor: cloudFor},
		Messages:      MessagesAction{cloudFor},

		StartSync: StartSyncAction{sync},
		JoinSync:  JoinSyncAction{sync},
		SyncState: SyncStateAction{jobs},
		AutoSync:  AutoSyncAction{account: account, sync: sync},
	}
}

// Account is the sign-in saved on this computer.
type Account struct {
	SignedIn bool
	Email    string
}

// AccountAction reads the saved sign-in.
type AccountAction struct{ account OpenAccount }

// Run asks Garmin nothing.
func (a AccountAction) Run() Account {
	account := a.account()

	return Account{SignedIn: account.LoggedIn(), Email: account.Email()}
}

// LoginAction starts the account client's SSO and verification workflow.
type LoginAction struct{ account OpenAccount }

// Run preserves token/challenge persistence and client error policy.
func (a LoginAction) Run(ctx context.Context, email, password string) (*gc.LoginResult, error) {
	return a.account().Login(ctx, email, password)
}

// VerifyCodeAction completes the current persisted challenge.
type VerifyCodeAction struct{ account OpenAccount }

// Run leaves code validation and account locking with gc.
func (a VerifyCodeAction) Run(ctx context.Context, code string) error {
	return a.account().ResumeMFA(ctx, code)
}

// LogoutAction clears the account client's owned state.
type LogoutAction struct{ account OpenAccount }

// Run retains account-store protection and cleanup errors.
func (a LogoutAction) Run() error { return a.account().Logout() }

// Request is one call of a Connect API that garminctl has no action for.
type Request struct {
	Method      string
	URL         string
	ContentType string
	Body        []byte
	OAuth1      bool // sign with OAuth1 instead of the bearer token
}

// RequestAction sends a raw request with the account's credentials.
type RequestAction struct{ account OpenAccount }

// Run returns the status and body of any answer.
func (a RequestAction) Run(ctx context.Context, r Request) (int, []byte, error) {
	if r.OAuth1 {
		return a.account().DoOAuth1(ctx, r.Method, r.URL, r.ContentType, r.Body)
	}

	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}

	return a.account().Do(ctx, r.Method, r.URL, r.ContentType, body)
}
