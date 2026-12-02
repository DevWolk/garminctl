package app

import (
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/paths"
)

// SatelliteConfig supplies Garmin's satellite data service, its plain client
// and the cache folder that keeps downloads and rate limits between runs.
func SatelliteConfig() upkeep.SatelliteConfig {
	return upkeep.SatelliteConfig{BaseURL: upkeep.DefaultSatelliteURL, Client: upkeep.SatelliteHTTPClient, StateDir: filepath.Join(paths.Cache(), "satellite")}
}
