package watchsession

import (
	"path"
	"strings"
)

// Paths on the watch.
const (
	PathSettings    = "GARMIN/Settings/Settings.fit"
	PathDeviceXML   = "GARMIN/GarminDevice.xml"
	PathDeviceFIT   = "GARMIN/Device.fit"
	PathAppsConfig  = "GARMIN/Apps/OUT.BIN"
	PathAppSettings = "GARMIN/Apps/SETTINGS"
	PathNewFiles    = "GARMIN/NewFiles"
	PathSports      = "GARMIN/Sports"
)

// protectedPaths are files the watch maintains itself. Writing them could
// leave the watch with settings, identity or an app list it cannot read.
var protectedPaths = []string{PathSettings, PathDeviceXML, PathDeviceFIT, PathAppsConfig}

// Protected reports whether p names a file the watch maintains itself,
// ignoring case, leading slashes and backslash separators.
func Protected(p string) bool {
	p = strings.TrimLeft(strings.ReplaceAll(p, `\`, "/"), "/")
	p = path.Clean(p)

	for _, protected := range protectedPaths {
		if strings.EqualFold(p, protected) {
			return true
		}
	}

	return false
}
