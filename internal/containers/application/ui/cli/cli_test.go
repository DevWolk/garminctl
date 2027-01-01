package cli

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestSelfUpdateSaysWhatItDid(t *testing.T) {
	t.Parallel()

	release := testdump.NewRelease(t, "new program")

	for _, tt := range []struct { // FILE is the program, and "FILE" its name in JSON
		name, version string
		json          bool
		out, errOut   string
	}{
		{
			name: "newer release", version: "v1.2.0", errOut: "downloading v1.3.0\n",
			out: "updated FILE from v1.2.0 to v1.3.0\nthe old program is FILE.previous\na server that is running keeps the old version until you restart it\n",
		},
		{
			name: "newer release as JSON", version: "v1.2.0", json: true, errOut: "downloading v1.3.0\n",
			out: "{\n  \"version\": \"v1.2.0\",\n  \"newest\": \"v1.3.0\",\n  \"file\": \"FILE\",\n  \"previous\": \"FILE.previous\"\n}\n",
		},
		{name: "nothing newer", version: "v1.3.0", out: "nothing to update: this is v1.3.0, the newest release is v1.3.0\n"},
		{name: "nothing newer as JSON", version: "v1.3.0", json: true, out: "{\n  \"version\": \"v1.3.0\",\n  \"newest\": \"v1.3.0\"\n}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			file := filepath.Join(t.TempDir(), "garminctl")
			if err := os.WriteFile(file, []byte("old program"), 0o600); err != nil {
				t.Fatal(err)
			}

			releases := application.Releases{Client: &http.Client{Transport: release}, Newest: testdump.ReleaseNewest, Files: testdump.ReleaseFiles}
			build := application.Build{Version: tt.version, Key: release.Key, OS: "linux", Arch: "amd64", File: func() (string, error) { return file, nil }}

			var out, errOut bytes.Buffer

			commands := &Commands{Out: clix.NewPrinter(&out), ErrOut: clix.NewPrinter(&errOut), JSON: tt.json, Actions: application.New(releases, build)}
			if err := clix.Dispatch(t.Context(), "garminctl", Table(), commands, []string{"self-update"}, commands.ErrOut); err != nil {
				t.Fatal(err)
			}

			name := strings.TrimSuffix(strconv.Quote(file), `"`)
			if want := strings.NewReplacer(`"FILE`, name, "FILE", file).Replace(tt.out); out.String() != want || errOut.String() != tt.errOut {
				t.Errorf("output %q, want %q\ndiagnostics %q, want %q", &out, want, &errOut, tt.errOut)
			}
		})
	}
}
