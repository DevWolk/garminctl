package activities

import (
	"slices"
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
	sportRacket    = "racket"
	sportDiving    = "diving"
	subStrength    = "strengthTraining"
)

// watchSport is a sport as the watch records it. sub is empty when the sport
// has no sub-sport.
type watchSport struct{ sport, sub string }

// connectSports are the Garmin Connect activity types whose name is not the FIT
// sport the watch records, without the endings connectSport drops. Garmin
// publishes no such table: the gym pairs were read off activities that both sides
// hold, the others join a type with the sport or sub-sport of the same meaning,
// under the sport that the notes of the FIT SDK give for the sub-sport.
var connectSports = map[string]watchSport{
	"indoor_running":              {sportRunning, "indoorRunning"},
	"obstacle_run":                {sportRunning, "obstacle"},
	"street_running":              {sportRunning, "street"},
	"track_running":               {sportRunning, "track"},
	"trail_running":               {sportRunning, "trail"},
	"treadmill_running":           {sportRunning, "treadmill"},
	"ultra_run":                   {sportRunning, "ultra"},
	"virtual_run":                 {sportRunning, "virtualActivity"},
	"casual_walking":              {sportWalking, "casualWalking"},
	"speed_walking":               {sportWalking, "speedWalking"},
	"rucking":                     {sportHiking, "rucking"},
	"bmx":                         {sportCycling, "bmx"},
	"cyclocross":                  {sportCycling, "cyclocross"},
	"downhill_biking":             {sportCycling, "downhill"},
	"e_bike_mountain":             {sportCycling, "eBikeMountain"},
	"e_enduro_mtb":                {sportCycling, "eBikeEnduro"},
	"enduro_mtb":                  {sportCycling, "enduro"},
	"gravel_cycling":              {sportCycling, "gravelCycling"},
	"hand_cycling":                {sportCycling, "handCycling"},
	"indoor_cycling":              {sportCycling, "indoorCycling"},
	"indoor_hand_cycling":         {sportCycling, "indoorHandCycling"},
	"mountain_biking":             {sportCycling, "mountain"},
	"recumbent_cycling":           {sportCycling, "recumbent"},
	"road_biking":                 {sportCycling, "road"},
	"track_cycling":               {sportCycling, "trackCycling"},
	"virtual_ride":                {sportCycling, "virtualActivity"},
	"e_bike_fitness":              {"eBiking", "eBikeFitness"},
	"lap_swimming":                {sportSwimming, "lapSwimming"},
	"open_water_swimming":         {sportSwimming, "openWater"},
	"breathwork":                  {sportTraining, "breathing"},
	"indoor_cardio":               {sportTraining, "cardioTraining"},
	"strength_training":           {sportTraining, subStrength},
	"yoga":                        {sportTraining, "yoga"},
	"cross_country_indoor_skiing": {sportEquipment, "indoorSkiing"},
	"elliptical":                  {sportEquipment, "elliptical"},
	"indoor_rowing":               {sportEquipment, "indoorRowing"},
	"pilates":                     {sportEquipment, "pilates"},
	"stair_climbing":              {sportEquipment, "stairClimbing"},
	"bouldering":                  {"rockClimbing", "bouldering"},
	"indoor_climbing":             {"rockClimbing", "indoorClimbing"},
	"badminton":                   {sportRacket, "badminton"},
	"paddelball":                  {sportRacket, "padel"},
	"pickleball":                  {sportRacket, "pickleball"},
	"platform_tennis":             {sportRacket, "platform"},
	"racket_sports":               {sport: sportRacket},
	"racquetball":                 {sportRacket, "racquetball"},
	"squash":                      {sportRacket, "squash"},
	"table_tennis":                {sportRacket, "tableTennis"},
	"field_hockey":                {"hockey", "field"},
	"ice_hockey":                  {"hockey", "ice"},
	"team_sports":                 {sport: "teamSport"},
	"backcountry_skiing":          {"alpineSkiing", "backcountry"},
	"resort_skiing":               {"alpineSkiing", "resort"},
	"backcountry_snowboarding":    {"snowboarding", "backcountry"},
	"resort_snowboarding":         {"snowboarding", "resort"},
	"skate_skiing":                {"crossCountrySkiing", "skateSkiing"},
	"skating":                     {sport: "iceSkating"},
	"snow_shoe":                   {sport: "snowshoeing"},
	"winter_sports":               {sport: "winterSport"},
	"apnea_diving":                {sportDiving, "apneaDiving"},
	"apnea_hunting":               {sportDiving, "apneaHunting"},
	"ccr_diving":                  {sportDiving, "ccrDiving"},
	"gauge_diving":                {sportDiving, "gaugeDiving"},
	"multi_gas_diving":            {sportDiving, "multiGasDiving"},
	"single_gas_diving":           {sportDiving, "singleGasDiving"},
	"kiteboarding":                {sport: "kitesurfing"},
	"offshore_grinding":           {sport: "grinding"},
	"onshore_grinding":            {"grinding", "indoorGrinding"},
	"water_sports":                {sport: "waterSport"},
	"waterskiing":                 {sport: "waterSkiing"},
	"whitewater_rafting":          {"rafting", "whitewater"},
	"rc_drone":                    {"flying", "rcDrone"},
	"wingsuit_flying":             {"flying", "wingsuit"},
	"atv":                         {"motorcycling", "atv"},
	"motocross":                   {"motorcycling", "motocross"},
	"auto_racing":                 {sport: "motorSports"},
	"driving_general":             {sport: "driving"},
	"e_sport":                     {"videoGaming", "esport"},
	"multi_sport":                 {sport: "multisport"},
	"other":                       {sport: "generic"},
	"para_sports":                 {sport: "paraSport"},
	"bikeToRunTransition":         {"transition", "bikeToRunTransition"},
	"runToBikeTransition":         {"transition", "runToBikeTransition"},
	"swimToBikeTransition":        {"transition", "swimToBikeTransition"},
}

// connectSport returns the sport the watch records for a Connect activity type,
// so that a history has one name for a sport. Connect ends the keys of reworked
// types in _v2 and those of winter sports in _ws.
func connectSport(typeKey string) watchSport {
	plain := strings.TrimSuffix(strings.TrimSuffix(typeKey, "_v2"), "_ws")
	if s, ok := connectSports[plain]; ok {
		return s
	}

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

// isStrength reports whether an activity is strength training.
func isStrength(a ActivitySummary) bool { return a.SubSport == subStrength }

// vagueSubSports do not say which sport they belong to: the FIT SDK lists some
// under two sports, and nobody reads ice as hockey.
var vagueSubSports = []string{"backcountry", "field", "ice", "platform", "resort", "virtualActivity", "whitewater"}

// SportName is the sub-sport when it says more than the sport (yoga, not
// training), else the sport.
func SportName(a ActivitySummary) string {
	if a.SubSport != "" && !slices.Contains(vagueSubSports, a.SubSport) {
		return a.SubSport
	}

	return a.Sport
}
