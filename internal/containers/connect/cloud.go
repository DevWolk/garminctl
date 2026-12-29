package connect

import (
	"context"
	"errors"
	"sync"

	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// OpenAccount returns the one account client of the process. The first call reads
// the saved sign-in, so what never calls it leaves the account file alone.
type OpenAccount func() *gc.Client

// Cloud joins the account with one leased watch session, or with the connection
// of a job, which leases the watch for one group of files at a time. The actions
// and tasks work through it. See docs/formats.md for the endpoints.
type Cloud struct {
	session     *watchsession.Session
	gc          *gc.Client
	cacheDir    string
	watch       *watchsession.Manager
	epoch       watchsession.ConnectionEpoch
	invalidated func(*watchsession.Session, uint64)
	claims      *MessageClaims

	mu      sync.Mutex
	profile *CloudProfile
}

// Config supplies caller-owned invalidation, an optional cache directory and
// the runtime's message claims shared by every Cloud of one watch owner.
type Config struct {
	Invalidated func(*watchsession.Session, uint64)
	CacheDir    string
	Claims      *MessageClaims
}

// CloudFor returns the Connect access of a leased watch session. A nil session
// supports account-only reads.
type CloudFor func(*watchsession.Session) *Cloud

// JobFor returns the Connect access of a job on one watch connection.
type JobFor func(watchsession.ConnectionEpoch) *Cloud

// NewCloud borrows an already leased Session; nil supports account-only reads.
func NewCloud(session *watchsession.Session, client *gc.Client, configs ...Config) *Cloud {
	c := &Cloud{session: session, gc: client, cacheDir: paths.Cache()}
	if len(configs) > 0 {
		c.invalidated = configs[0].Invalidated
		c.claims = configs[0].Claims

		if configs[0].CacheDir != "" {
			c.cacheDir = configs[0].CacheDir
		}
	}

	return c
}

// CacheDirectory reports the existing caller-scoped history/upload cache path.
func (c *Cloud) CacheDirectory() string { return c.cacheDir }

// DeviceXML supplies scoped watch metadata to feature consumers.
func (c *Cloud) DeviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return c.deviceXML(ctx)
}

// PullQueued delivers what Connect has queued under one message type; other
// features use it for what they just asked Connect to send.
func (c *Cloud) PullQueued(ctx context.Context, messageType string) ([]PulledFile, error) {
	pulled, _, err := PullTask{}.Queued(ctx, c, messageType)

	return pulled, err
}

// DisplayName supplies identity without incidental watch registration.
func (c *Cloud) DisplayName(ctx context.Context) (string, error) {
	st := c.identity(ctx)
	if !st.LoggedIn {
		return "", errors.New("not signed in to Garmin Connect")
	}

	if st.Profile == nil || st.Profile.DisplayName == "" {
		return "", errors.New("the Garmin Connect profile has no display name")
	}

	return st.Profile.DisplayName, nil
}

// Client exposes the session for login handling.
func (c *Cloud) Client() *gc.Client { return c.gc }

// CloudProfile preserves the public account profile type.
type CloudProfile = gc.CloudProfile

// identity reads the account and its profile without asking about the watch.
func (c *Cloud) identity(ctx context.Context) *CloudStatus {
	st := &CloudStatus{LoggedIn: c.gc.LoggedIn(), Email: c.gc.Email()}
	if err := c.gc.StoreError(); err != nil {
		st.Error = err.Error()
		return st
	}

	if !st.LoggedIn {
		return st
	}

	p, err := c.cachedProfile(ctx)
	if err != nil {
		st.Error = err.Error()
		if errors.Is(err, gc.ErrNotLoggedIn) {
			st.LoggedIn = false
		}

		return st
	}

	st.Profile = p

	return st
}

// cachedProfile returns the signed-in user's profile, fetching it once.
func (c *Cloud) cachedProfile(ctx context.Context) (*CloudProfile, error) {
	c.mu.Lock()
	p := c.profile
	c.mu.Unlock()

	if p != nil {
		return p, nil
	}

	sp, err := c.gc.SocialProfile(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.profile = sp
	c.mu.Unlock()

	return sp, nil
}

func (c *Cloud) deviceID(ctx context.Context) (uint64, error) {
	dx, err := c.deviceXML(ctx)
	if err != nil {
		return 0, err
	}

	return dx.UnitID, nil
}
