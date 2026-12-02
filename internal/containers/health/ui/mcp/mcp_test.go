package mcp

import (
	"testing"
	"time"
)

func TestDayRange(t *testing.T) {
	t.Parallel()

	from, to, err := dayRange("2026-11-01", "2026-11-03")
	if err != nil {
		t.Fatal(err)
	}

	if want := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local); !from.Equal(want) {
		t.Fatalf("from=%v want %v", from, want)
	}

	if want := time.Date(2026, 11, 4, 0, 0, 0, 0, time.Local); !to.Equal(want) {
		t.Fatalf("to=%v want %v", to, want)
	}

	if f, e, err := dayRange("", ""); err != nil || !f.IsZero() || !e.IsZero() {
		t.Fatalf("open range=%v %v %v", f, e, err)
	}

	for _, bad := range [][2]string{{"2026-11-03", "2026-11-01"}, {"11/01/2026", ""}, {"", "yesterday"}} {
		if _, _, err := dayRange(bad[0], bad[1]); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}
