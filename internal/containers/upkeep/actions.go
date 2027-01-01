package upkeep

import (
	"net/http"
	"path/filepath"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// CacheDir is the folder on this computer for copies of removed dumps and for
// satellite data.
type CacheDir string

// Actions are the operations of the upkeep feature, ready to call.
type Actions struct {
	Crashes   CrashesAction
	Storage   StorageAction
	FreeSpace FreeSpaceAction

	SatelliteStatus SatelliteStatusAction
	SatelliteUpdate SatelliteUpdateAction
}

// New builds the actions. transport reaches the satellite data service, nil is the
// network; it never carries the Connect account. The update of satellite data borrows the
// watch by itself and gives it back during a download.
func New(transport http.RoundTripper, cache CacheDir, watch *watchsession.Manager) Actions {
	satellite := satelliteService{
		client:   &http.Client{Timeout: 2 * time.Minute, Transport: transport},
		stateDir: filepath.Join(string(cache), "satellite"),
		now:      time.Now,
		turn:     make(chan struct{}, 1),
	}

	return Actions{
		Crashes:   CrashesAction{},
		Storage:   StorageAction{},
		FreeSpace: FreeSpaceAction{cache: cache, now: time.Now},

		SatelliteStatus: SatelliteStatusAction{satellite},
		SatelliteUpdate: SatelliteUpdateAction{service: satellite, watch: watch},
	}
}
