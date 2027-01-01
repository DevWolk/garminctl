package deviceinfo

import (
	"encoding/json"
	"os"
	"testing"
)

func FuzzParseDeviceXML(f *testing.F) {
	data, err := os.ReadFile("../testdump/testdata/GarminDevice.xml")
	if err != nil {
		f.Fatal(err)
	}

	f.Add(data)

	f.Fuzz(func(t *testing.T, data []byte) {
		dx, err := ParseDeviceXML(data)
		if err != nil {
			return
		}

		if _, err := json.Marshal(dx); err != nil {
			t.Fatalf("the description cannot be shown: %v", err)
		}
	})
}
