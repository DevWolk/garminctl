package cli

import (
	"io"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// github answers in the place of the real one and remembers what was asked for.
type github struct {
	newest string
	asked  []string
}

func (g *github) RoundTrip(req *http.Request) (*http.Response, error) {
	g.asked = append(g.asked, req.URL.String())

	body := "nothing of a release"
	if strings.HasSuffix(req.URL.Path, "/latest") {
		body = `{"tag_name":"` + g.newest + `"}`
	}

	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// The program of this test gets a version and the key of the real releases, as a
// build does.
func TestSelfUpdateLooksOnGitHubForItsNextVersion(t *testing.T) { //nolint:paralleltest // it replaces the transport of the process
	key, err := os.ReadFile("../../../build/update-public-key.b64")
	if err != nil {
		t.Fatal(err)
	}

	const latest = "https://api.github.com/repos/DevWolk/garminctl/releases/latest"

	archive := "https://github.com/DevWolk/garminctl/releases/download/v1.3.0/garminctl_1.3.0_linux_" + runtime.GOARCH + ".tar.gz"

	for _, tt := range []struct { //nolint:paralleltest // they replace the transport of the process
		newest, out, err string
		exit             int
		asked            []string
	}{
		{newest: "v1.2.0", out: "nothing to update: this is v1.2.0, the newest release is v1.2.0\n", asked: []string{latest}},
		{newest: "v1.3.0", err: "the signature of v1.3.0 is wrong, nothing was changed", exit: 1, asked: []string{latest, archive, archive + ".sig"}},
	} {
		t.Run(tt.newest, func(t *testing.T) {
			server := &github{newest: tt.newest}
			previous := http.DefaultTransport
			http.DefaultTransport = server

			t.Cleanup(func() { http.DefaultTransport = previous })

			var out strings.Builder

			err := Run(app.ThisComputer(), "v1.2.0", strings.TrimSpace(string(key)), []string{"self-update"}, &out, io.Discard)
			if clix.ExitCode(err) != tt.exit || (tt.err == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.err) {
				t.Errorf("error = %v", err)
			}

			if out.String() != tt.out || !slices.Equal(server.asked, tt.asked) {
				t.Errorf("output %q, asked for %q", out.String(), server.asked)
			}
		})
	}
}

func TestSelfUpdateRefusesASourceBuild(t *testing.T) {
	t.Parallel()

	if err := run([]string{"self-update"}, io.Discard, io.Discard); clix.ExitCode(err) != 1 || !strings.Contains(err.Error(), "this program (dev) is not from the archive of a release") {
		t.Fatalf("error = %v", err)
	}
}
