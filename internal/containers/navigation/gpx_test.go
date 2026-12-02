package navigation

import (
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestValidateGPXCounts(t *testing.T) {
	t.Parallel()

	sum, err := ValidateGPX([]byte(testdump.NavigationGPX))
	if err != nil {
		t.Fatal(err)
	}

	if *sum != (GPXSummary{Tracks: 1, Waypoints: 1, Points: 3}) {
		t.Fatalf("summary = %+v", sum)
	}

	route := `<gpx><rte><rtept lat="1" lon="2"/><rtept lat="-89.9" lon="179.9"/></rte></gpx>`
	if sum, err := ValidateGPX([]byte(route)); err != nil || sum.Routes != 1 || sum.Points != 2 {
		t.Fatalf("route = %+v, %v", sum, err)
	}
}

func TestValidateGPXRefuses(t *testing.T) {
	t.Parallel()

	for name, doc := range map[string]string{
		"empty":           ``,
		"doctype":         `<!DOCTYPE gpx [<!ENTITY x "y">]><gpx><wpt lat="1" lon="2"/></gpx>`,
		"other root":      `<kml><wpt lat="1" lon="2"/></kml>`,
		"nothing":         `<gpx><metadata/></gpx>`,
		"one-point track": `<gpx><trk><trkseg><trkpt lat="1" lon="2"/></trkseg></trk></gpx>`,
		"one-point route": `<gpx><rte><rtept lat="1" lon="2"/></rte></gpx>`,
		"latitude":        `<gpx><wpt lat="91" lon="2"/></gpx>`,
		"longitude":       `<gpx><trk><trkseg><trkpt lat="1" lon="-181"/><trkpt lat="1" lon="2"/></trkseg></trk></gpx>`,
		"not a number":    `<gpx><wpt lat="north" lon="2"/></gpx>`,
		"no position":     `<gpx><wpt><name>x</name></wpt></gpx>`,
		"truncated":       `<gpx><wpt lat="1" lon="2"/>`,
	} {
		if _, err := ValidateGPX([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	big := []byte("<gpx>" + strings.Repeat(" ", MaxGPXBytes) + "</gpx>")
	if _, err := ValidateGPX(big); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("oversized file: %v", err)
	}
}

func TestSafeName(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"Morning loop.gpx":       "Morning_loop.gpx",
		`C:\routes\park(1).GPX`:  "park(1).gpx",
		"../../etc/passwd":       "passwd.gpx",
		"Прогулка.gpx":           "route.gpx",
		".hidden.gpx":            "hidden.gpx",
		strings.Repeat("a", 100): strings.Repeat("a", 60) + ".gpx",
	} {
		if got := SafeName(in, "gpx"); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}
