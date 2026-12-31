package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// brokenWrite is a watch that calls broken instead of taking its second file.
type brokenWrite struct {
	device.Device

	writes int
	broken func() error
}

func (d *brokenWrite) Write(ctx context.Context, path string, data []byte) error {
	if d.writes++; d.writes == 2 {
		return d.broken()
	}

	return d.Device.Write(ctx, path, data)
}

// The third file is not even downloaded, and the first one stays in the answer.
func TestADeliveryEndsWithItsWatchOrItsCaller(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		broken func(context.CancelFunc) error
		want   error
	}{
		{name: "unplugged", broken: func(context.CancelFunc) error { return device.ErrDisconnected }, want: device.ErrDisconnected},
		{name: "cancelled", broken: func(cancel context.CancelFunc) error { cancel(); return context.Canceled }, want: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files, err := device.NewDirFS(testdump.Root(t))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = files.Close() })

			var downloads []string

			client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodPut:
					return syncResponse(req, nil), nil
				case req.URL.Path == deviceMessagesPath:
					return syncResponse(req, []byte(`{"messages":[`+settingsMessage(1)+`,`+settingsMessage(2)+`,`+settingsMessage(3)+`]}`)), nil
				}

				downloads = append(downloads, req.URL.Path)

				return syncResponse(req, []byte("synthetic")), nil
			})

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			watch := &brokenWrite{Device: files, broken: func() error { return tt.broken(cancel) }}
			cloud := NewCloud(watchsession.New(watch), client, Config{CacheDir: t.TempDir()})

			pulled, err := PullTask{}.Run(ctx, cloud)
			if !errors.Is(err, tt.want) || len(pulled) != 2 || pulled[0].Path == "" || pulled[0].Error != "" || pulled[1].Error == "" {
				t.Fatalf("pulled=%+v error=%v", pulled, err)
			}

			if !slices.Equal(downloads, []string{"/1.fit", "/2.fit"}) {
				t.Fatalf("downloads=%q", downloads)
			}
		})
	}
}

func settingsMessage(id int) string {
	return fmt.Sprintf(`{"messageId":%d,"messageType":"settings-change","messageStatus":"new","metaData":{"fileType":"FIT","messageUrl":"https://connectapi.garmin.com/%d.fit"}}`, id, id)
}

func TestAnUnplugIsNamedAlthoughSettingsWereWrittenBefore(t *testing.T) {
	t.Parallel()

	files, err := device.NewDirFS(testdump.Root(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = files.Close() })

	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, []byte(`{"messages":[`+settingsMessage(1)+`,`+settingsMessage(2)+`,`+settingsMessage(3)+`]}`)), nil
		case "/1.fit", "/2.fit":
			return syncResponse(req, []byte("synthetic")), nil
		default:
			return syncResponse(req, []byte("{}")), nil
		}
	})

	watch := &brokenWrite{Device: files, broken: func() error { return device.ErrDisconnected }}
	cloudFor := func(sess *watchsession.Session) *Cloud { return NewCloud(sess, client, Config{CacheDir: t.TempDir()}) }

	res, err := ApplySettingsAction{cloudFor: cloudFor}.Run(t.Context(), watchsession.New(watch), map[string]any{"language": 2})
	if err != nil || res.Note != "Saved in Garmin Connect, but the delivery to the watch is not complete: watch disconnected. Press Sync to try again." || len(res.Pulled) != 2 {
		t.Fatalf("result=%+v error=%v", res, err)
	}
}
