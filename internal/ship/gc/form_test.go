package gc_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

type formTransport struct {
	status int
	got    *http.Request
	body   string
}

func (f *formTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.got = req

	if req.Body != nil {
		data, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}

		f.body = string(data)
	}

	return &http.Response{StatusCode: f.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"n":1}`)), Request: req}, nil
}

func TestSendFormPostsAFormAndReadsJSON(t *testing.T) {
	t.Parallel()

	client := testdump.WorkoutClient(t, "")
	tr := &formTransport{status: http.StatusOK}
	client.HTTP.Transport = tr

	var out struct{ N int }
	if err := client.SendForm(t.Context(), http.MethodPost, "/x/search?start=1", strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}

	if out.N != 1 || tr.got.Method != http.MethodPost || tr.got.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || tr.body != "" {
		t.Fatalf("request %s %q body %q, answer %+v", tr.got.Method, tr.got.Header.Get("Content-Type"), tr.body, out)
	}

	if tr.got.URL.Query().Get("start") != "1" {
		t.Fatalf("query = %s", tr.got.URL.RawQuery)
	}

	tr.status = http.StatusBadRequest

	var httpErr *gc.HTTPError
	if err := client.SendForm(t.Context(), http.MethodPost, "/x", nil, nil); !errors.As(err, &httpErr) || httpErr.Status != http.StatusBadRequest {
		t.Fatalf("error = %v, want an HTTPError 400", err)
	}
}
