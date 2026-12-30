package health

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// FIT sport and sub-sport names, as the watch writes them into activity files.
const (
	sportRunning   = "running"
	sportWalking   = "walking"
	sportCycling   = "cycling"
	sportHiking    = "hiking"
	sportSwimming  = "swimming"
	sportTraining  = "training"
	sportEquipment = "fitnessEquipment"
	subStrength    = "strengthTraining"
)

// watchSport is a sport as the watch records it. sub is empty when the sport
// has no sub-sport.
type watchSport struct{ sport, sub string }

// connectSports are the Garmin Connect activity types that the watch records as
// a sport with a sub-sport. Garmin publishes no such table: the gym pairs were
// read off activities that both sides hold, the others join a type with the
// sub-sport of the same meaning. A type that is not here keeps its own name.
var connectSports = map[string]watchSport{
	"indoor_running":      {sportRunning, "indoorRunning"},
	"obstacle_run":        {sportRunning, "obstacle"},
	"street_running":      {sportRunning, "street"},
	"track_running":       {sportRunning, "track"},
	"trail_running":       {sportRunning, "trail"},
	"treadmill_running":   {sportRunning, "treadmill"},
	"ultra_run":           {sportRunning, "ultra"},
	"virtual_run":         {sportRunning, "virtualActivity"},
	"casual_walking":      {sportWalking, "casualWalking"},
	"speed_walking":       {sportWalking, "speedWalking"},
	"rucking":             {sportHiking, "rucking"},
	"bmx":                 {sportCycling, "bmx"},
	"cyclocross":          {sportCycling, "cyclocross"},
	"downhill_biking":     {sportCycling, "downhill"},
	"gravel_cycling":      {sportCycling, "gravelCycling"},
	"indoor_cycling":      {sportCycling, "indoorCycling"},
	"mountain_biking":     {sportCycling, "mountain"},
	"recumbent_cycling":   {sportCycling, "recumbent"},
	"road_biking":         {sportCycling, "road"},
	"track_cycling":       {sportCycling, "trackCycling"},
	"virtual_ride":        {sportCycling, "virtualActivity"},
	"lap_swimming":        {sportSwimming, "lapSwimming"},
	"open_water_swimming": {sportSwimming, "openWater"},
	"indoor_cardio":       {sportTraining, "cardioTraining"},
	"strength_training":   {sportTraining, subStrength},
	"yoga":                {sportTraining, "yoga"},
	"elliptical":          {sportEquipment, "elliptical"},
	"indoor_rowing":       {sportEquipment, "indoorRowing"},
	"pilates":             {sportEquipment, "pilates"},
	"stair_climbing":      {sportEquipment, "stairClimbing"},
}

// connectSport returns the sport the watch records for a Connect activity type,
// so that a history has one name for a sport. Connect ends the keys of reworked
// types in _v2 and those of winter sports in _ws.
func connectSport(typeKey string) watchSport {
	if s, ok := connectSports[typeKey]; ok {
		return s
	}

	plain := strings.TrimSuffix(strings.TrimSuffix(typeKey, "_v2"), "_ws")
	words := strings.Split(plain, "_")

	for i, word := range words[1:] {
		first, size := utf8.DecodeRuneInString(word)
		words[i+1] = string(unicode.ToUpper(first)) + word[size:]
	}

	return watchSport{sport: strings.Join(words, "")}
}

// isSport reports whether an activity is of the sport a caller names: a sport
// or sub-sport of the watch, or a Garmin Connect activity type.
func (a ActivitySummary) isSport(name string) bool {
	if strings.EqualFold(a.Sport, name) || strings.EqualFold(a.SubSport, name) {
		return true
	}

	s := connectSport(strings.ToLower(name))

	return a.Sport == s.sport && (s.sub == "" || a.SubSport == s.sub)
}

// IsStrength reports whether an activity is strength training.
func IsStrength(a ActivitySummary) bool { return a.SubSport == subStrength }

// SportName is the sub-sport when it says more than the sport (yoga, not
// training), else the sport.
func SportName(a ActivitySummary) string {
	if a.SubSport != "" {
		return a.SubSport
	}

	return a.Sport
}
