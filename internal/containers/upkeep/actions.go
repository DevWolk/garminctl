package upkeep

import "time"

// CacheDir is the folder on the computer that takes copies of removed dumps.
type CacheDir func() string

// Actions are the operations of the upkeep feature, ready to call.
type Actions struct {
	Crashes   CrashesAction
	Storage   StorageAction
	FreeSpace FreeSpaceAction

	SatelliteStatus SatelliteStatusAction
	SatelliteUpdate SatelliteUpdateAction
}

// New builds the actions over the satellite data service in satellite.
func New(satellite SatelliteConfig, cache CacheDir) Actions {
	return Actions{
		Crashes:   CrashesAction{},
		Storage:   StorageAction{},
		FreeSpace: FreeSpaceAction{cache: cache, now: time.Now},

		SatelliteStatus: SatelliteStatusAction{satellite},
		SatelliteUpdate: SatelliteUpdateAction{satellite},
	}
}
