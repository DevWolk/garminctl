package upkeep

import (
	"slices"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// The watch writes the crash log, and Garmin's service sends the satellite data.
func FuzzWatchFiles(f *testing.F) {
	f.Add([]byte(`[{"ms_since_epoch":1796115600000,"error_cause":"x","software_version":1705}]`))
	f.Add(testdump.UpkeepCPE(1))
	f.Add(testdump.UpkeepGPE(f, 5<<10))
	f.Add([]byte{0x2a, 0x12, 0xa0, 0x02}) // a download that broke off

	f.Fuzz(func(_ *testing.T, data []byte) {
		data = slices.Clip(data) // a read behind the end must not go unnoticed
		_, _ = parseErrLog(data)

		for _, source := range sources {
			_ = source.check(data)
		}
	})
}
