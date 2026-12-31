package ciqstore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

const (
	testAppID      = "ABC-123"
	testPartNumber = "006-B0425-00"
	testAppRecord  = `{"id":"ABC-123","typeId":"1","latestInternalVersion":12,"latestExternalVersion":"1.2.3","appLocalizations":[{"locale":"fr-FR","name":"French"},{"locale":"en-US","name":"English"}],"developer":{"developerDisplayName":"Test developer"},"compatibleDevicePartNumbers":["006-B0425-00"],"fileSizeInfo":{"byteCountByDeviceTypeId":{"42":1234}},"settingsAvailabilityInfo":{"availabilityByDeviceTypeId":{"42":true}}}`
)

type storeTransport func(*http.Request) (*http.Response, error)

func (f storeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// refusing is a store that must not be asked.
func refusing(t *testing.T) *Client {
	t.Helper()

	return New(storeTransport(func(req *http.Request) (*http.Response, error) {
		t.Errorf("invalid input asked for %s", req.URL)

		return nil, errors.New("unexpected HTTP request")
	}), t.TempDir())
}

type storeAPICall struct {
	name string
	call func(context.Context, string) error
}

func TestStoreRejectsInvalidAppIDsBeforeHTTP(t *testing.T) {
	t.Parallel()

	c := refusing(t)

	endpoints := []storeAPICall{
		{name: "Latest", call: func(ctx context.Context, id string) error { _, err := c.Latest(ctx, id); return err }},
		{name: "Detail", call: func(ctx context.Context, id string) error { _, err := c.Detail(ctx, id, "", ""); return err }},
		{name: "Reviews", call: func(ctx context.Context, id string) error { _, err := c.Reviews(ctx, id, 10); return err }},
		{name: "Load", call: func(ctx context.Context, id string) error { _, err := c.Load(ctx, id, 1, testPartNumber); return err }},
	}
	for _, endpoint := range endpoints {
		for _, id := range []string{"", "../evil", "id?query=value", "id#fragment", "id/path", "id%2Fpath", "with space", "under_score", "кириллица"} {
			t.Run(endpoint.name+"/"+id, func(t *testing.T) {
				t.Parallel()

				if err := endpoint.call(t.Context(), id); err == nil || !strings.Contains(err.Error(), "app id") {
					t.Fatalf("invalid app ID = %v", err)
				}
			})
		}
	}
}

func TestStoreRejectsInvalidPartNumbersBeforeHTTP(t *testing.T) {
	t.Parallel()

	c := refusing(t)

	endpoints := []storeAPICall{
		{name: "Load", call: func(ctx context.Context, part string) error { _, err := c.Load(ctx, testAppID, 1, part); return err }},
		{name: "DeviceTypeID", call: func(ctx context.Context, part string) error { _, err := c.DeviceTypeID(ctx, part); return err }},
		{name: "Detail", call: func(ctx context.Context, part string) error { _, err := c.Detail(ctx, testAppID, part, ""); return err }},
		{name: "Browse", call: func(ctx context.Context, part string) error {
			_, err := c.Browse(ctx, StoreQuery{PartNumber: part})
			return err
		}},
	}
	for _, endpoint := range endpoints {
		for _, part := range []string{"../evil", "id?query=value", "id/path", "with space"} {
			t.Run(endpoint.name+"/"+part, func(t *testing.T) {
				t.Parallel()

				err := endpoint.call(t.Context(), part)
				if err == nil || !strings.Contains(err.Error(), "part number") || refusal.KindOf(err) != 0 {
					t.Fatalf("invalid part number = %v", err)
				}
			})
		}
	}

	for _, endpoint := range endpoints[:2] {
		t.Run(endpoint.name+"/missing required part", func(t *testing.T) {
			t.Parallel()

			if err := endpoint.call(t.Context(), ""); err == nil {
				t.Fatal("missing required part number accepted")
			}
		})
	}
}

func storeResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: strconv.Itoa(status) + " " + http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}
}

func assertStoreRequest(t *testing.T, req *http.Request, path, query string) {
	t.Helper()

	if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "apps.garmin.com" ||
		req.URL.Path != "/api/appsLibraryExternalServices/api/asw"+path || req.URL.RawQuery != query ||
		req.Header.Get("User-Agent") != "Mozilla/5.0 garminctl" || req.Header.Get("Accept") != "application/json" {
		t.Fatalf("unexpected store request: %s %s, headers %v", req.Method, req.URL, req.Header)
	}
}

func TestLatestRequest(t *testing.T) {
	t.Parallel()

	c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
		assertStoreRequest(t, req, "/apps/"+testAppID, "")
		return storeResponse(req, http.StatusOK, testAppRecord), nil
	}), t.TempDir())

	if release, err := c.Latest(t.Context(), testAppID); err != nil || release != (Release{Name: "1.2.3", Number: 12}) {
		t.Fatalf("Latest = %+v, %v", release, err)
	}
}

func TestDetailOptionalDeviceContext(t *testing.T) {
	t.Parallel()

	for _, part := range []string{"", testPartNumber} {
		t.Run("part/"+part, func(t *testing.T) {
			t.Parallel()

			c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
				assertStoreRequest(t, req, "/apps/"+testAppID, "countryCode=US")
				return storeResponse(req, http.StatusOK, testAppRecord), nil
			}), t.TempDir())

			detail, err := c.Detail(t.Context(), testAppID, part, "42")
			if err != nil || detail.Name != "English" || detail.SizeBytes != 1234 || detail.HasSettings == nil || !*detail.HasSettings {
				t.Fatalf("Detail = %+v, %v", detail, err)
			}
		})
	}
}

func TestBrowseWithoutDevice(t *testing.T) {
	t.Parallel()

	c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
		assertStoreRequest(t, req, "/apps", "appType=watchface&countryCode=US&pageSize=24&startPageIndex=0")
		return storeResponse(req, http.StatusOK, "[]"), nil
	}), t.TempDir())

	page, err := c.Browse(t.Context(), StoreQuery{})
	if err != nil || page.Apps == nil || page.Total != -1 {
		t.Fatalf("Browse = %+v, %v", page, err)
	}
}

func TestBrowseSaysWhetherTheStoreFilledThePage(t *testing.T) {
	t.Parallel()

	const two = `{"id":"a","typeId":"1"},{"id":"b","typeId":"3"}`

	for _, tc := range []struct {
		name, answer string
		query        StoreQuery
		more         bool
		apps         int
	}{
		{"full search page with one app of the type", `{"totalCount":9,"apps":[` + two + `]}`, StoreQuery{Keywords: "sun", Type: "watchface", PageSize: 2}, true, 1},
		{"last search page", `{"totalCount":2,"apps":[` + two + `]}`, StoreQuery{Keywords: "sun", PageSize: 3}, false, 2},
		{"full listing page", "[" + two + "]", StoreQuery{PageSize: 2}, true, 2},
		{"last listing page", "[" + two + "]", StoreQuery{PageSize: 3}, false, 2},
	} {
		c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
			return storeResponse(req, http.StatusOK, tc.answer), nil
		}), t.TempDir())

		page, err := c.Browse(t.Context(), tc.query)
		if err != nil || page.More != tc.more || len(page.Apps) != tc.apps {
			t.Errorf("%s: %+v, %v", tc.name, page, err)
		}
	}
}

func TestReviewsDefaults(t *testing.T) {
	t.Parallel()

	c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
		assertStoreRequest(t, req, "/apps/"+testAppID+"/reviews", "pageSize=10&startPageIndex=0")
		return storeResponse(req, http.StatusOK, "[]"), nil
	}), t.TempDir())

	reviews, err := c.Reviews(t.Context(), testAppID, 0)
	if err != nil || reviews == nil || len(reviews) != 0 {
		t.Fatalf("Reviews = %+v, %v", reviews, err)
	}
}

func TestDeviceTypeIDIsAskedForUntilTheStoreAnswers(t *testing.T) {
	t.Parallel()

	calls := 0
	c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
		assertStoreRequest(t, req, "/deviceTypes", "")

		calls++
		if calls == 1 {
			return nil, errors.New("store unavailable")
		}

		return storeResponse(req, http.StatusOK, `[{"id":"41","partNumber":"006-B0424-00"},{"id":"42","partNumber":"006-b0425-00"},{"id":"43","partNumber":"006-B0425-00"}]`), nil
	}), t.TempDir())

	if id, err := c.DeviceTypeID(t.Context(), testPartNumber); err == nil {
		t.Fatalf("DeviceTypeID while the store is down = %q", id)
	}

	for range 2 {
		if id, err := c.DeviceTypeID(t.Context(), testPartNumber); err != nil || id != "42" || calls != 2 {
			t.Fatalf("DeviceTypeID = %q, %v after %d requests", id, err, calls)
		}
	}
}

func TestStoreHTTPErrorContracts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func(context.Context, *Client) error
		want string
	}{
		{name: "Latest", call: func(ctx context.Context, c *Client) error { _, err := c.Latest(ctx, testAppID); return err }, want: "store answered 409 Conflict: store busy"},
		{name: "Detail", call: func(ctx context.Context, c *Client) error { _, err := c.Detail(ctx, testAppID, "", ""); return err }, want: "store answered 409 Conflict: store busy"},
		{name: "Reviews", call: func(ctx context.Context, c *Client) error { _, err := c.Reviews(ctx, testAppID, 10); return err }, want: "store answered 409 Conflict: store busy"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
				return storeResponse(req, http.StatusConflict, `{"message":"store busy"}`), nil
			}), t.TempDir())

			if err := tt.call(t.Context(), c); err == nil || err.Error() != tt.want {
				t.Fatalf("HTTP error = %v, want %s", err, tt.want)
			}
		})
	}
}

// A record without a version says nothing about the newest one, and an answer that
// breaks off says why.
func TestTheNewestVersionStaysUnknown(t *testing.T) {
	t.Parallel()

	for want, body := range map[string]io.Reader{
		"the store names no version of the app": strings.NewReader(`{"id":"` + testAppID + `"}`),
		"store: connection lost":                io.MultiReader(strings.NewReader(`{"id":`), iotest.ErrReader(errors.New("connection lost"))),
	} {
		c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
			answer := storeResponse(req, http.StatusOK, "")
			answer.Body = io.NopCloser(body)

			return answer, nil
		}), t.TempDir())

		if release, err := c.Latest(t.Context(), testAppID); err == nil || err.Error() != want || refusal.KindOf(err) != 0 {
			t.Errorf("Latest = %+v, %v, want %s", release, err, want)
		}
	}
}

func TestAnAppThatTheStoreDoesNotHaveIsMissing(t *testing.T) {
	t.Parallel()

	c := New(storeTransport(func(req *http.Request) (*http.Response, error) {
		return storeResponse(req, http.StatusNotFound, `{}`), nil
	}), t.TempDir())

	if _, err := c.Detail(t.Context(), testAppID, "", ""); refusal.KindOf(err) != refusal.Missing {
		t.Errorf("detail: %v", err)
	}

	if _, err := c.Latest(t.Context(), testAppID); refusal.KindOf(err) != refusal.Missing {
		t.Errorf("latest version: %v", err)
	}

	if _, err := c.Load(t.Context(), testAppID, 1, testPartNumber); !errors.Is(err, ErrNoForm) {
		t.Errorf("form: %v", err)
	}
}
