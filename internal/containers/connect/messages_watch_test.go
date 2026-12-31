package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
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
		queued int
		broken func(context.CancelFunc) error
		want   error
	}{
		{name: "unplugged with the last file", queued: 2, broken: func(context.CancelFunc) error { return device.ErrDisconnected }, want: device.ErrDisconnected},
		{name: "unplugged", queued: 3, broken: func(context.CancelFunc) error { return device.ErrDisconnected }, want: device.ErrDisconnected},
		{name: "cancelled", queued: 3, broken: func(cancel context.CancelFunc) error { cancel(); return context.Canceled }, want: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files, err := device.NewDirFS(testdump.Root(t))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = files.Close() })

			messages := []string{settingsMessage(1), settingsMessage(2), settingsMessage(3)}[:tt.queued]

			var downloads []string

			client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodPut:
					return syncResponse(req, nil), nil
				case req.URL.Path == deviceMessagesPath:
					return syncResponse(req, []byte(`{"messages":[`+strings.Join(messages, ",")+`]}`)), nil
				}

				downloads = append(downloads, req.URL.Path)

				return syncResponse(req, []byte("synthetic")), nil
			})

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			watch := &brokenWrite{Device: files, broken: func() error { return tt.broken(cancel) }}
			cloud := cloudOn(t, watch, client, Config{CacheDir: t.TempDir()})

			pulled, err := PullTask{}.Run(ctx, cloud, quiet)
			if !errors.Is(err, tt.want) || len(pulled) != 2 || pulled[0].Path == "" || pulled[0].Error != "" || pulled[1].Error == "" {
				t.Fatalf("pulled=%+v error=%v", pulled, err)
			}

			if !slices.Equal(downloads, []string{firstFile, "/2.fit"}) {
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
		case firstFile, "/2.fit":
			return syncResponse(req, []byte("synthetic")), nil
		default:
			return syncResponse(req, []byte("{}")), nil
		}
	})

	watch := &brokenWrite{Device: files, broken: func() error { return device.ErrDisconnected }}
	cloud := cloudOn(t, watch, client, Config{CacheDir: t.TempDir()})
	action := ApplySettingsAction{cloudFor: func(watchsession.ConnectionEpoch) *Cloud { return cloud }, watch: cloud.watch}

	res, err := action.Run(t.Context(), languageChange())
	if err != nil || res.Note != "Saved in Garmin Connect, but the delivery to the watch is not complete: watch disconnected: watch connection changed; restart the operation. Press Sync to try again." || len(res.Pulled) != 2 {
		t.Fatalf("result=%+v error=%v", res, err)
	}
}

func TestSettingsAndQueueHoldNoWatchWhileGarminAnswers(t *testing.T) {
	t.Parallel()

	const settings = "/device-service/deviceservice/device-info/settings/42"

	for _, tt := range []struct {
		name string
		run  func(context.Context, Actions) error
		want []string
	}{
		{
			name: "settings", want: []string{"GET " + settings},
			run: func(ctx context.Context, a Actions) error { _, err := a.Settings.Run(ctx); return err },
		},
		{
			name: "queue", want: []string{"GET " + deviceMessagesPath},
			run: func(ctx context.Context, a Actions) error { _, err := a.Messages.Run(ctx); return err },
		},
		{
			name: "settings change", want: []string{"GET " + deviceMessagesPath, "PUT " + settings, "GET " + deviceMessagesPath, "GET " + syntheticFilePath, "PUT " + syntheticAckPath},
			run: func(ctx context.Context, a Actions) error {
				_, err := a.ApplySettings.Run(ctx, languageChange())
				return err
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var (
				requests []string
				manager  *watchsession.Manager
			)

			client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
				requests = append(requests, req.Method+" "+req.URL.Path)

				if manager.Gate().Snapshot().Operations != 0 {
					t.Errorf("the watch is held during %s", requests[len(requests)-1])
				}

				switch {
				case req.URL.Path == deviceMessagesPath && slices.Contains(requests, "PUT "+settings):
					return syncResponse(req, syncMessages()), nil
				case req.URL.Path == syntheticFilePath:
					return syncResponse(req, []byte("synthetic")), nil
				default:
					return syncResponse(req, []byte("{}")), nil
				}
			})

			manager, _ = connected(t, &queueWatch{})
			config := Config{CacheDir: t.TempDir(), Deliveries: NewDeliveries()}
			actions := New(func() *gc.Client { return client }, manager, func(epoch watchsession.ConnectionEpoch) *Cloud {
				return NewCloud(manager, epoch, client, config)
			}, nil)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			if err := tt.run(ctx, actions); err != nil || !slices.Equal(requests, tt.want) {
				t.Fatalf("requests=%q error=%v, want %q", requests, err, tt.want)
			}
		})
	}
}

func TestPullNamesEachFileAsSoonAsItIsWritten(t *testing.T) {
	t.Parallel()

	var log []string

	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, []byte(`{"messages":[`+settingsMessage(1)+`,`+settingsMessage(2)+`]}`)), nil
		case "/2.fit":
			if len(log) != 1 || !strings.Contains(log[0], "(settings-change) -> GARMIN/NewFiles/") {
				t.Errorf("log while the second file is on its way: %q", log)
			}
		}

		return syncResponse(req, []byte("synthetic")), nil
	})

	cloud := cloudOn(t, &queueWatch{}, client, Config{})

	files, err := PullTask{}.Run(t.Context(), cloud, func(line string) { log = append(log, line) })
	if err != nil || len(files) != 2 || len(log) != 2 {
		t.Fatalf("files=%+v log=%q error=%v", files, log, err)
	}
}

// queueWatch has every folder and takes every file.
type queueWatch struct{ identityWatch }

func (*queueWatch) Stat(_ context.Context, p string) (device.Entry, error) {
	return device.Entry{Name: path.Base(p), Dir: true}, nil
}

func (*queueWatch) Write(context.Context, string, []byte) error { return nil }
