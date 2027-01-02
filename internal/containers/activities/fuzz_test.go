package activities

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// oneFile is a watch whose only content is the file somebody reads.
type oneFile struct {
	device.Device

	data []byte
}

func (d oneFile) Read(context.Context, string) ([]byte, error) { return d.data, nil }

// An activity that is read can be shown, and its export ends with a file or an error.
func FuzzActivity(f *testing.F) {
	f.Add(testdump.IndoorActivity(f))

	profile := fit.MustProfile()

	f.Fuzz(func(t *testing.T, data []byte) {
		reader := newActivityReader(profile, watchsession.New(oneFile{data: data}))

		detail, err := reader.activity(t.Context(), "a.fit", 100)
		if err != nil {
			return
		}

		if _, err := json.Marshal(detail); err != nil {
			t.Fatalf("the activity cannot be shown: %v", err)
		}

		for _, format := range []string{"gpx", "tcx", "csv"} {
			_, _ = exportActivity(detail, format)
		}
	})
}
