package contracts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// garminAnswers is what the servers of Garmin answer to a method and a path.
type garminAnswers map[string]struct {
	status int
	body   string
}

func (g garminAnswers) RoundTrip(req *http.Request) (*http.Response, error) {
	answer, ok := g[req.Method+" "+req.URL.Path]
	if !ok {
		return nil, fmt.Errorf("unexpected request: %s %s", req.Method, req.URL)
	}

	status := fmt.Sprintf("%d %s", answer.status, http.StatusText(answer.status))

	return &http.Response{StatusCode: answer.status, Status: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(answer.body)), Request: req}, nil
}

// The status comes from the kind that the client of Garmin or the feature gives its
// refusal; the servers of Garmin stand behind the real client here.
func TestAnAnswerOfGarminDecidesTheStatus(t *testing.T) { //nolint:paralleltest // replaces the default transport and isolates the account
	const (
		signInPage, login = "GET /mobile/sso/en/sign-in", "POST /mobile/api/login"
		credentials       = `{"email":"person@example.com","password":"synthetic"}`
	)

	type call struct{ method, path, body string }

	signIn := call{http.MethodPost, "/api/cloud/login", credentials}

	for _, tt := range []struct { //nolint:paralleltest // cases replace the default transport
		name   string
		garmin garminAnswers
		before []call
		call   call
		status int
		text   string
	}{
		{
			name:   "wrong password",
			garmin: garminAnswers{signInPage: {200, ""}, login: {200, `{"responseStatus":{"type":"INVALID_USERNAME_PASSWORD"}}`}},
			call:   signIn, status: http.StatusUnauthorized, text: "sign-in failed: INVALID_USERNAME_PASSWORD",
		},
		{
			name:   "sign-in service down",
			garmin: garminAnswers{signInPage: {200, ""}, login: {503, `{}`}},
			call:   signIn, status: http.StatusInternalServerError, text: "sso answered 503 Service Unavailable",
		},
		{
			name: "wrong code",
			garmin: garminAnswers{
				signInPage: {200, ""}, login: {200, `{"responseStatus":{"type":"MFA_REQUIRED"}}`},
				"POST /mobile/api/mfa/verifyCode": {200, `{"responseStatus":{"type":"ERROR","message":"incorrect code"}}`},
			},
			before: []call{signIn},
			call:   call{http.MethodPost, "/api/cloud/mfa", `{"code":"123456"}`}, status: http.StatusUnauthorized, text: "verification failed: incorrect code",
		},
		{
			name:   "workout that Connect does not have",
			garmin: garminAnswers{"DELETE /workout-service/workout/7": {404, ""}},
			call:   call{method: http.MethodDelete, path: "/api/workouts/7"}, status: http.StatusNotFound, text: "no workout 7 in Garmin Connect",
		},
		{
			name: "watch without satellite data",
			call: call{method: http.MethodPost, path: "/api/upkeep/satellite"}, status: http.StatusUnprocessableEntity,
			text: "the watch holds no CPE.BIN, GPE.bin or GPES.bin in GARMIN/RemoteSW; garminctl refreshes only a file the watch already uses",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testdump.ConnectCLIEnvironment(t, "")

			before := http.DefaultTransport
			http.DefaultTransport = tt.garmin

			t.Cleanup(func() { http.DefaultTransport = before })

			root := testdump.Root(t)
			ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			send := func(c call) (status int, body []byte) {
				t.Helper()

				req, err := http.NewRequestWithContext(t.Context(), c.method, ts.URL+c.path, strings.NewReader(c.body))
				if err != nil {
					t.Fatal(err)
				}

				resp, err := ts.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()

				if body, err = io.ReadAll(resp.Body); err != nil {
					t.Fatal(err)
				}

				return resp.StatusCode, body
			}

			for _, c := range tt.before {
				if status, body := send(c); status != http.StatusOK {
					t.Fatalf("%s: status=%d body=%s", c.path, status, body)
				}
			}

			status, body := send(tt.call)

			var answer struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(body, &answer); err != nil || status != tt.status || answer.Error != tt.text {
				t.Fatalf("status=%d body=%s error=%v", status, body, err)
			}
		})
	}
}
