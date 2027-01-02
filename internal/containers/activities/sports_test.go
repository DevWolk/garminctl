package activities

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

func TestConnectSportUsesTheWatchsNames(t *testing.T) {
	t.Parallel()

	for typeKey, want := range map[string]watchSport{
		runningKey:          {sport: sportRunning},
		"walking":           {sport: sportWalking},
		"treadmill_running": {sport: sportRunning, sub: "treadmill"},
		"indoor_cardio":     {sport: sportTraining, sub: "cardioTraining"},
		gymKey:              {sport: sportTraining, sub: subStrength},
		"pilates":           {sport: "fitnessEquipment", sub: "pilates"},
		"jump_rope":         {sport: "jumpRope"},
		"tennis_v2":         {sport: "tennis"},
		"skating_ws":        {sport: "iceSkating"},
		"":                  {},
	} {
		if got := connectSport(typeKey); got != want {
			t.Errorf("connectSport(%q) = %+v, want %+v", typeKey, got, want)
		}
	}
}

// noWatchSport are the types that the watch has no sport for: events that are no
// sport, and types that FIT lacks or splits.
var noWatchSport = []string{
	"assistance", "backcountry_skiing_snowboarding_ws", "canicross", "fall_detected", "hunting_fishing", "incident_detected",
	"overland", "resort_skiing_snowboarding_ws", "safety", "skijoring", "softball", "steps", "stop_watch", "track_me",
	"ultimate_disc", "whitewater_rafting_kayaking", "wind_kite_surfing",
}

// testdata/connect_types.txt holds the keys of Garmin Connect's list of activity
// types, /activity-service/activity/activityTypes.
func TestEveryConnectTypeHasTheWatchsName(t *testing.T) {
	t.Parallel()

	list, err := os.ReadFile("testdata/connect_types.txt")
	if err != nil {
		t.Fatal(err)
	}

	var unmatched []string

	for typeKey := range strings.FieldsSeq(string(list)) {
		s := connectSport(typeKey)
		_, sport := fit.MustProfile().EnumValue("sport", s.sport)
		_, sub := fit.MustProfile().EnumValue("subSport", s.sub)

		if !sport || s.sub != "" && !sub {
			unmatched = append(unmatched, typeKey)
		}
	}

	if !slices.Equal(unmatched, noWatchSport) {
		t.Fatalf("types without a sport of the watch: %q\nwant %q", unmatched, noWatchSport)
	}
}

// One strength session is on the watch, another only in Garmin Connect.
func strengthOnBothSides() *ActivityHistory {
	start := time.Date(2026, 11, 3, 18, 0, 0, 0, time.UTC)
	onWatch := act("w.fit", sportTraining, start, 2400, 0, 110, 140, 0)
	onWatch.SubSport = subStrength

	h := &ActivityHistory{Activities: []HistoryEntry{{ActivitySummary: onWatch, Source: "watch"}}}
	h.mergeConnect([]ConnectActivity{{ID: 8, Type: gymKey, StartGMT: "2026-11-02 18:00:00", DurationSec: 2300}})

	return h
}

func TestVolumeCountsASportOfBothSourcesOnce(t *testing.T) {
	t.Parallel()

	got, err := volume(strengthOnBothSides().summaries(), PeriodMonth, time.Time{}, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}

	if names := slices.Sorted(maps.Keys(got[0].Sports)); !slices.Equal(names, []string{subStrength}) || got[0].Sports[subStrength].Count != 2 {
		t.Fatalf("sports = %+v", got[0].Sports)
	}
}

func TestVolumeKeepsSportsThatShareASubSportApart(t *testing.T) {
	t.Parallel()

	h := &ActivityHistory{}
	h.mergeConnect([]ConnectActivity{
		{ID: 1, Type: "virtual_run", StartGMT: "2026-11-02 18:00:00"},
		{ID: 2, Type: "virtual_ride", StartGMT: "2026-11-03 18:00:00"},
	})

	got, err := volume(h.summaries(), PeriodMonth, time.Time{}, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}

	if names := slices.Sorted(maps.Keys(got[0].Sports)); !slices.Equal(names, []string{sportCycling, sportRunning}) {
		t.Fatalf("sports = %+v", got[0].Sports)
	}
}

func TestFindSimilarCrossesSources(t *testing.T) {
	t.Parallel()

	h := strengthOnBothSides()

	got := findSimilar(h.Activities[0].ActivitySummary, h.summaries(), 5)
	if len(got) != 1 || got[0].File != "connect:8" {
		t.Fatalf("similar to the watch's session = %+v", got)
	}
}

func TestFilterTakesASportInEitherSpelling(t *testing.T) {
	t.Parallel()

	for sport, want := range map[string]int{
		gymKey: 2, subStrength: 2, "Strength_Training": 2, sportTraining: 2,
		"indoor_cardio": 0, sportRunning: 0,
	} {
		h := strengthOnBothSides()
		h.filter(sport, time.Time{}, time.Time{}, 0)

		if len(h.Activities) != want {
			t.Errorf("filter(%q) kept %d of 2 strength sessions, want %d", sport, len(h.Activities), want)
		}
	}
}

func TestConnectTypeCoversTheSubSportsOfItsSport(t *testing.T) {
	t.Parallel()

	indoor := ActivitySummary{Sport: "rockClimbing", SubSport: "indoorClimbing"}
	if !indoor.isSport("rock_climbing") || !indoor.isSport("indoor_climbing") || indoor.isSport("bouldering") {
		t.Fatal("a climb in the gym is rock climbing and indoor climbing, not bouldering")
	}
}

func TestConnectActivityKeepsItsAscent(t *testing.T) {
	t.Parallel()

	listed := listedActivity{Elevation: 42.6}
	if e := connectSummary(listed.summary()); e.AscentM != 42 {
		t.Fatalf("ascent = %d m, want 42", e.AscentM)
	}
}
