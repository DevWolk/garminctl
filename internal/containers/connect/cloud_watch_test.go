package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	deviceMessagesPath = "/device-service/devicemessage/messages"
	syntheticFilePath  = "/synthetic.fit"
	syntheticAckPath   = "/device-service/devicemessage/message/42"
)

type syncTransport func(*http.Request) (*http.Response, error)

func (f syncTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func syncResponse(req *http.Request, body []byte) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: req}
}

func syncMessages() []byte {
	return []byte(`{"messages":[{"messageId":42,"messageType":"settings-change","messageStatus":"new","metaData":{"fileType":"FIT","messageUrl":"https://connectapi.garmin.com/synthetic.fit","messageName":"synthetic change"}}]}`)
}

func syncTestClient(t *testing.T, transport syncTransport) *gc.Client {
	t.Helper()

	return clientOf(t, signInFile(t, "sync@example.invalid", time.Hour), transport)
}

// signInFile saves a sign-in whose access token is valid for the given time.
func signInFile(t *testing.T, email string, valid time.Duration) string {
	t.Helper()

	store := filepath.Join(t.TempDir(), "account.json")

	data, err := json.Marshal(gc.Session{Email: email, OAuth1: &gc.OAuth1Token{Token: "sign-in of " + email}, OAuth2: &gc.OAuth2Token{TokenType: "Bearer", AccessToken: email, ExpiresAt: time.Now().Add(valid).Unix()}})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(store, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return store
}

func clientOf(t *testing.T, store string, transport syncTransport) *gc.Client {
	t.Helper()

	client := gc.New(store)
	if err := client.StoreError(); err != nil {
		t.Fatal(err)
	}

	client.HTTP = &http.Client{Transport: transport}

	return client
}

func managedTestCloud(t *testing.T, root string, transport syncTransport) (*Cloud, *watchsession.Manager, watchsession.ConnectionEpoch) {
	t.Helper()

	return openedTestCloud(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, transport)
}

// openedTestCloud is a job's Cloud on the connection that open gives.
func openedTestCloud(t *testing.T, open watchsession.Opener, transport syncTransport) (*Cloud, *watchsession.Manager, watchsession.ConnectionEpoch) {
	t.Helper()

	l := watchsession.NewManager(open)

	t.Cleanup(func() { closeOwner(t, l) })

	epoch, err := l.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	c := NewCloud(l, epoch, syncTestClient(t, transport), Config{Deliveries: NewDeliveries()})
	c.cacheDir = t.TempDir()

	return c, l, epoch
}

type deliveryTransport struct {
	owner    *watchsession.Manager
	root     string
	payload  []byte
	entered  chan struct{}
	download chan struct{}
	acks     atomic.Int32
}

func (tr *deliveryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if tr.owner.Gate().Snapshot().Operations != 0 {
		return nil, errors.New("network request retained USB lease")
	}

	switch req.URL.Path {
	case deviceMessagesPath:
		return syncResponse(req, syncMessages()), nil
	case syntheticFilePath:
		close(tr.entered)

		select {
		case <-tr.download:
			return syncResponse(req, tr.payload), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	case syntheticAckPath:
		if req.Method != http.MethodPut || req.URL.Query().Get("status") != "received" {
			return nil, errors.New("unexpected acknowledgement")
		}

		if err := verifyDeliveredBytes(tr.root, tr.payload); err != nil {
			return nil, err
		}

		tr.acks.Add(1)

		return syncResponse(req, nil), nil
	default:
		return nil, fmt.Errorf("unexpected fake request %s", req.URL.Path)
	}
}

func TestManagedSyncReleasesLeaseForNetworkAndWritesBeforeAck(t *testing.T) {
	t.Parallel()
	root := testdump.Root(t)
	payload := []byte{0x00, 0x01, 0xff, 0x42}
	entered, download := make(chan struct{}), make(chan struct{})

	transport := &deliveryTransport{root: root, payload: payload, entered: entered, download: download}
	c, l, epoch := managedTestCloud(t, root, transport.RoundTrip)
	transport.owner = l
	coordinator := NewSyncCoordinator(t.Context(), l.Gate())
	t.Cleanup(func() {
		if err := coordinator.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	job, err := testSync(t, coordinator, c).start(t.Context(), SyncOptions{Download: true, Epoch: epoch}, nil)
	if err != nil {
		t.Fatal(err)
	}

	awaitSyncStage(t, entered, job)

	if _, err := l.Use(t.Context(), func(ctx context.Context, sess *watchsession.Session) (device.Entry, error) {
		return sess.Stat(ctx, "GARMIN")
	}); err != nil {
		t.Fatal(err)
	}

	if l.Gate().Snapshot().Jobs != 1 {
		t.Fatal("network stage lost job ownership")
	}

	same := SyncOptions{Download: true, Epoch: epoch}
	if _, err := (StartSyncAction{testSync(t, coordinator, c)}).Run(t.Context(), same, nil); !errors.Is(err, ErrSyncBusy) {
		t.Fatalf("second start=%v", err)
	}

	close(download)

	result, err := job.Wait(t.Context())
	if err != nil || len(result.Pulled) != 1 || result.Pulled[0].Error != "" || transport.acks.Load() != 1 {
		t.Fatalf("managed delivery: result=%+v err=%v acks=%d", result, err, transport.acks.Load())
	}

	if log := job.snapshot().Log; len(log) != 1 || !strings.Contains(log[0], result.Pulled[0].Path) {
		t.Fatalf("job log=%q", log)
	}
}

func verifyDeliveredBytes(root string, payload []byte) error {
	dir := filepath.Join(root, "GARMIN", "NewFiles")

	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	if len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".FIT") {
		return errors.New("ack preceded unique FIT delivery")
	}

	confined, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer confined.Close()

	data, err := confined.ReadFile(files[0].Name())
	if err != nil {
		return err
	}

	if !bytes.Equal(data, payload) {
		return errors.New("delivered bytes changed before ack")
	}

	return nil
}

func TestManagedSyncDropCancelsNetworkBeforeAnyDeliveryOrAck(t *testing.T) {
	t.Parallel()
	root := testdump.Root(t)
	entered := make(chan struct{})

	var acks atomic.Int32

	c, l, epoch := managedTestCloud(t, root, syncTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case syntheticFilePath:
			close(entered)
			<-req.Context().Done()

			return nil, req.Context().Err()
		default:
			acks.Add(1)
			return nil, fmt.Errorf("unexpected fake request %s", req.URL.Path)
		}
	}))
	done := make(chan error, 1)

	go func() { _, err := SyncSubAction{}.run(t.Context(), c, SyncOptions{Download: true}, quiet); done <- err }()

	<-entered

	l.Drop()

	select {
	case err := <-done:
		if !errors.Is(err, watchsession.ErrSessionChanged) || !errors.Is(err, device.ErrDisconnected) {
			t.Fatalf("dropped job cause: %v", err)
		}
	case <-time.After(testdump.Patience):
		t.Fatal("Drop did not cancel network stage")
	}

	if acks.Load() != 0 {
		t.Fatal("ack sent without device delivery")
	}

	if _, err := os.Stat(filepath.Join(root, "GARMIN", "NewFiles")); !os.IsNotExist(err) {
		t.Fatalf("cancelled job wrote pending data: %v", err)
	}

	if next, err := l.Connect(t.Context()); err != nil || next == epoch {
		t.Fatalf("reopened connection = %d after %d, %v", next, epoch, err)
	}
}

// unpluggedDevice loses the watch after a number of activity files were read.
type unpluggedDevice struct {
	device.Device

	left int
}

func (d *unpluggedDevice) Read(ctx context.Context, p string) ([]byte, error) {
	if !strings.HasPrefix(p, activityFolder) {
		return d.Device.Read(ctx, p)
	}

	if d.left == 0 {
		return nil, fmt.Errorf("%w: unplugged", device.ErrDisconnected)
	}

	d.left--

	return d.Device.Read(ctx, p)
}

// activityFolder is spelled as the device XML spells it.
const activityFolder = "Garmin/Activity"

func TestSyncEndsWhenTheWatchIsUnplugged(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	for _, name := range []string{"1.fit", "2.fit", "3.fit", "4.fit"} {
		if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var requests []string

	c, _, _ := openedTestCloud(t, func(context.Context) (device.Device, error) {
		dev, err := device.NewDirFS(root)
		return &unpluggedDevice{Device: dev, left: 2}, err
	}, func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Path)
		return syncResponse(req, []byte("{}")), nil
	})

	got, err := SyncSubAction{}.run(t.Context(), c, SyncOptions{Upload: true, Download: true}, quiet)
	if err == nil || err.Error() != "watch disconnected: watch connection changed; restart the operation" {
		t.Fatalf("error = %v, want the lost connection once", err)
	}

	sent := func(name string) UploadedFile {
		return UploadedFile{Path: activityFolder + "/" + name, Kind: "activities", Status: uploadStatusUploaded}
	}

	want := &SyncResult{Upload: &UploadResult{Files: []UploadedFile{sent("1.fit"), sent("2.fit")}, Uploaded: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %+v %+v\nwant     %+v %+v", got, got.Upload, want, want.Upload)
	}

	if len(requests) != 2 {
		t.Fatalf("requests after the watch was gone: %v", requests)
	}
}

// unwritableDevice loses the watch at the first write.
type unwritableDevice struct{ device.Device }

func (unwritableDevice) Write(context.Context, string, []byte) error { return device.ErrDisconnected }

func TestSyncEndsWhenTheWatchIsUnpluggedDuringADelivery(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	c, _, _ := openedTestCloud(t, func(context.Context) (device.Device, error) {
		dev, err := device.NewDirFS(root)
		return unwritableDevice{Device: dev}, err
	}, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == deviceMessagesPath {
			return syncResponse(req, twoMessages()), nil
		}

		return syncResponse(req, []byte("queued file")), nil
	})

	got, err := SyncSubAction{}.run(t.Context(), c, SyncOptions{Download: true}, quiet)
	if err == nil || err.Error() != "watch disconnected: watch connection changed; restart the operation" {
		t.Fatalf("error = %v, want the lost connection once", err)
	}

	want := &SyncResult{Pulled: []PulledFile{{MessageID: 41, Error: device.ErrDisconnected.Error()}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %+v, want %+v", got, want)
	}
}

// twoMessages is the queue of syncMessages with message 41 before it.
func twoMessages() []byte {
	return bytes.Replace(syncMessages(), []byte(`"messages":[`), []byte(`"messages":[{"messageId":41,"messageStatus":"new","metaData":{"fileType":"FIT","messageUrl":"https://connectapi.garmin.com/first.fit"}},`), 1)
}

func TestPullLeavesTheRestOfTheQueueWhenTheJobEnds(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var downloads []string

	c, _, _ := managedTestCloud(t, testdump.Root(t), func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == deviceMessagesPath {
			return syncResponse(req, twoMessages()), nil
		}

		downloads = append(downloads, req.URL.Path)

		cancel()

		return nil, req.Context().Err()
	})

	pulled, err := pullQueued(ctx, c, quiet)
	if !errors.Is(err, context.Canceled) || len(pulled) != 1 || len(downloads) != 1 {
		t.Fatalf("pulled %+v after downloading %v: %v", pulled, downloads, err)
	}
}

type uploadTransport struct {
	owner    *watchsession.Manager
	payload  []byte
	entered  chan struct{}
	finish   chan struct{}
	requests atomic.Int32
}

func (tr *uploadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.Path != "/upload-service/upload/activity" {
		return nil, fmt.Errorf("unexpected upload request %s %s", req.Method, req.URL.Path)
	}

	if tr.owner.Gate().Snapshot().Operations != 0 {
		return nil, errors.New("upload retained watch lease")
	}

	file, header, err := req.FormFile("file")
	if err != nil {
		return nil, err
	}

	data, err := io.ReadAll(file)

	err = errors.Join(err, file.Close(), req.MultipartForm.RemoveAll())
	if err != nil {
		return nil, err
	}

	if header.Filename != "sample.fit" || !bytes.Equal(data, tr.payload) {
		return nil, errors.New("multipart changed watch file bytes/name")
	}

	tr.requests.Add(1)
	close(tr.entered)

	select {
	case <-tr.finish:
		return syncResponse(req, []byte(`{}`)), nil
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
}

func TestManagedUploadReleasesReadLeaseBeforeNetwork(t *testing.T) {
	t.Parallel()
	root := testdump.Root(t)

	data := []byte("synthetic activity bytes")
	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", "sample.fit"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	transport := &uploadTransport{payload: data, entered: make(chan struct{}), finish: make(chan struct{})}
	c, l, epoch := managedTestCloud(t, root, transport.RoundTrip)
	transport.owner = l
	job := startManagedTestSync(t, c, l, SyncOptions{Upload: true, Epoch: epoch})

	awaitSyncStage(t, transport.entered, job)

	if _, err := l.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}

	close(transport.finish)

	result, err := job.Wait(t.Context())
	if err != nil || result.Upload == nil || result.Upload.Uploaded != 1 || result.Upload.Failed != 0 || transport.requests.Load() != 1 {
		t.Fatalf("managed upload: %+v %v", result, err)
	}
}

func startManagedTestSync(t *testing.T, c *Cloud, l *watchsession.Manager, options SyncOptions) *SyncJob {
	t.Helper()
	coordinator := NewSyncCoordinator(t.Context(), l.Gate())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), testdump.Patience)
		defer cancel()

		if err := coordinator.Close(ctx); err != nil {
			t.Error(err)
		}
	})

	job, err := testSync(t, coordinator, c).start(t.Context(), options, nil)
	if err != nil {
		t.Fatal(err)
	}

	return job
}

// testSync runs every job on c and expects it to be of the same connection.
func testSync(t *testing.T, coordinator *SyncCoordinator, c *Cloud) SyncSubAction {
	t.Helper()

	return SyncSubAction{account: func() *gc.Client { return c.gc }, jobs: coordinator, cloudFor: func(epoch watchsession.ConnectionEpoch) *Cloud {
		if epoch != c.epoch {
			t.Errorf("sync of connection %d, want %d", epoch, c.epoch)
		}

		return c
	}}
}

func awaitSyncStage(t *testing.T, entered <-chan struct{}, job *SyncJob) {
	t.Helper()

	select {
	case <-entered:
	case <-job.Done():
		result, err := job.Wait(t.Context())
		t.Fatalf("job ended before controlled network stage: result=%+v err=%v", result, err)
	case <-time.After(testdump.Patience):
		t.Fatal("job did not reach controlled network stage")
	}
}

type deniedWriteDevice struct {
	device.Device
	writes atomic.Int32
}

func (d *deniedWriteDevice) Write(context.Context, string, []byte) error {
	d.writes.Add(1)
	return errors.New("synthetic write refused")
}

func TestManagedPullDoesNotAckFailedWrite(t *testing.T) {
	t.Parallel()
	root := testdump.Root(t)

	var failed *deniedWriteDevice

	l := watchsession.NewManager(func(context.Context) (device.Device, error) {
		dev, err := device.NewDirFS(root)
		if err != nil {
			return nil, err
		}

		failed = &deniedWriteDevice{Device: dev}

		return failed, nil
	})

	t.Cleanup(func() { closeOwner(t, l) })

	epoch, err := l.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var acks atomic.Int32

	client := syncTestClient(t, syncTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case syntheticFilePath:
			return syncResponse(req, []byte("synthetic payload")), nil
		case syntheticAckPath:
			acks.Add(1)
			return syncResponse(req, nil), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
	}))
	c := NewCloud(l, epoch, client, Config{Deliveries: NewDeliveries()})
	c.cacheDir = t.TempDir()
	job := startManagedTestSync(t, c, l, SyncOptions{Download: true, Epoch: epoch})

	result, err := job.Wait(t.Context())
	if err != nil || len(result.Pulled) != 1 || !strings.Contains(result.Pulled[0].Error, "synthetic write refused") {
		t.Fatalf("failed delivery result: %+v %v", result, err)
	}

	if acks.Load() != 0 || failed.writes.Load() != 1 {
		t.Fatalf("failed write acked/replayed: acks=%d writes=%d", acks.Load(), failed.writes.Load())
	}
}
