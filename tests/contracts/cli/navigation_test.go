package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const navigationCourse = "course"

func TestNavigationCLIContracts(t *testing.T) { //nolint:paralleltest // isolates account/cache paths
	gpxFile := filepath.Join(t.TempDir(), "Park loop.gpx")
	if err := os.WriteFile(gpxFile, []byte(testdump.NavigationGPX), 0o600); err != nil {
		t.Fatal(err)
	}

	waiting := "Garmin/NewFiles/" + testdump.NavigationWaiting

	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name string
		args []string
		json bool
		code int
		hash string

		noCourses bool
	}{
		{name: "list on a watch without courses", args: []string{"ls"}, noCourses: true, hash: "f3b0473877b7a648f13a4f744f80e2e0f7241673e391c155cf3777d9ac9bed9e"},
		{name: "course on a watch without courses", args: []string{navigationCourse, gpxFile}, noCourses: true, code: 1, hash: "e3cda8b84d6da7b7cf36770e921f3068ef2d98036664506cb739960fab875336"},
		{name: "list text", args: []string{"ls"}, hash: "93c66184a17f97bd38f7134449f832299fe75bef43e0976c3651ab77df32ba53"},
		{name: "list JSON", args: []string{"ls"}, json: true, hash: "a3fa41f3b87d4027a01823a9af285ef93260295d9c8507289d5e6989286c2dee"},
		{name: "send", args: []string{"send", gpxFile}, hash: "dd93569f7bf5c9442ee4fe488afb22bcbc54b6b8d4cda4074ecda6b4ebde8697"},
		{name: "places", args: []string{"places", gpxFile}, hash: "0000000000000000000000000000000000000000000000000000000000000014"},
		{name: "course", args: []string{navigationCourse, gpxFile}, hash: "cb4a7eb99a2ce535b12e8241ceaaeb23ddf13e60a9aa929ebff9a0229455b07c"},
		{name: "course JSON", args: []string{navigationCourse, gpxFile}, json: true, hash: "4ba9f797bd8d0f889efb53260cf3e9f3c0437677444969de60fc6764a7100c86"},
		{name: "remove changed", args: []string{"rm", waiting, "1"}, code: 1, hash: "bba9fbf11aeb173a69b96d9d90b370681c73c1ab3242639635384300614e7a24"},
		{name: "remove", args: []string{"rm", waiting, strconv.Itoa(len(testdump.NavigationGPX))}, hash: "e1d7a2c38ce8303e3ecfff80bb6f100e6637e49f939303c27f85b02779d99e78"},
		{name: "bad size", args: []string{"rm", waiting, "many"}, code: 2, hash: "02793d6baa8cf59b0b1d25453f90dc2ae6a73c08bc46cac302147fd44bca3c95"},
		{name: "unknown", args: []string{"push"}, code: 2, hash: "7cea3490b1e43fecf00326108b70382e1ba97882822b40f4b59f31b58a459b8a"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.HealthEnvironment(t)

			root := testdump.NavigationRoot(t)
			if !test.noCourses {
				testdump.NavigationCourseInput(t, root)
			}

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(append(argv, "gpx"), test.args...)

			var output, diagnostics bytes.Buffer

			err := run(argv, &output, &diagnostics)
			if exitCode(err) != test.code || diagnostics.Len() != 0 {
				t.Fatalf("code=%d error=%v diagnostics=%s", exitCode(err), err, &diagnostics)
			}

			data := output.Bytes()
			if err != nil {
				data = append(data, []byte("error: "+err.Error())...)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}
