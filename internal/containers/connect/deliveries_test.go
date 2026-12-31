package connect

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// slowConnect lists a file for the watch 600 ms after it was asked for it, until the
// watch has it.
type slowConnect struct {
	broken        string                    // an address that fails
	slow          time.Duration             // how long a download takes
	unlisted      []int                     // the looks at the queue that fail, from 1
	acknowledging func(*http.Request) error // what Connect does before it takes one

	mu        sync.Mutex
	listed    map[int]time.Time // by message ID
	looks     int
	downloads int
}

func (c *slowConnect) ask(id int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.listed[id] = time.Now().Add(600 * time.Millisecond)

	return nil
}

func (c *slowConnect) roundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, ".fit") {
		time.Sleep(c.slow)
	}

	if req.Method == http.MethodPut && c.acknowledging != nil {
		if err := c.acknowledging(req); err != nil {
			return nil, err
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	switch {
	case req.URL.Path == c.broken:
		return nil, errors.New("connection reset")
	case req.URL.Path == deviceMessagesPath:
		if c.looks++; slices.Contains(c.unlisted, c.looks) {
			return nil, errors.New("connection reset")
		}

		var messages []string

		for _, id := range slices.Sorted(maps.Keys(c.listed)) {
			if !time.Now().Before(c.listed[id]) {
				messages = append(messages, settingsMessage(id))
			}
		}

		return syncResponse(req, []byte(`{"messages":[`+strings.Join(messages, ",")+`]}`)), nil
	case req.Method == http.MethodPut:
		id, err := strconv.Atoi(path.Base(req.URL.Path))
		delete(c.listed, id)

		return syncResponse(req, nil), err
	default:
		c.downloads++

		return syncResponse(req, []byte("synthetic")), nil
	}
}

// A second delivery and a sync begin before Connect lists the file of the first one.
func TestEveryDeliveryGetsItsOwnFile(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		garmin := &slowConnect{listed: map[int]time.Time{}}
		watch, epoch := connected(t, &queueWatch{})
		client := syncTestClient(t, garmin.roundTrip)
		config := Config{Deliveries: NewDeliveries()}

		var pulls sync.WaitGroup

		for id := range 2 {
			pulls.Go(func() {
				time.Sleep(time.Duration(id) * 400 * time.Millisecond)

				pulled, queued, err := PullTask{}.Deliver(t.Context(), NewCloud(watch, epoch, client, config), "settings-change", func() error { return garmin.ask(id) })
				if err != nil || !queued || len(pulled) != 1 || pulled[0].MessageID != int64(id) || pulled[0].Path == "" {
					t.Errorf("delivery %d: pulled=%+v queued=%t error=%v", id, pulled, queued, err)
				}
			})
		}

		pulls.Go(func() {
			time.Sleep(900 * time.Millisecond)

			if pulled, err := (PullTask{}).Run(t.Context(), NewCloud(watch, epoch, client, config), quiet); err != nil || len(pulled) != 0 {
				t.Errorf("the sync pulled %+v: %v", pulled, err)
			}
		})

		pulls.Wait()
	})
}

// A message that was queued before is not the file the delivery waits for, however it
// ends.
func TestAnEarlierMessageDoesNotEndTheWait(t *testing.T) {
	t.Parallel()

	const written = "GARMIN/NewFiles/1.FIT"

	for name, tt := range map[string]struct {
		memory PulledFile
		broken string // an address that fails
		want   func(earlier PulledFile) bool
	}{
		"still waiting":                    {want: func(f PulledFile) bool { return f.Path != "" && f.Error == "" }},
		"cannot be fetched":                {broken: firstFile, want: func(f PulledFile) bool { return f.Path == "" && f.Error != "" }},
		"written, but Connect is not told": {memory: PulledFile{MessageID: 1, Path: written}, want: func(f PulledFile) bool { return f == PulledFile{MessageID: 1, Path: written, Waited: true} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				garmin := &slowConnect{listed: map[int]time.Time{1: time.Now()}, broken: tt.broken}
				cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, garmin.roundTrip), Config{})
				cloud.deliveries.remember(tt.memory, false)

				pulled, _, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { return garmin.ask(2) })
				if err != nil || len(pulled) != 2 || !tt.want(pulled[0]) || pulled[1].MessageID != 2 || pulled[1].Path == "" {
					t.Fatalf("pulled=%+v error=%v", pulled, err)
				}
			})
		})
	}
}

// Three files wait, each a second long, when a sync begins. A delivery that comes in
// between does not wait for the last one, and no file is fetched twice.
func TestADeliveryWaitsForOneFileOfASync(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		garmin := &slowConnect{listed: map[int]time.Time{1: time.Now(), 2: time.Now(), 3: time.Now()}, slow: time.Second}
		watch, epoch := connected(t, &queueWatch{})
		client := syncTestClient(t, garmin.roundTrip)
		config := Config{Deliveries: NewDeliveries()}

		var asked time.Duration

		start := time.Now()
		pulls := sync.WaitGroup{}

		pulls.Go(func() {
			pulled, err := PullTask{}.Run(t.Context(), NewCloud(watch, epoch, client, config), quiet)
			if err != nil || len(pulled) != 1 || pulled[0].MessageID != 1 {
				t.Errorf("the sync pulled %+v: %v", pulled, err)
			}
		})
		pulls.Go(func() {
			time.Sleep(500 * time.Millisecond)

			pulled, _, err := PullTask{}.Deliver(t.Context(), NewCloud(watch, epoch, client, config), "settings-change", func() error {
				asked = time.Since(start)

				return garmin.ask(4)
			})
			if err != nil || len(pulled) != 3 || pulled[2].MessageID != 4 {
				t.Errorf("the delivery pulled %+v: %v", pulled, err)
			}
		})
		pulls.Wait()

		if asked != time.Second || garmin.downloads != 4 {
			t.Errorf("Connect was asked after %s, %d files were fetched", asked, garmin.downloads)
		}
	})
}

func TestAnUnplugWhileTheFileIsWrittenEndsTheDelivery(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		garmin := &slowConnect{listed: map[int]time.Time{}}
		watch := &brokenWrite{Device: &queueWatch{}, writes: 1, broken: func() error { return device.ErrDisconnected }}
		cloud := cloudOn(t, watch, syncTestClient(t, garmin.roundTrip), Config{})

		pulled, queued, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { return garmin.ask(1) })
		if !errors.Is(err, watchsession.ErrSessionChanged) || !queued || len(pulled) != 1 || pulled[0].Error == "" {
			t.Fatalf("pulled=%+v queued=%t error=%v", pulled, queued, err)
		}
	})
}

func TestAMessageThatIsNotNewIsLeftAlone(t *testing.T) {
	t.Parallel()

	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == deviceMessagesPath {
			return syncResponse(req, []byte(`{"messages":[`+strings.Replace(settingsMessage(1), `"new"`, `"received"`, 1)+`,`+strings.Replace(settingsMessage(2), `"new"`, `""`, 1)+`]}`)), nil
		}

		return syncResponse(req, []byte("synthetic")), nil
	})

	pulled, err := PullTask{}.Run(t.Context(), cloudOn(t, &queueWatch{}, client, Config{}), quiet)
	if err != nil || len(pulled) != 1 || pulled[0].MessageID != 2 {
		t.Fatalf("pulled=%+v error=%v", pulled, err)
	}
}

func TestNothingIsAskedForAWatchThatIsGone(t *testing.T) {
	t.Parallel()

	cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		t.Errorf("request %s", req.URL.Path)

		return nil, errors.New("unexpected request")
	}), Config{})
	cloud.watch.Drop()

	pulled, queued, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { t.Error("Connect was asked for a file"); return nil })
	if !errors.Is(err, watchsession.ErrSessionChanged) || queued || pulled != nil {
		t.Fatalf("pulled=%+v queued=%t error=%v", pulled, queued, err)
	}

	end, err := cloud.deliveries.begin(t.Context())
	if err != nil {
		t.Fatalf("the turn was not given back: %v", err)
	}

	end()
}

func TestAFileThatWasNotWrittenIsTriedAgain(t *testing.T) {
	t.Parallel()

	var downloads atomic.Int32

	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case req.Method == http.MethodPut:
			return syncResponse(req, nil), nil
		case downloads.Add(1) == 1:
			return nil, errors.New("connection reset")
		default:
			return syncResponse(req, []byte("synthetic")), nil
		}
	})
	cloud := cloudOn(t, &queueWatch{}, client, Config{})

	first, err := PullTask{}.Run(t.Context(), cloud, quiet)
	if err != nil || len(first) != 1 || first[0].Path != "" || first[0].Error == "" {
		t.Fatalf("first pull: %+v, %v", first, err)
	}

	second, err := PullTask{}.Run(t.Context(), cloud, quiet)
	if err != nil || len(second) != 1 || second[0].Path == "" || second[0].Error != "" {
		t.Fatalf("second pull: %+v, %v", second, err)
	}
}

func TestOnlyTheLastWrittenMessagesAreRemembered(t *testing.T) {
	t.Parallel()

	deliveries := NewDeliveries()
	for id := range int64(deliveredLimit + 1) {
		deliveries.remember(PulledFile{MessageID: id, Path: "GARMIN/NewFiles/1.FIT"}, false)
		deliveries.remember(PulledFile{MessageID: id, Path: "GARMIN/NewFiles/1.FIT"}, true)
	}

	_, first := deliveries.written[0]
	if second := deliveries.written[1]; first || !second.acked || len(deliveries.written) != deliveredLimit {
		t.Fatalf("remembers %d messages, the first: %t, the second: %+v", len(deliveries.written), first, second)
	}
}

func TestAFileThatDoesNotComeIsWaitedForBriefly(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		garmin := &slowConnect{}
		cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, garmin.roundTrip), Config{})
		start := time.Now()

		pulled, queued, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { return nil })
		if err != nil || !queued || len(pulled) != 0 || time.Since(start) != 4500*time.Millisecond {
			t.Fatalf("pulled=%+v queued=%t error=%v after %s", pulled, queued, err, time.Since(start))
		}
	})
}

func TestADeliverySaysThatConnectNeverListedItsQueue(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, (&slowConnect{broken: deviceMessagesPath}).roundTrip), Config{})

		pulled, queued, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { return nil })
		if err == nil || !strings.Contains(err.Error(), "connection reset") || !queued || len(pulled) != 0 {
			t.Fatalf("pulled=%+v queued=%t error=%v", pulled, queued, err)
		}
	})
}

// The caller leaves while Connect takes the acknowledgement of a written file.
func TestAWrittenFileIsAcknowledgedAlthoughItsCallerLeft(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		garmin := &slowConnect{listed: map[int]time.Time{1: time.Now()}, acknowledging: func(req *http.Request) error {
			leave()

			select {
			case <-time.After(time.Second):
				return nil
			case <-req.Context().Done():
				return req.Context().Err()
			}
		}}
		cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, garmin.roundTrip), Config{})

		pulled, err := PullTask{}.Run(ctx, cloud, quiet)
		if !errors.Is(err, context.Canceled) || len(pulled) != 1 || pulled[0].Path == "" || pulled[0].Error != "" || len(garmin.listed) != 0 {
			t.Fatalf("pulled=%+v error=%v, still listed %v", pulled, err, garmin.listed)
		}
	})
}

// Connect takes no acknowledgement in the first two pulls.
func TestAWrittenMessageIsReportedUntilConnectIsTold(t *testing.T) {
	t.Parallel()

	refusals := 2
	garmin := &slowConnect{listed: map[int]time.Time{1: time.Now()}, acknowledging: func(*http.Request) error {
		if refusals--; refusals >= 0 {
			return errors.New("connection reset")
		}

		return nil
	}}
	cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, garmin.roundTrip), Config{})

	var failures []string

	for range 4 {
		pulled, err := PullTask{}.Run(t.Context(), cloud, quiet)
		if err != nil {
			t.Fatal(err)
		}

		for _, file := range pulled {
			before, _, _ := strings.Cut(file.Error, ":")
			failures = append(failures, before)
		}
	}

	if want := []string{"written, but Connect was not told", "written earlier, but Connect was not told", ""}; !slices.Equal(failures, want) || garmin.downloads != 1 {
		t.Fatalf("failures %q after %d downloads, want %q after 1", failures, garmin.downloads, want)
	}
}

func TestADeliveryThatIsRefusedOrLeftAsksForNoFile(t *testing.T) {
	t.Parallel()

	garmin := &slowConnect{listed: map[int]time.Time{1: time.Now()}}
	cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, garmin.roundTrip), Config{})
	refused := errors.New("refused")

	if pulled, queued, err := (PullTask{}).Deliver(t.Context(), cloud, "settings-change", func() error { return refused }); !errors.Is(err, refused) || queued || pulled != nil || garmin.downloads != 0 {
		t.Fatalf("refused request: pulled=%+v queued=%t error=%v after %d downloads", pulled, queued, err, garmin.downloads)
	}

	end, err := cloud.deliveries.begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer end()

	ctx, leave := context.WithCancel(t.Context())
	leave()

	request := func() error { t.Error("Connect was asked by a caller that has left"); return nil }
	if _, queued, err := (PullTask{}).Deliver(ctx, cloud, "settings-change", request); !errors.Is(err, context.Canceled) || queued {
		t.Fatalf("a caller that left: queued=%t error=%v", queued, err)
	}

	if _, err := (PullTask{}).Run(ctx, cloud, quiet); !errors.Is(err, context.Canceled) {
		t.Fatalf("a sync that was left: %v", err)
	}
}

// Connect saved the change. The note says so, and why the file is not on the watch.
func TestAnUnplugBeforeTheFileComesIsNamed(t *testing.T) {
	t.Parallel()

	for name, after := range map[string]time.Duration{"while the queue is listed": 300 * time.Millisecond, "between two looks": time.Second} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
					if req.Method == http.MethodPut {
						return syncResponse(req, []byte("{}")), nil
					}

					select {
					case <-time.After(200 * time.Millisecond):
						return syncResponse(req, []byte(`{"messages":[]}`)), nil
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
				})
				cloud := cloudOn(t, &queueWatch{}, client, Config{})
				action := ApplySettingsAction{cloudFor: func(watchsession.ConnectionEpoch) *Cloud { return cloud }, watch: cloud.watch}

				go func() {
					time.Sleep(after)
					cloud.watch.Drop()
				}()

				res, err := action.Run(t.Context(), languageChange())
				if err != nil || res.Note != "Saved in Garmin Connect, but the delivery to the watch is not complete: watch disconnected: watch connection changed; restart the operation. Press Sync to try again." {
					t.Fatalf("result=%+v error=%v", res, err)
				}
			})
		})
	}
}

func TestPullWithStaleListingSkipsDeliveredMessage(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.Root(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	var downloads, acks atomic.Int32

	// Connect still lists the message as new after the first acknowledgement,
	// as a listing taken before that acknowledgement would.
	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case syntheticFilePath:
			downloads.Add(1)
			return syncResponse(req, []byte("synthetic payload")), nil
		case syntheticAckPath:
			acks.Add(1)
			return syncResponse(req, nil), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
	})

	config := Config{CacheDir: t.TempDir(), Deliveries: NewDeliveries()}
	watch, epoch := connected(t, dev)

	for i := range 2 {
		if _, err := (PullTask{}).Run(t.Context(), NewCloud(watch, epoch, client, config), quiet); err != nil {
			t.Fatalf("pull %d: %v", i, err)
		}
	}

	if downloads.Load() != 1 || acks.Load() != 1 {
		t.Fatalf("delivered message fetched again: downloads=%d acks=%d", downloads.Load(), acks.Load())
	}
}

// firstAckFails serves one queued message whose first acknowledgement fails,
// so Connect keeps listing the message as new.
func firstAckFails(downloads, acks *atomic.Int32) syncTransport {
	return func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case syntheticFilePath:
			downloads.Add(1)
			return syncResponse(req, []byte("synthetic payload")), nil
		case syntheticAckPath:
			if acks.Add(1) == 1 {
				response := syncResponse(req, []byte(`{"error":"synthetic"}`))
				response.StatusCode = http.StatusBadRequest

				return response, nil
			}

			return syncResponse(req, nil), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
	}
}

func TestPullRetriesFailedAckWithoutWritingAgain(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	var downloads, acks atomic.Int32

	client := syncTestClient(t, firstAckFails(&downloads, &acks))

	config := Config{CacheDir: t.TempDir(), Deliveries: NewDeliveries()}
	watch, epoch := connected(t, dev)

	for i := range 3 {
		if _, err := (PullTask{}).Run(t.Context(), NewCloud(watch, epoch, client, config), quiet); err != nil {
			t.Fatalf("pull %d: %v", i, err)
		}
	}

	written, err := os.ReadDir(filepath.Join(root, "GARMIN", "NewFiles"))
	if err != nil {
		t.Fatal(err)
	}

	if downloads.Load() != 1 || acks.Load() != 2 || len(written) != 1 {
		t.Fatalf("downloads=%d acks=%d files=%d, want 1, 2 and 1", downloads.Load(), acks.Load(), len(written))
	}
}

func TestPullReportsEarlierWriteOnceConnectIsTold(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.Root(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	var downloads, acks atomic.Int32

	client := syncTestClient(t, firstAckFails(&downloads, &acks))

	config := Config{CacheDir: t.TempDir(), Deliveries: NewDeliveries()}
	watch, epoch := connected(t, dev)

	first, err := PullTask{}.Run(t.Context(), NewCloud(watch, epoch, client, config), quiet)
	if err != nil || len(first) != 1 || first[0].Path == "" || first[0].Error == "" {
		t.Fatalf("first pull: %+v %v", first, err)
	}

	second, err := PullTask{}.Run(t.Context(), NewCloud(watch, epoch, client, config), quiet)
	if err != nil || len(second) != 1 {
		t.Fatalf("second pull: %+v %v", second, err)
	}

	if second[0].Path != first[0].Path || second[0].Bytes != first[0].Bytes || second[0].Error != "" {
		t.Fatalf("acknowledged file reported as %+v, written as %+v", second[0], first[0])
	}

	third, err := PullTask{}.Run(t.Context(), NewCloud(watch, epoch, client, config), quiet)
	if err != nil || len(third) != 0 || downloads.Load() != 1 {
		t.Fatalf("delivered and acknowledged message handled again: %+v %v downloads=%d", third, err, downloads.Load())
	}
}

// Message 1 waits when a change of a setting asks for 2. The first look at the queue is
// before the change, the second right after it, and the others follow 1.5 s apart.
func TestTheNoteIsAboutTheFileOfTheChange(t *testing.T) {
	t.Parallel()

	const (
		never      = time.Minute
		secondFile = "/2.fit"

		written    = "Saved in Garmin Connect and written to GARMIN/NewFiles; unplug the watch to apply."
		notQueued  = "Saved in Garmin Connect. Connect has not queued a settings file yet; press Sync later or let the phone sync."
		incomplete = "Saved in Garmin Connect, but the delivery to the watch is not complete: "
		reset      = `Get "https://connectapi.garmin.com%s": connection reset`
	)

	refused := func(address string) string { return fmt.Sprintf(reset, address) }

	for name, tt := range map[string]struct {
		broken   string        // an address that fails
		unlisted []int         // the looks that fail
		after    time.Duration // from the change until 2 is listed
		ends     time.Duration // how long the delivery takes
		pulled   []PulledFile  // without type, path and size
		note     string
	}{
		"both come":                       {after: time.Second, pulled: []PulledFile{{MessageID: 1, Waited: true}, {MessageID: 2}}, ends: deliveryDelay, note: written},
		"its file cannot be fetched":      {broken: secondFile, pulled: []PulledFile{{MessageID: 1, Waited: true}, {MessageID: 2, Error: refused(secondFile)}}, note: incomplete + refused(secondFile) + ". Press Sync to try again."},
		"the other cannot be fetched":     {broken: firstFile, pulled: []PulledFile{{MessageID: 1, Waited: true, Error: refused(firstFile)}, {MessageID: 2}}, note: written + " Another file from the queue was not delivered: " + refused(firstFile) + "."},
		"its file does not come":          {after: never, pulled: []PulledFile{{MessageID: 1, Waited: true}}, ends: 3 * deliveryDelay, note: notQueued},
		"neither comes":                   {broken: firstFile, after: never, pulled: []PulledFile{{MessageID: 1, Waited: true, Error: refused(firstFile)}}, ends: 3 * deliveryDelay, note: notQueued + " Another file from the queue was not delivered: " + refused(firstFile) + "."},
		"look 1 fails":                    {unlisted: []int{1}, after: time.Second, pulled: []PulledFile{{MessageID: 1, Waited: true}, {MessageID: 2}}, ends: deliveryDelay, note: written},
		"look 1 fails, both come at once": {unlisted: []int{1}, pulled: []PulledFile{{MessageID: 1}, {MessageID: 2}}, ends: 3 * deliveryDelay, note: written},
		"look 1 and the last one fail":    {unlisted: []int{1, 5}, pulled: []PulledFile{{MessageID: 1}, {MessageID: 2}}, ends: 3 * deliveryDelay, note: written},
		"only looks 1 and 5 succeed":      {unlisted: []int{2, 3, 4}, pulled: []PulledFile{{MessageID: 1, Waited: true}, {MessageID: 2}}, ends: 3 * deliveryDelay, note: written},
		"only looks 1 and 4 succeed":      {unlisted: []int{2, 3, 5}, after: never, pulled: []PulledFile{{MessageID: 1, Waited: true}}, ends: 3 * deliveryDelay, note: notQueued},
		"only look 1 succeeds":            {unlisted: []int{2, 3, 4, 5}, pulled: []PulledFile{{MessageID: 1, Waited: true}}, ends: 3 * deliveryDelay, note: incomplete + refused(deviceMessagesPath+"?device_id=42") + ". Press Sync to try again."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				garmin := &slowConnect{listed: map[int]time.Time{1: time.Now()}, broken: tt.broken, unlisted: tt.unlisted}
				cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, func(req *http.Request) (*http.Response, error) {
					if strings.Contains(req.URL.Path, "/device-info/settings/") {
						garmin.listed[2] = time.Now().Add(tt.after)

						return syncResponse(req, []byte("{}")), nil
					}

					return garmin.roundTrip(req)
				}), Config{})
				action := ApplySettingsAction{cloudFor: func(watchsession.ConnectionEpoch) *Cloud { return cloud }, watch: cloud.watch}

				start := time.Now()

				res, err := action.Run(t.Context(), languageChange())
				if err != nil || time.Since(start) != tt.ends {
					t.Fatalf("error %v after %s, want none after %s", err, time.Since(start), tt.ends)
				}

				for i, file := range res.Pulled {
					if (file.Path == "") != (file.Error != "") {
						t.Errorf("file %+v", file)
					}

					res.Pulled[i] = PulledFile{MessageID: file.MessageID, Error: file.Error, Waited: file.Waited}
				}

				if want := (&CloudApplyResult{Applied: []string{"language"}, Pulled: tt.pulled, Note: tt.note}); !reflect.DeepEqual(res, want) {
					t.Fatalf("result = %+v, want %+v", res, want)
				}
			})
		})
	}
}

// The watch is unplugged as soon as Connect knows that the file is there.
func TestAChangeThatIsOnTheWatchIsNotCalledIncomplete(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		garmin := &slowConnect{listed: map[int]time.Time{}}
		cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Path, "/device-info/settings/") {
				return syncResponse(req, []byte("{}")), garmin.ask(1)
			}

			return garmin.roundTrip(req)
		}), Config{})
		garmin.acknowledging = func(*http.Request) error { cloud.watch.Drop(); return nil }
		action := ApplySettingsAction{cloudFor: func(watchsession.ConnectionEpoch) *Cloud { return cloud }, watch: cloud.watch}

		res, err := action.Run(t.Context(), languageChange())
		if err != nil || res.Note != "Saved in Garmin Connect and written to GARMIN/NewFiles; unplug the watch to apply." || cloud.ended(t.Context()) == nil {
			t.Fatalf("result=%+v error=%v", res, err)
		}
	})
}

func TestADeliveryLeavesFilesOfAnotherKindInTheQueue(t *testing.T) {
	t.Parallel()

	asked := false
	workout := strings.Replace(settingsMessage(1), "settings-change", "workouts", 1)
	cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path != deviceMessagesPath:
			return syncResponse(req, []byte("synthetic")), nil
		case asked:
			return syncResponse(req, []byte(`{"messages":[`+workout+`,`+settingsMessage(2)+`]}`)), nil
		default:
			return syncResponse(req, []byte(`{"messages":[`+workout+`]}`)), nil
		}
	}), Config{})

	pulled, _, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { asked = true; return nil })
	if err != nil || len(pulled) != 1 || pulled[0].MessageID != 2 {
		t.Fatalf("pulled=%+v error=%v", pulled, err)
	}
}

// Connect takes the change and does not answer the queue. Every look ends by itself.
func TestADeliveryDoesNotWaitForAQueueThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()

			return nil, req.Context().Err()
		}), Config{})
		start := time.Now()

		pulled, queued, err := PullTask{}.Deliver(t.Context(), cloud, "settings-change", func() error { return nil })
		if err == nil || err.Error() != "reading the queue took too long" || !queued || len(pulled) != 0 || time.Since(start) != 5*lookLimit+3*deliveryDelay {
			t.Fatalf("pulled=%+v queued=%t error=%v after %s", pulled, queued, err, time.Since(start))
		}
	})
}

// What Connect answers to an acknowledgement, by its method.
func TestAMessageIsAcknowledgedByPostWhenPutIsNotThere(t *testing.T) {
	t.Parallel()

	for status, want := range map[int][]string{http.StatusMethodNotAllowed: {http.MethodPut, http.MethodPost}, http.StatusNotFound: {http.MethodPut, http.MethodPost}, http.StatusForbidden: {http.MethodPut}} {
		var asked []string

		cloud := cloudOn(t, &queueWatch{}, syncTestClient(t, func(req *http.Request) (*http.Response, error) {
			asked = append(asked, req.Method)

			res := syncResponse(req, nil)
			if req.Method == http.MethodPut {
				res.StatusCode = status
			}

			return res, nil
		}), Config{})

		if err := acknowledge(t.Context(), cloud, 1); (err == nil) != (len(want) == 2) || !slices.Equal(asked, want) {
			t.Errorf("status %d: asked with %v: %v", status, asked, err)
		}
	}
}
