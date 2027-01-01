package gc

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const newTestEmail = "new@example.invalid"

// otherProcess is what a second client of the same file does, as a command in a
// terminal does beside a server.
type otherProcess func(*Client) error

func saves(s Session) otherProcess {
	return func(c *Client) error { return c.saveSession(s) }
}

// signIn is a saved session whose access token is valid for an hour.
func signIn(email, token string) Session {
	return Session{Email: email, OAuth1: &OAuth1Token{Token: token}, OAuth2: &OAuth2Token{
		TokenType: "Bearer", AccessToken: "access of " + token, ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}}
}

var exchangedToken = regexp.MustCompile(`oauth_token="([^"]*)"`)

// exchangeServer answers the exchange of a token and lists the tokens it was asked
// about. answer runs first and returns the status.
func exchangeServer(tokens *[]string, answer func(token string) int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == exchangePath {
			token := exchangedToken.FindStringSubmatch(r.Header.Get("Authorization"))[1]
			*tokens = append(*tokens, token)

			if status := answer(token); status != http.StatusOK {
				http.Error(w, "refused", status)
				return
			}
		}

		(&fakeSSO{}).ServeHTTP(w, r)
	})
}

// savedEmail is the account the file names, "" without a file.
func savedEmail(t *testing.T, path string) string {
	t.Helper()

	s, err := loadSession(path)
	if err != nil {
		t.Fatal(err)
	}

	return s.Email
}

func TestARenewalFollowsWhatAnotherProcessDid(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name      string
		other     otherProcess
		bearer    string
		err       error
		email     string
		exchanged []string
	}{
		{name: "nothing", other: func(*Client) error { return nil }, bearer: "Bearer test-access", email: oldTestEmail, exchanged: []string{"test-token"}},
		{name: "signed out", other: (*Client).Logout, err: ErrNotLoggedIn},
		{name: "signed in with another account", other: saves(signIn(newTestEmail, "new-token")), bearer: "Bearer access of new-token", email: newTestEmail},
		{name: "signed in with another account long ago", other: saves(Session{Email: newTestEmail, OAuth1: &OAuth1Token{Token: "new-token"}}), bearer: "Bearer test-access", email: newTestEmail, exchanged: []string{"new-token"}},
		{name: "renewed the token", other: saves(signIn(oldTestEmail, "test-token")), bearer: "Bearer access of test-token", email: oldTestEmail},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "session.json")
			if err := New(path).saveSession(testSession(oldTestEmail)); err != nil {
				t.Fatal(err)
			}

			var exchanged []string

			client := fakeSSOClient(t, path, exchangeServer(&exchanged, func(string) int { return http.StatusOK }))
			running := client()

			if err := tt.other(client()); err != nil {
				t.Fatal(err)
			}

			bearer, err := running.bearer(t.Context())
			if bearer != tt.bearer || !errors.Is(err, tt.err) {
				t.Fatalf("bearer = %q, %v; want %q, %v", bearer, err, tt.bearer, tt.err)
			}

			if saved := savedEmail(t, path); running.Email() != tt.email || running.LoggedIn() != (tt.email != "") || saved != tt.email {
				t.Errorf("works with %q, signed in %t, the file names %q; want %q", running.Email(), running.LoggedIn(), saved, tt.email)
			}

			if !slices.Equal(exchanged, tt.exchanged) {
				t.Errorf("exchanged tokens = %q, want %q", exchanged, tt.exchanged)
			}
		})
	}
}

// Garmin's answer is about the sign-in that was there when it was asked.
func TestAnAnswerAboutAnOldSignInLeavesTheNewState(t *testing.T) {
	t.Parallel()

	for name, other := range map[string]struct {
		act   otherProcess
		email string
	}{
		"signed out":                     {act: (*Client).Logout},
		"signed in with another account": {act: saves(signIn(newTestEmail, "new-token")), email: newTestEmail},
	} {
		for _, status := range []int{http.StatusOK, http.StatusUnauthorized} {
			t.Run(name+", "+http.StatusText(status), func(t *testing.T) {
				t.Parallel()

				path := filepath.Join(t.TempDir(), "session.json")
				if err := New(path).saveSession(testSession(oldTestEmail)); err != nil {
					t.Fatal(err)
				}

				var exchanged []string

				client := fakeSSOClient(t, path, exchangeServer(&exchanged, func(string) int {
					if err := other.act(New(path)); err != nil {
						t.Error(err)
					}

					return status
				}))
				running := client()

				if _, err := running.bearer(t.Context()); !errors.Is(err, ErrNotLoggedIn) || !strings.Contains(err.Error(), "the account changed") {
					t.Fatalf("bearer = %v", err)
				}

				if saved := savedEmail(t, path); saved != other.email || running.Email() != other.email {
					t.Errorf("the file names %q and the client works with %q, want %q", saved, running.Email(), other.email)
				}

				if len(exchanged) != 1 {
					t.Errorf("exchanged tokens = %q", exchanged)
				}
			})
		}
	}
}

// Who signs in again in a terminal because Garmin refuses the session may be waiting for
// the code when a server hears of the refusal.
func TestARefusedSessionLeavesAWaitingVerification(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "session.json")
	if err := New(path).saveSession(testSession(oldTestEmail)); err != nil {
		t.Fatal(err)
	}

	var exchanged []string

	client := fakeSSOClient(t, path, exchangeServer(&exchanged, func(token string) int {
		if token == "test-token" {
			return http.StatusUnauthorized
		}

		return http.StatusOK
	}))
	running := client()
	startTestLogin(t, client())

	if _, err := running.bearer(t.Context()); !errors.Is(err, ErrNotLoggedIn) || savedEmail(t, path) != "" {
		t.Fatalf("bearer = %v, the file names %q", err, savedEmail(t, path))
	}

	if err := client().ResumeMFA(t.Context(), "654321"); err != nil {
		t.Fatalf("the code of the other process: %v", err)
	}
}

// A file that cannot be read may hold a newer sign-in.
func TestARenewalKeepsAFileItCannotRead(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "session.json")
	if err := New(path).saveSession(testSession(oldTestEmail)); err != nil {
		t.Fatal(err)
	}

	var exchanged []string

	running := fakeSSOClient(t, path, exchangeServer(&exchanged, func(string) int { return http.StatusOK }))()

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := running.bearer(t.Context()); err == nil || !strings.HasPrefix(err.Error(), "read Garmin Connect session: ") {
		t.Fatalf("bearer = %v", err)
	}

	if saved, err := os.ReadFile(path); err != nil || string(saved) != "{" || exchanged != nil {
		t.Fatalf("the file holds %q, %v; exchanged tokens = %q", saved, err, exchanged)
	}
}
