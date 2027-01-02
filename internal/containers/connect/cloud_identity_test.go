package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const socialProfilePath = "/userprofile-service/socialProfile"

type identityWatch struct {
	device.Device
	reads int
}

func (*identityWatch) Close() error { return nil }

func (d *identityWatch) Read(_ context.Context, path string) ([]byte, error) {
	d.reads++

	if path != watchsession.PathDeviceXML {
		return nil, fmt.Errorf("unexpected identity read: %s", path)
	}

	return []byte(`<Device><Id>42</Id></Device>`), nil
}

func TestHealthIdentitySkipsWatchRegistrationButStatusRetainsIt(t *testing.T) {
	t.Parallel()

	watch := &identityWatch{}
	profileCalls, registrations := 0, 0
	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case socialProfilePath:
			profileCalls++
			return syncResponse(req, []byte(`{"displayName":"opaque-user-id","fullName":"Synthetic Name"}`)), nil
		case "/device-service/deviceregistration/device/name/42":
			registrations++
			return syncResponse(req, []byte(`"synthetic watch"`)), nil
		default:
			return nil, fmt.Errorf("unexpected identity request: %s", req.URL.Path)
		}
	})

	cloud := NewCloud(nil, 0, client, Config{})
	for range 2 {
		name, err := cloud.DisplayName(t.Context())
		if err != nil || name != "opaque-user-id" {
			t.Fatalf("identity = %q, %v", name, err)
		}
	}

	if profileCalls != 1 || registrations != 0 || watch.reads != 0 {
		t.Fatalf("health identity: profile=%d registration=%d watch reads=%d", profileCalls, registrations, watch.reads)
	}

	st := statusOf(t, cloud, watch)

	want := &CloudStatus{
		LoggedIn: true, Registered: new(true), DeviceName: "synthetic watch", Email: "sync@example.invalid",
		Profile: &CloudProfile{DisplayName: "opaque-user-id", FullName: "Synthetic Name", Name: "Synthetic Name"},
	}
	if !reflect.DeepEqual(st, want) {
		t.Fatalf("status = %+v, want %+v", st, want)
	}

	if profileCalls != 1 || registrations != 1 || watch.reads != 1 {
		t.Fatalf("status: profile=%d registration=%d watch reads=%d", profileCalls, registrations, watch.reads)
	}
}

func TestCloudProfileCacheRemainsPerCloud(t *testing.T) {
	t.Parallel()

	requests := 0
	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != socialProfilePath {
			return nil, fmt.Errorf("unexpected profile request: %s", req.URL.Path)
		}

		requests++

		return syncResponse(req, []byte(`{"displayName":"cached-identity","userName":"Synthetic User"}`)), nil
	})

	first, second := NewCloud(nil, 0, client, Config{}), NewCloud(nil, 0, client, Config{})
	for _, cloud := range []*Cloud{first, first, second} {
		st := statusOf(t, cloud, nil)
		if st.Profile == nil || st.Profile.Name != "Synthetic User" || st.Error != "" {
			t.Fatalf("profile status = %+v", st)
		}
	}

	if requests != 2 {
		t.Fatalf("per-Cloud requests=%d, want 2", requests)
	}

	if err := client.Logout(); err != nil {
		t.Fatal(err)
	}

	if st := statusOf(t, first, nil); st.LoggedIn || st.Profile != nil || requests != 2 {
		t.Fatalf("after logout: status=%+v requests=%d", st, requests)
	}
}

func TestCloudStatusRegistrationErrorsRemainDistinctFromIdentity(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		status     int
		registered *bool
		failed     bool
	}{
		{status: http.StatusOK, registered: new(true)},
		{status: http.StatusNotFound, registered: new(false)},
		{status: http.StatusForbidden, registered: new(false)},
		{status: http.StatusServiceUnavailable, failed: true}, // Connect did not say
	} {
		t.Run(strconv.Itoa(tt.status), func(t *testing.T) {
			t.Parallel()

			client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == socialProfilePath {
					return syncResponse(req, []byte(`{"displayName":"status-identity"}`)), nil
				}

				if req.URL.Path != "/device-service/deviceregistration/device/name/42" {
					return nil, fmt.Errorf("unexpected registration request: %s", req.URL.Path)
				}

				resp := syncResponse(req, []byte(`"registered watch"`))
				resp.StatusCode = tt.status

				return resp, nil
			})

			st := statusOf(t, NewCloud(nil, 0, client, Config{}), &identityWatch{})
			if !st.LoggedIn || st.Profile == nil || !reflect.DeepEqual(st.Registered, tt.registered) || (st.Error != "") != tt.failed {
				t.Fatalf("status=%+v", st)
			}
		})
	}
}

func TestCloudIdentityNamesTheFailureOfTheProfile(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		body     string
		status   int
		err      error
		loggedIn bool
		want     string
	}{
		{name: "missing display name", body: `{}`, status: http.StatusOK, loggedIn: true, want: "the Garmin Connect profile has no display name"},
		{name: "profile failure", body: `{}`, status: http.StatusServiceUnavailable, loggedIn: true, want: "Garmin answered HTTP 503: {}"},
		{name: "invalid profile", body: `{`, status: http.StatusOK, loggedIn: true, want: "unexpected answer from Garmin Connect for /userprofile-service/socialProfile: unexpected end of JSON input"},
		{name: "rejected session", err: gc.ErrNotLoggedIn, want: `Get "https://connectapi.garmin.com/userprofile-service/socialProfile": not signed in to Garmin Connect`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != socialProfilePath {
					return nil, fmt.Errorf("unexpected failed-profile request: %s", req.URL.Path)
				}

				if tt.err != nil {
					return nil, tt.err
				}

				resp := syncResponse(req, []byte(tt.body))
				resp.StatusCode = tt.status

				return resp, nil
			})
			cloud := NewCloud(nil, 0, client, Config{})

			st := statusOf(t, cloud, nil)
			if st.LoggedIn != tt.loggedIn || st.Profile != nil && st.Profile.DisplayName != "" {
				t.Fatalf("failed-profile status=%+v", st)
			}

			_, err := cloud.DisplayName(t.Context())
			if err == nil || err.Error() != tt.want {
				t.Fatalf("identity error=%v, want %q", err, tt.want)
			}
		})
	}
}

func TestCloudIdentityWithMissingOrInvalidAccountStore(t *testing.T) {
	t.Parallel()

	const noStore = "garmin connect config path is unavailable; configure the user config directory"

	for store, want := range map[string]string{"": noStore, filepath.Join(t.TempDir(), "missing.json"): gc.ErrNotLoggedIn.Error()} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			watch := &identityWatch{}
			cloud := NewCloud(nil, 0, gc.New(store), Config{})

			st := statusOf(t, cloud, watch)
			if st.LoggedIn || st.Profile != nil || watch.reads != 0 {
				t.Fatalf("unavailable account status=%+v watch reads=%d", st, watch.reads)
			}

			if want == noStore != (st.Error == noStore) {
				t.Fatalf("store error in the status=%q", st.Error)
			}

			if _, err := cloud.DisplayName(t.Context()); err == nil || err.Error() != want {
				t.Fatalf("identity error=%v, want %q", err, want)
			}
		})
	}
}

// A command in a terminal has signed out or in since this process read the account, and
// the token that this process holds has ended.
func TestCloudStatusIsAboutTheAccountThatIsSignedInNow(t *testing.T) {
	t.Parallel()

	const first, second = "first@example.invalid", "second@example.invalid"

	for _, tt := range []struct {
		name    string
		command func(t *testing.T, store string) error
		want    *CloudStatus
	}{
		{
			name: "signed out", command: func(_ *testing.T, store string) error { return os.Remove(store) },
			want: &CloudStatus{Error: "not signed in to Garmin Connect"},
		},
		{
			name: "signed in with another account", command: func(t *testing.T, store string) error {
				t.Helper()

				return os.Rename(signInFile(t, second, time.Hour), store)
			},
			want: &CloudStatus{LoggedIn: true, Email: second, Profile: &CloudProfile{DisplayName: "profile of Bearer " + second, Name: "profile of Bearer " + second}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := signInFile(t, first, -time.Hour)
			client := clientOf(t, store, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != socialProfilePath {
					return nil, fmt.Errorf("unexpected request: %s", req.URL.Path)
				}

				return syncResponse(req, []byte(`{"displayName":"profile of `+req.Header.Get("Authorization")+`"}`)), nil
			})

			if err := tt.command(t, store); err != nil {
				t.Fatal(err)
			}

			if st := statusOf(t, NewCloud(nil, 0, client, Config{}), nil); !reflect.DeepEqual(st, tt.want) {
				t.Fatalf("status = %+v, want %+v", st, tt.want)
			}
		})
	}
}

// The watch is borrowed for its number only, and opened only on request.
func TestCloudStatusHoldsNoWatchWhileGarminAnswers(t *testing.T) {
	t.Parallel()

	var manager *watchsession.Manager

	requests := 0
	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		requests++

		ctx, cancel := context.WithTimeout(t.Context(), testdump.Patience)
		defer cancel()

		if _, err := manager.UseCurrent(ctx, func(context.Context, *watchsession.Session) (any, error) { return nil, nil }); err != nil {
			t.Errorf("%s: the watch is not free: %v", req.URL.Path, err)
		}

		if req.URL.Path == socialProfilePath {
			return syncResponse(req, []byte(`{"displayName":"status-identity"}`)), nil
		}

		return syncResponse(req, []byte(`"registered watch"`)), nil
	})

	missing := errors.New("no watch found")

	for _, tt := range []struct {
		name            string
		signedOut       bool
		reach           watchsession.Reach
		opened          error // what opening the watch answers
		opens, requests int
		registered      *bool
		want            string
	}{
		{name: "opened", reach: watchsession.AnyWatch, opens: 1, requests: 2, registered: new(true)},
		{name: "none to open", reach: watchsession.AnyWatch, opened: missing, opens: 1, requests: 1, want: missing.Error()},
		{name: "none open", reach: watchsession.ConnectedWatch, opened: missing, requests: 1},
		{name: "signed out", signedOut: true, reach: watchsession.AnyWatch, opened: missing},
	} {
		opens := 0
		requests = 0
		manager = watchsession.NewManager(func(context.Context) (device.Device, error) {
			opens++

			return &identityWatch{}, tt.opened
		})

		account := client
		if tt.signedOut {
			account = gc.New(filepath.Join(t.TempDir(), "missing.json"))
		}

		action := StatusAction{cloudFor: func(watchsession.ConnectionEpoch) *Cloud { return NewCloud(nil, 0, account, Config{}) }, watch: manager}

		st := action.Run(t.Context(), tt.reach)
		if !reflect.DeepEqual(st.Registered, tt.registered) || st.Error != tt.want || st.LoggedIn == tt.signedOut || opens != tt.opens || requests != tt.requests {
			t.Errorf("%s: %+v after %d opens and %d requests", tt.name, st, opens, requests)
		}

		manager.Drop()
	}
}

// unreadableWatch fails every read.
type unreadableWatch struct{ device.Device }

func (*unreadableWatch) Close() error { return nil }

func (*unreadableWatch) Read(context.Context, string) ([]byte, error) {
	return nil, errors.New("synthetic read failure")
}

func TestCloudStatusReportsWatchReadError(t *testing.T) {
	t.Parallel()

	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != socialProfilePath {
			return nil, fmt.Errorf("unexpected request: %s", req.URL.Path)
		}

		return syncResponse(req, []byte(`{"displayName":"status-identity"}`)), nil
	})

	st := statusOf(t, NewCloud(nil, 0, client, Config{}), &unreadableWatch{})
	if !st.LoggedIn || st.Registered != nil || !strings.Contains(st.Error, "synthetic read failure") {
		t.Fatalf("status=%+v, want the watch read error", st)
	}
}
