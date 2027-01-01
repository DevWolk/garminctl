package testdump

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// Request is what a client sent.
type Request struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   string
}

// Transport adapts a function to http.RoundTripper.
type Transport func(*http.Request) (*http.Response, error)

// RoundTrip calls f.
func (f Transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// RecordedClient is HealthClient that records every request, also those that run at
// once. override answers one instead of the fixture, or returns nil.
func RecordedClient(tb testing.TB, mode string, override func(*http.Request) *http.Response) (*gc.Client, *[]Request) {
	tb.Helper()

	client := HealthClient(tb, mode)
	fixture := client.HTTP.Transport
	sent := &[]Request{}

	var mu sync.Mutex

	client.HTTP.Transport = Transport(func(req *http.Request) (*http.Response, error) {
		var body []byte

		if req.Body != nil {
			b, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}

			body = b
			req.Body = io.NopCloser(strings.NewReader(string(b)))
		}

		mu.Lock()

		*sent = append(*sent, Request{req.Method, req.URL.Path, req.URL.RawQuery, req.Header.Clone(), string(body)})

		mu.Unlock()

		if override != nil {
			if resp := override(req); resp != nil {
				return resp, nil
			}
		}

		return fixture.RoundTrip(req)
	})

	return client, sent
}

// LastRequest returns the newest request of method to a path with prefix.
func LastRequest(tb testing.TB, sent []Request, method, prefix string) Request {
	tb.Helper()

	for _, r := range slices.Backward(sent) {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			return r
		}
	}

	tb.Fatalf("no %s %s request among %d", method, prefix, len(sent))

	return Request{}
}
