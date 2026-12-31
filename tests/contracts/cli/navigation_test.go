package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	navigationCourse = "course"
	navigationPlaces = "places"
)

func TestNavigationCLIContracts(t *testing.T) { //nolint:paralleltest // isolates account/cache paths
	gpxFile := filepath.Join(t.TempDir(), "Park loop.gpx")
	if err := os.WriteFile(gpxFile, []byte(testdump.NavigationGPX), 0o600); err != nil {
		t.Fatal(err)
	}

	longName := filepath.Join(t.TempDir(), "long.gpx")
	if err := os.WriteFile(longName, []byte(`<gpx><wpt lat="1" lon="2"><name>Mountain hut in the north</name></wpt></gpx>`), 0o600); err != nil {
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
		then      []string // a second command, whose output is compared too
	}{
		{name: "list on a watch without courses", args: []string{"ls"}, noCourses: true, hash: "bf1594304b887a2f38f216d836baa4b59fb1b1df857ad7253eaa23314e74a2f8"},
		{name: "course on a watch without courses", args: []string{navigationCourse, gpxFile}, noCourses: true, code: 1, hash: "1ac947d3be5833d2bbe91f5c3b9517cc8c4792f443d4c79a29c83a587852db33"},
		{name: "list text", args: []string{"ls"}, hash: "93c66184a17f97bd38f7134449f832299fe75bef43e0976c3651ab77df32ba53"},
		{name: "list JSON", args: []string{"ls"}, json: true, hash: "a3fa41f3b87d4027a01823a9af285ef93260295d9c8507289d5e6989286c2dee"},
		{name: "send", args: []string{"send", gpxFile}, hash: "dd93569f7bf5c9442ee4fe488afb22bcbc54b6b8d4cda4074ecda6b4ebde8697"},
		{name: navigationPlaces, args: []string{navigationPlaces, gpxFile}, hash: "b1158e2e3e72afc6e02687e2d9ce4d2df55713375b0b34b42555f2d0c1af988e"},
		{name: "places with a long name", args: []string{navigationPlaces, longName}, hash: "63fb6ba987551c3cf57d7903bda3577fbd908bd3d9ad66d79f2fbb0ad45b9107"},
		{name: "places waiting", args: []string{navigationPlaces, longName}, then: []string{"ls"}, hash: "ebcfe686524c012fb0ad89bdc9a76aaa5890dda8766cb140e908cbb7e3b354ed"},
		{name: "course", args: []string{navigationCourse, gpxFile}, hash: "cb4a7eb99a2ce535b12e8241ceaaeb23ddf13e60a9aa929ebff9a0229455b07c"},
		{name: "course JSON", args: []string{navigationCourse, gpxFile}, json: true, hash: "4ba9f797bd8d0f889efb53260cf3e9f3c0437677444969de60fc6764a7100c86"},
		{name: "remove changed", args: []string{"rm", waiting, "1"}, code: 1, hash: "bba9fbf11aeb173a69b96d9d90b370681c73c1ab3242639635384300614e7a24"},
		{name: "remove", args: []string{"rm", waiting, strconv.Itoa(len(testdump.NavigationGPX))}, hash: "e1d7a2c38ce8303e3ecfff80bb6f100e6637e49f939303c27f85b02779d99e78"},
		{name: "bad size", args: []string{"rm", waiting, "many"}, code: 2, hash: "995853c08ffb4c6a56adb261ccda987a725ae650746c204dba9472b938f0cff1"},
		{name: "unknown", args: []string{"push"}, code: 2, hash: "5d1fa7f0fa76a187b6de7b839e997eb5271bda3d1357cf971d97fbe153a75997"},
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

			argv = append(argv, "gpx")

			var output, diagnostics bytes.Buffer

			err := run(append(slices.Clone(argv), test.args...), &output, &diagnostics)
			if err == nil && test.then != nil {
				err = run(append(argv, test.then...), &output, &diagnostics)
			}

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

func TestAGPXFileThatIsTooLargeIsAWrongArgument(t *testing.T) {
	t.Parallel()

	large := filepath.Join(t.TempDir(), "large.gpx")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Truncate(large, navigation.MaxGPXBytes+1); err != nil {
		t.Fatal(err)
	}

	err := run([]string{rootFlag, testdump.NavigationRoot(t), "gpx", "send", large}, io.Discard, io.Discard)
	if exitCode(err) != 2 {
		t.Fatalf("exit=%d error=%v", exitCode(err), err)
	}
}
