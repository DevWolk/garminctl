package testdump

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTestsReachOnlyThisComputer(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	client := &http.Client{Transport: &http.Transport{DialContext: dialLocal}}
	defer client.CloseIdleConnections()

	for url, refused := range map[string]bool{
		server.URL: false,
		strings.Replace(server.URL, "127.0.0.1", "localhost", 1): false,
		"http://fixture.invalid":                                 true,
		"http://192.0.2.1":                                       true,
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := client.Do(request)
		if err == nil {
			err = response.Body.Close()
		}

		if got := err != nil && strings.Contains(err.Error(), "a test asks for"); got != refused || (err != nil) != refused {
			t.Errorf("%s = %v", url, err)
		}
	}
}
