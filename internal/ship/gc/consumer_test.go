package gc

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuiltConsumerNeedsKeyAndSecret(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ key, secret string }{{"", ""}, {"key", ""}, {"", "secret"}} {
		if got := builtConsumer(tc.key, tc.secret); got != nil {
			t.Errorf("builtConsumer(%q, %q) = %+v, want nil", tc.key, tc.secret, got)
		}
	}

	got := builtConsumer("key", "secret")
	if got == nil || got.Key != "key" || got.Secret != "secret" {
		t.Fatalf("builtConsumer = %+v", got)
	}
}

func TestLoadConsumerUsesBuildValueWithoutDownload(t *testing.T) {
	t.Parallel()

	client := New(filepath.Join(t.TempDir(), "account.json"))
	client.consumer = builtConsumer("build-key", "build-secret")
	client.HTTP.Transport = profileTransport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected request: " + req.URL.String())
	})

	got, err := client.loadConsumer(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if got.Key != "build-key" || got.Secret != "build-secret" {
		t.Fatalf("loadConsumer = %+v", got)
	}
}

// A build without the value asks a service that is not Garmin's and says who asks.
func TestLoadConsumerDownloadsOnceUnderItsOwnName(t *testing.T) {
	t.Parallel()

	var agents []string

	client := New(filepath.Join(t.TempDir(), "account.json"))
	client.consumer = nil
	client.HTTP.Transport = profileTransport(func(req *http.Request) (*http.Response, error) {
		agents = append(agents, req.Method+" "+req.URL.String()+" "+req.UserAgent())

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"consumer_key":"key","consumer_secret":"secret"}`)), Request: req}, nil
	})

	for range 2 {
		got, err := client.loadConsumer(t.Context())
		if err != nil || got.Key != "key" || got.Secret != "secret" {
			t.Fatalf("loadConsumer = %+v, %v", got, err)
		}
	}

	if want := []string{"GET " + consumerURL + " garminctl"}; !slices.Equal(agents, want) {
		t.Errorf("asked %q, want %q", agents, want)
	}
}
