package navigation

import (
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// A course and places that are accepted give files that can be read.
func FuzzGPX(f *testing.F) {
	f.Add([]byte(testdump.NavigationGPX))
	f.Add([]byte(`<gpx><wpt lat="90" lon="180"><name>a</name><ele>3</ele></wpt><rte><name>r</name><rtept lat="1" lon="180"/><rtept lat="1.001" lon="-180"><name>b</name></rtept></rte></gpx>`))

	now := time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

	f.Fuzz(func(t *testing.T, data []byte) {
		if c, err := parseCourse(t.Context(), data, "fallback"); err == nil {
			readable(t, "course")(c.fit(now, 1))
		}

		if places, err := parsePlaces(data); err == nil {
			for i := range places {
				places[i].Name = fit.CutString(places[i].Name, maxPlaceName) // as the action does
			}

			readable(t, "places")(placesFile(places, now, 1, 2))
		}
	})
}

func readable(t *testing.T, what string) func([]byte, error) {
	t.Helper()

	return func(data []byte, err error) {
		t.Helper()

		if err != nil {
			t.Fatalf("the %s was accepted and not written: %v", what, err)
		}

		if _, err := fit.Decode(data); err != nil {
			t.Fatalf("the file with the %s cannot be read: %v", what, err)
		}
	}
}
