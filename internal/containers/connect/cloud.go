package connect

import (
	"context"
	"errors"
	"sync"

	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// OpenAccount returns the one account client of the process. The first call reads
// the saved sign-in, so what never calls it leaves the account file alone.
type OpenAccount func() *gc.Client

// Cloud joins the account with the watch, which it borrows for one step at a time:
// nobody waits for the watch while Garmin answers. The actions and tasks work
// through it. See docs/formats.md for the endpoints.
type Cloud struct {
	gc         *gc.Client
	watch      *watchsession.Manager
	epoch      watchsession.ConnectionEpoch
	cacheDir   string
	deliveries *Deliveries

	mu      sync.Mutex
	profile *CloudProfile
}

// Config supplies the cache directory and the runtime's deliveries, which every
// Cloud of one watch owner shares.
type Config struct {
	CacheDir   string
	Deliveries *Deliveries
}

// CloudFor returns the Connect access of work on one watch connection. Zero is for
// work that needs no watch or a single step of it.
type CloudFor func(watchsession.ConnectionEpoch) *Cloud

// NewCloud binds the account to a connection of the watch.
func NewCloud(watch *watchsession.Manager, epoch watchsession.ConnectionEpoch, client *gc.Client, config Config) *Cloud {
	return &Cloud{gc: client, watch: watch, epoch: epoch, cacheDir: config.CacheDir, deliveries: config.Deliveries}
}

// CacheDirectory reports the existing caller-scoped history/upload cache path.
func (c *Cloud) CacheDirectory() string { return c.cacheDir }

// DeviceXML supplies scoped watch metadata to feature consumers.
func (c *Cloud) DeviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return c.deviceXML(ctx)
}

// Deliver is PullTask.Deliver for what another feature asks Connect to queue.
func (c *Cloud) Deliver(ctx context.Context, messageType string, request func() error) (pulled []PulledFile, queued bool, err error) {
	return PullTask{}.Deliver(ctx, c, messageType, request)
}

// DisplayName is the name that Garmin Connect addresses the account by.
func (c *Cloud) DisplayName(ctx context.Context) (string, error) {
	profile, err := c.cachedProfile(ctx)
	if err != nil {
		return "", err
	}

	if profile.DisplayName == "" {
		return "", errors.New("the Garmin Connect profile has no display name")
	}

	return profile.DisplayName, nil
}

// Client is the account the cloud works with; health is read through it.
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
	st.Email = c.gc.Email() // the request may have found another sign-in, or none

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
