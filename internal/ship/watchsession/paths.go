package watchsession

import (
	"path"
	"regexp"
	"strings"
	"uuid"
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

// QueuePath is a free place for a FIT file that the watch takes in after the unplug. Garmin's
// own programs name these files by UUID, too.
func QueuePath() string { return PathNewFiles + "/" + uuid.New().String() + ".FIT" }

var queuedName = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\.FIT$`)

// NamedLikeQueued reports whether name looks like one that QueuePath, Garmin's programs or the
// sync give. A file that garminctl names after what the user sent ends in ".fit".
func NamedLikeQueued(name string) bool { return queuedName.MatchString(name) }

// protectedPaths are files the watch maintains itself. Writing them could
// leave the watch with settings, identity or an app list it cannot read.
var protectedPaths = []string{PathSettings, PathDeviceXML, PathDeviceFIT, PathAppsConfig}

// protected reports whether p names a file the watch maintains itself,
// ignoring case, leading slashes and backslash separators.
func protected(p string) bool {
	p = strings.TrimLeft(strings.ReplaceAll(p, `\`, "/"), "/")
	p = path.Clean(p)

	for _, protected := range protectedPaths {
		if strings.EqualFold(p, protected) {
			return true
		}
	}

	return false
}
