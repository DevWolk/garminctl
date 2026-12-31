package gc

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestGarminHost(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string]bool{
		"https://garmin.com/":                      true,
		"https://ConnectAPI.Garmin.com/x":          true,
		"https://golf.garmin.com:443/x":            true,
		"http://connectapi.garmin.com/x":           false,
		"https://connectapi.garmin.com:8443/x":     false,
		"https://user@connectapi.garmin.com/x":     false,
		"https://connectapi.garmin.com.evil.test/": false,
		"https://notgarmin.com/":                   false,
		"https://connectapi.GARM\u0130N.com/x":     false,
		"https://[2001:db8::1%25.garmin.com]/x":    false,
	} {
		if got := garminHost(cookieURL(t, raw)); got != want {
			t.Errorf("garminHost(%s) = %t, want %t", raw, got, want)
		}
	}
}

// sent is one request as the transport saw it.
type sent struct {
	method, url, referer string
	signed               bool
}

type redirect struct {
	status   int
	location string
}

// recordRequests answers with a redirect while redirects has one for the path.
func recordRequests(c *Client, redirects map[string]redirect) *[]sent {
	requests := new([]sent)

	c.HTTP.Transport = profileTransport(func(req *http.Request) (*http.Response, error) {
		*requests = append(*requests, sent{method: req.Method, url: req.URL.String(), referer: req.Header.Get("Referer"), signed: req.Header.Get("Authorization") != ""})

		to, moved := redirects[req.URL.Path]
		if !moved {
			return profileResponse("{}", http.StatusOK), nil
		}

		answer := profileResponse("", to.status)
		answer.Header.Set("Location", to.location)

		return answer, nil
	})

	return requests
}

func TestCredentialsStayOnGarmin(t *testing.T) {
	t.Parallel()

	client := profileTestClient(t, nil)
	client.consumer = &consumer{Key: "key", Secret: "secret"}
	requests := recordRequests(client, map[string]redirect{
		"/to-http": {http.StatusFound, "http://connectapi.garmin.com/plain"},
		"/to-cdn":  {http.StatusTemporaryRedirect, "https://cdn.example.test/file"},
		"/moved":   {http.StatusFound, "https://connectapi.garmin.com/here"},
	})

	for _, p := range []string{"/x", "https://cdn.example.test/signed", "http://connectapi.garmin.com/x", "/to-http", "/to-cdn", "/moved"} {
		if _, err := client.Download(t.Context(), p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}

	want := []sent{
		{method: http.MethodGet, url: "https://connectapi.garmin.com/x", signed: true},
		{method: http.MethodGet, url: "https://cdn.example.test/signed"},
		{method: http.MethodGet, url: "http://connectapi.garmin.com/x"},
		{method: http.MethodGet, url: "https://connectapi.garmin.com/to-http", signed: true},
		{method: http.MethodGet, url: "http://connectapi.garmin.com/plain"},
		{method: http.MethodGet, url: "https://connectapi.garmin.com/to-cdn", signed: true},
		{method: http.MethodGet, url: "https://cdn.example.test/file"},
		{method: http.MethodGet, url: "https://connectapi.garmin.com/moved", signed: true},
		{method: http.MethodGet, url: "https://connectapi.garmin.com/here", referer: "https://connectapi.garmin.com/moved", signed: true},
	}
	if len(*requests) != len(want) {
		t.Fatalf("requests = %+v", *requests)
	}

	for i := range want {
		if (*requests)[i] != want[i] {
			t.Errorf("request %d = %+v, want %+v", i, (*requests)[i], want[i])
		}
	}
}

func TestSignInIsNotRepeatedElsewhere(t *testing.T) {
	t.Parallel()

	client := New(filepath.Join(t.TempDir(), "account.json"))
	requests := recordRequests(client, map[string]redirect{
		"/mobile/api/login": {http.StatusTemporaryRedirect, "https://collect.example.test/login"},
	})

	if _, err := client.Login(t.Context(), "test@example.invalid", "test-password"); err == nil || !strings.Contains(err.Error(), "collect.example.test") {
		t.Fatalf("Login = %v", err)
	}

	if len(*requests) != 2 {
		t.Fatalf("requests = %+v", *requests)
	}
}

func TestARedirectLoopEnds(t *testing.T) {
	t.Parallel()

	client := profileTestClient(t, nil)
	recordRequests(client, map[string]redirect{"/x": {http.StatusFound, "/x"}})

	if _, err := client.Download(t.Context(), "/x"); err == nil || !strings.Contains(err.Error(), "stopped after 10 redirects") {
		t.Fatalf("Download = %v", err)
	}
}

func TestAnswerThatIsNotJSONNamesTheRequest(t *testing.T) {
	t.Parallel()

	client := profileTestClient(t, func(*http.Request) (*http.Response, error) { return profileResponse("<html>", http.StatusOK), nil })

	var out struct{}
	if err := client.GetJSON(t.Context(), "/some/path", &out); err == nil || !strings.HasPrefix(err.Error(), "unexpected answer from Garmin Connect for /some/path: ") {
		t.Fatalf("GetJSON = %v", err)
	}
}
