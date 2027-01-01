package deviceinfo

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// Files go to the folders that this description names.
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

		for _, kind := range dx.DataTypes {
			folder, ok := dx.InputFolder(kind.Name, "fit")
			if folders := dx.Folders(kind.Name); ok && folder != "" && !slices.ContainsFunc(folders, func(f string) bool { return strings.EqualFold(f, folder) }) {
				t.Fatalf("%q takes files in %q, which is not among %q", kind.Name, folder, folders)
			}
		}
	})
}
