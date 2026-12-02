package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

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
	}{
		{name: "list text", args: []string{"ls"}, hash: "79578a290146e33c14da958def4b507e4b5e20772c75334ecaf5f0de9c7cb395"},
		{name: "list JSON", args: []string{"ls"}, json: true, hash: "a3fa41f3b87d4027a01823a9af285ef93260295d9c8507289d5e6989286c2dee"},
		{name: "send", args: []string{"send", gpxFile}, hash: "19cbd05ff105f91e9089565744a9dd97fba57195ad065a89fb7e10b77685177e"},
		{name: "remove changed", args: []string{"rm", waiting, "1"}, code: 1, hash: "bba9fbf11aeb173a69b96d9d90b370681c73c1ab3242639635384300614e7a24"},
		{name: "remove", args: []string{"rm", waiting, strconv.Itoa(len(testdump.NavigationGPX))}, hash: "e1d7a2c38ce8303e3ecfff80bb6f100e6637e49f939303c27f85b02779d99e78"},
		{name: "bad size", args: []string{"rm", waiting, "many"}, code: 2, hash: "02793d6baa8cf59b0b1d25453f90dc2ae6a73c08bc46cac302147fd44bca3c95"},
		{name: "unknown", args: []string{"push"}, code: 2, hash: "b0e6383942189993ba8bb2cf9dd19a85c75d8d97bde87dc6f4814031f31ed5a6"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.HealthEnvironment(t)
			root := testdump.NavigationRoot(t)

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
