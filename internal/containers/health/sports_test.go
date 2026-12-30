package health

import (
	"maps"
	"slices"
	"testing"
	"time"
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
		"skating_ws":        {sport: "skating"},
		"":                  {},
	} {
		if got := connectSport(typeKey); got != want {
			t.Errorf("connectSport(%q) = %+v, want %+v", typeKey, got, want)
		}
	}
}

// One strength session is on the watch, another only in Garmin Connect.
func strengthOnBothSides() *ActivityHistory {
	start := time.Date(2026, 11, 3, 18, 0, 0, 0, time.UTC)
	onWatch := act("w.fit", sportTraining, start, 2400, 0, 110, 140, 0)
	onWatch.SubSport = subStrength

	h := &ActivityHistory{Activities: []HistoryEntry{{ActivitySummary: onWatch, Source: "watch"}}}
	h.MergeConnect([]ConnectActivity{{ID: 8, Type: gymKey, StartGMT: "2026-11-02 18:00:00", DurationSec: 2300}})

	return h
}

func TestVolumeCountsASportOfBothSourcesOnce(t *testing.T) {
	t.Parallel()

	got, err := Volume(strengthOnBothSides().Summaries(), PeriodMonth, time.Time{}, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}

	if names := slices.Sorted(maps.Keys(got[0].Sports)); !slices.Equal(names, []string{subStrength}) || got[0].Sports[subStrength].Count != 2 {
		t.Fatalf("sports = %+v", got[0].Sports)
	}
}

func TestFindSimilarCrossesSources(t *testing.T) {
	t.Parallel()

	h := strengthOnBothSides()

	got := FindSimilar(h.Activities[0].ActivitySummary, h.Summaries(), 5)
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

func TestConnectActivityKeepsItsAscent(t *testing.T) {
	t.Parallel()

	listed := listedActivity{Elevation: 42.6}
	if e := connectSummary(listed.short()); e.Ascent != 42 {
		t.Fatalf("ascent = %d m, want 42", e.Ascent)
	}
}
