// Package gc talks to Garmin Connect the way the Garmin Connect Mobile app
// does: Garmin SSO sign-in, an OAuth 1.0 token from the preauthorized
// endpoint, exchanged for an OAuth 2.0 bearer used against connectapi.
package gc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Garmin endpoints and the client identity of the Connect Mobile app.
const (
	garminDomain = "garmin.com"
	ssoURL       = "https://sso.garmin.com"
	apiURL       = "https://connectapi.garmin.com"
	serviceURL   = "https://mobile.integration.garmin.com/gcm/android"
	clientID     = "GCM_ANDROID_DARK"
	consumerURL  = "https://thegarth.s3.amazonaws.com/oauth_consumer.json"
	ssoUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148"
	oauthUA      = "com.garmin.android.apps.connectmobile"
	apiUserAgent = "GCM-iOS-5.22.1.4"
)

// ErrNotLoggedIn is returned when no valid session exists.
var ErrNotLoggedIn = refusal.SignInf("not signed in to Garmin Connect")

// OAuth1Token is the long-lived token (about a year).
type OAuth1Token struct {
	Token         string `json:"oauth_token"`
	Secret        string `json:"oauth_token_secret"`
	MFAToken      string `json:"mfa_token,omitempty"`
	MFAExpiration string `json:"mfa_expiration_timestamp,omitempty"`
}

// OAuth2Token is the short-lived bearer (about an hour).
type OAuth2Token struct {
	Scope            string `json:"scope"`
	JTI              string `json:"jti"`
	TokenType        string `json:"token_type"`
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int64  `json:"expires_in"`
	ExpiresAt        int64  `json:"expires_at"`
	RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
	RefreshExpiresAt int64  `json:"refresh_token_expires_at"`
}

func (t *OAuth2Token) expired() bool { return t == nil || t.ExpiresAt-60 < time.Now().Unix() }

// Session is what gets persisted.
type Session struct {
	Email   string       `json:"email"`
	OAuth1  *OAuth1Token `json:"oauth1"`
	OAuth2  *OAuth2Token `json:"oauth2"`
	SavedAt time.Time    `json:"savedAt"`
}

type consumer struct {
	Key    string `json:"consumer_key"`
	Secret string `json:"consumer_secret"`
}

// The Connect app's OAuth consumer, set at build time with -ldflags -X.
// Builds without it download the key from consumerURL.
var (
	buildConsumerKey    string
	buildConsumerSecret string
)

// builtConsumer returns the build-time consumer, or nil when the build has none.
func builtConsumer(key, secret string) *consumer {
	if key == "" || secret == "" {
		return nil
	}

	return &consumer{Key: key, Secret: secret}
}

// Client is a Garmin Connect session. Safe for concurrent use.
type Client struct {
	HTTP *http.Client

	mu     sync.Mutex
	authMu sync.Mutex
	// refreshMu lets one caller exchange an expired token while the others
	// wait and use its result. Sign-in under authMu never takes it.
	refreshMu sync.Mutex
	now       func() time.Time
	store     string
	storeErr  error
	sess      Session
	consumer  *consumer
	pending   *pendingLogin
}

// DefaultStorePath returns garminctl/garmin-connect.json under the platform
// config directory. An unavailable config directory returns an empty path;
// New reports that failure through StoreError and authentication operations.
func DefaultStorePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}

	return filepath.Join(dir, "garminctl", "garmin-connect.json")
}

// New creates a client and loads a saved session from store, if any. The client works
// with that one until it needs a new token, and then reads the file again.
func New(store string) *Client {
	c := &Client{HTTP: &http.Client{Timeout: 5 * time.Minute, CheckRedirect: checkRedirect}, store: store, now: time.Now}
	c.consumer = builtConsumer(buildConsumerKey, buildConsumerSecret)
	c.sess, c.storeErr = loadSession(store)

	return c
}

// StoreError reports a saved-session read or protection failure. A missing
// session file is normal.
func (c *Client) StoreError() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.storeErr
}

// LoggedIn reports whether a usable session is stored.
func (c *Client) LoggedIn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.sess.OAuth1 != nil && c.sess.OAuth1.Token != ""
}

// Email returns the signed-in address.
func (c *Client) Email() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.sess.Email
}

// Logout forgets the session and a sign-in that waits for its code.
func (c *Client) Logout() error {
	c.authMu.Lock()
	defer c.authMu.Unlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := prepareStoreDir(c.store); err != nil {
		return err
	}

	if err := c.clearPending(); err != nil {
		return err
	}

	return c.removeSession()
}

// removeSession deletes the saved session. The caller holds mu.
func (c *Client) removeSession() error {
	if err := os.Remove(c.store); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	c.sess = Session{}
	c.storeErr = nil

	return nil
}

// reload takes over what the file says now: another garminctl process may have signed in
// or out, or renewed the token. The caller holds mu.
func (c *Client) reload() error {
	stored, err := loadSession(c.store)
	if err == nil {
		c.sess = stored
	}

	return err
}

func (c *Client) saveSession(s Session) error {
	if c.storeErr != nil {
		return c.storeErr
	}

	s.SavedAt = time.Now()

	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}

	if err := writeStore(c.store, b); err != nil {
		return err
	}

	c.sess = s

	return nil
}

func ssoHeaders(req *http.Request, site string) {
	req.Header.Set("User-Agent", ssoUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Site", site)
}

// LoginResult says whether a second factor is needed.
type LoginResult struct {
	NeedsMFA  bool   `json:"needsMfa"`
	MFAMethod string `json:"mfaMethod,omitempty"`
}

type ssoResponse struct {
	ResponseStatus struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"responseStatus"`
	ServiceTicketID string `json:"serviceTicketId"`
	CustomerMFAInfo struct {
		LastMFAMethod string `json:"mfaLastMethodUsed"`
	} `json:"customerMfaInfo"`
}

// Login signs in with email and password. If Garmin asks for a second
// factor the result says so and ResumeMFA completes the sign-in.
func (c *Client) Login(ctx context.Context, email, password string) (*LoginResult, error) {
	c.authMu.Lock()
	defer c.authMu.Unlock()

	if err := c.prepareLogin(ctx); err != nil {
		return nil, err
	}

	jar := newRecordingJar(c.now)
	hc := c.ssoClient(jar)
	params := url.Values{"clientId": {clientID}, "locale": {"en-US"}, "service": {serviceURL}}
	signin := ssoURL + "/mobile/sso/en/sign-in?" + params.Encode()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, signin, nil)
	ssoHeaders(req, "none")

	// The answer is not used; only the cookies matter.
	if _, _, _, err := send(hc, req); err != nil {
		return nil, fmt.Errorf("sso: %w", err)
	}

	body, _ := json.Marshal(map[string]any{"username": email, "password": password, "rememberMe": false, "captchaToken": ""})

	var r ssoResponse
	if err := c.ssoJSON(ctx, hc, "/mobile/api/login?"+params.Encode(), signin, body, &r); err != nil {
		return nil, err
	}

	switch r.ResponseStatus.Type {
	case "SUCCESSFUL":
		return &LoginResult{}, c.complete(ctx, hc, email, r.ServiceTicketID)
	case "MFA_REQUIRED":
		method := r.CustomerMFAInfo.LastMFAMethod
		if method == "" {
			method = "email"
		}

		if err := c.startPending(hc, jar, params, email, method); err != nil {
			return nil, err
		}

		return &LoginResult{NeedsMFA: true, MFAMethod: method}, nil
	}

	msg := r.ResponseStatus.Message
	if msg == "" {
		msg = r.ResponseStatus.Type
	}

	if msg == "" {
		msg = "unexpected answer from Garmin sign-in"
	}

	return nil, refusal.SignInf("sign-in failed: %s", msg)
}

// ResumeMFA finishes a sign-in that asked for a verification code.
func (c *Client) ResumeMFA(ctx context.Context, code string) error {
	c.authMu.Lock()
	defer c.authMu.Unlock()

	if err := c.StoreError(); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if strings.TrimSpace(code) == "" {
		return refusal.Invalidf("verification code is required; use cloud mfa CODE")
	}

	p, err := c.loadPending()
	if err != nil {
		return err
	}

	body, _ := json.Marshal(map[string]any{"mfaMethod": p.state.Method, "mfaVerificationCode": strings.TrimSpace(code), "rememberMyBrowser": false, "reconsentList": []any{}, "mfaSetup": false})

	var r ssoResponse
	if err := c.ssoJSON(ctx, p.http, "/mobile/api/mfa/verifyCode?"+p.state.Params.Encode(), ssoURL+"/mobile/sso/en/sign-in", body, &r); err != nil {
		return errors.Join(err, c.savePending(p))
	}

	if r.ResponseStatus.Type != "SUCCESSFUL" || r.ServiceTicketID == "" {
		msg := r.ResponseStatus.Message
		if msg == "" {
			msg = r.ResponseStatus.Type
		}

		return errors.Join(refusal.SignInf("verification failed: %s", msg), c.savePending(p))
	}

	if err := c.complete(ctx, p.http, p.state.Email, r.ServiceTicketID); err != nil {
		return errors.Join(fmt.Errorf("verification accepted but sign-in could not finish; start cloud login again: %w", err), c.clearPending())
	}

	return c.clearPending()
}

func (c *Client) ssoJSON(ctx context.Context, hc *http.Client, path, referer string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ssoURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}

	ssoHeaders(req, "same-origin")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", referer)

	st, b, _, err := send(hc, req)
	if err != nil {
		return fmt.Errorf("sso: %w", err)
	}

	if st == http.StatusTooManyRequests {
		return errors.New("sign-in rate limited by Garmin for this computer; wait a few minutes and try again")
	}

	// A failure of the service is no refusal of the sign-in, whatever its body is.
	if err := json.Unmarshal(b, out); err != nil || st >= http.StatusInternalServerError {
		return fmt.Errorf("sso: unexpected answer (HTTP %d)", st)
	}

	return nil
}

func (c *Client) complete(ctx context.Context, hc *http.Client, email, ticket string) error {
	if ticket == "" {
		return errors.New("sign-in returned no service ticket; start cloud login again")
	}

	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, ssoURL+"/portal/sso/embed", nil); err == nil {
		ssoHeaders(req, "same-origin")
		req.Header.Set("Referer", ssoURL+"/mobile/sso/en/sign-in")

		_, _, _, _ = send(hc, req) // the answer is not used; only the cookies matter
	}

	o1, err := c.preauthorized(ctx, ticket)
	if err != nil {
		return err
	}

	o2, err := c.exchange(ctx, o1, true)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	return c.saveSession(Session{Email: email, OAuth1: o1, OAuth2: o2})
}

func (c *Client) loadConsumer(ctx context.Context) (*consumer, error) {
	c.mu.Lock()
	k := c.consumer
	c.mu.Unlock()

	if k != nil {
		return k, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, consumerURL, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", "garminctl")

	_, b, _, err := send(c.HTTP, req)
	if err != nil {
		return nil, fmt.Errorf("oauth consumer: %w", err)
	}

	var k2 consumer
	if err := json.Unmarshal(b, &k2); err != nil || k2.Key == "" {
		return nil, errors.New("oauth consumer: unexpected answer")
	}

	c.mu.Lock()
	c.consumer = &k2
	c.mu.Unlock()

	return &k2, nil
}

func (c *Client) preauthorized(ctx context.Context, ticket string) (*OAuth1Token, error) {
	k, err := c.loadConsumer(ctx)
	if err != nil {
		return nil, err
	}

	q := url.Values{"ticket": {ticket}, "login-url": {serviceURL}, "accepts-mfa-tokens": {"true"}}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/oauth-service/oauth/preauthorized?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", oauthUA)
	signOAuth1(req, nil, k.Key, k.Secret, "", "")

	st, b, _, err := send(c.HTTP, req)
	if err != nil {
		return nil, fmt.Errorf("oauth1: %w", err)
	}

	if st != http.StatusOK {
		return nil, fmt.Errorf("oauth1 token request answered HTTP %d", st)
	}

	vals, err := url.ParseQuery(string(b))
	if err != nil || vals.Get("oauth_token") == "" {
		return nil, errors.New("oauth1: unexpected answer")
	}

	return &OAuth1Token{Token: vals.Get("oauth_token"), Secret: vals.Get("oauth_token_secret"), MFAToken: vals.Get("mfa_token"), MFAExpiration: vals.Get("mfa_expiration_timestamp")}, nil
}

func (c *Client) exchange(ctx context.Context, o1 *OAuth1Token, login bool) (*OAuth2Token, error) {
	k, err := c.loadConsumer(ctx)
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	if login {
		form.Set("audience", "GARMIN_CONNECT_MOBILE_ANDROID_DI")
	}

	if o1.MFAToken != "" {
		form.Set("mfa_token", o1.MFAToken)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/oauth-service/oauth/exchange/user/2.0", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", oauthUA)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	signOAuth1(req, form, k.Key, k.Secret, o1.Token, o1.Secret)

	st, b, _, err := send(c.HTTP, req)
	if err != nil {
		return nil, fmt.Errorf("oauth2: %w", err)
	}

	if st != http.StatusOK {
		return nil, fmt.Errorf("oauth2 exchange: %w", &HTTPError{Status: st, Body: string(b), URL: req.URL.Path})
	}

	var t OAuth2Token
	if err := json.Unmarshal(b, &t); err != nil || t.AccessToken == "" {
		return nil, errors.New("oauth2: unexpected answer")
	}

	now := time.Now().Unix()
	t.ExpiresAt = now + t.ExpiresIn
	t.RefreshExpiresAt = now + t.RefreshExpiresIn

	return &t, nil
}

// tokens returns the current session tokens.
func (c *Client) tokens() (*OAuth1Token, *OAuth2Token) {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.sess.OAuth1, c.sess.OAuth2
}

// bearer returns a valid access token, refreshing it when needed.
func (c *Client) bearer(ctx context.Context) (string, error) {
	if err := c.StoreError(); err != nil {
		return "", err
	}

	o1, o2 := c.tokens()
	if o1 == nil || o1.Token == "" {
		return "", ErrNotLoggedIn
	}

	if !o2.expired() {
		return o2.TokenType + " " + o2.AccessToken, nil
	}

	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	// Another caller may have refreshed or lost the session while this one
	// waited, and another process may have done so at any time.
	c.mu.Lock()
	err := c.reload()
	o1, o2 = c.sess.OAuth1, c.sess.OAuth2
	c.mu.Unlock()

	if err != nil {
		return "", err
	}

	if o1 == nil || o1.Token == "" {
		return "", ErrNotLoggedIn
	}

	if !o2.expired() {
		return o2.TokenType + " " + o2.AccessToken, nil
	}

	return c.refresh(ctx, o1)
}

// refresh exchanges the token of a sign-in for a new bearer and saves it. A sign-in that
// Garmin refuses is removed.
func (c *Client) refresh(ctx context.Context, o1 *OAuth1Token) (string, error) {
	n2, err := c.exchange(ctx, o1, false)

	// Only Garmin's 401 to the exchange means the saved token is no longer
	// valid. A network error or a 403 from a firewall in front of Garmin is
	// temporary and must not delete the session.
	answer, ok := errors.AsType[*HTTPError](err)
	rejected := ok && answer.Status == http.StatusUnauthorized

	if err != nil && !rejected {
		return "", err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// Garmin's answer is about the sign-in of o1, and the file may hold another one or
	// none by now.
	if err := c.reload(); err != nil {
		return "", err
	}

	if c.sess.OAuth1 == nil || c.sess.OAuth1.Token != o1.Token {
		return "", fmt.Errorf("%w: the account changed during token refresh; retry the request", ErrNotLoggedIn)
	}

	if rejected {
		return "", errors.Join(fmt.Errorf("%w: the saved session was rejected, sign in again", ErrNotLoggedIn), c.removeSession())
	}

	next := c.sess
	next.OAuth2 = n2

	if err := c.saveSession(next); err != nil {
		return "", err
	}

	return n2.TokenType + " " + n2.AccessToken, nil
}
