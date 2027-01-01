package wpd

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/device/ptp"
)

type bridgeInput struct {
	bytes.Buffer
	writes int
}

func (w *bridgeInput) Write(data []byte) (int, error) {
	w.writes++
	return w.Buffer.Write(data)
}

func (*bridgeInput) Close() error { return nil }

func scriptedBridge(reply string) (*Bridge, *bridgeInput) {
	input := &bridgeInput{}

	return bridgeOver(input, strings.NewReader(reply)), input
}

// bridgeOver is a bridge without a process: what it is sent goes to input, and
// what it answers comes from replies.
func bridgeOver(input io.WriteCloser, replies io.Reader) *Bridge {
	nothing := func() error { return nil }

	return newBridge(input, io.NopCloser(replies), new(bridgeDiagnostics), nothing, nothing)
}

func TestALostWatchIsAskedOnce(t *testing.T) {
	t.Parallel()

	b, input := scriptedBridge("{\"id\":1,\"ok\":false,\"error\":\"0x802A0002: Shutdown was already called\"}\n")
	d := &Device{bridge: b}

	for range 2 {
		if _, err := d.Read(t.Context(), "GARMIN/test.txt"); !errors.Is(err, device.ErrDisconnected) || input.writes != 1 {
			t.Fatalf("read = %v after %d requests", err, input.writes)
		}
	}
}

const busyReply = `{"id":%d,"ok":false,"error":"The requested resource is in use. (Exception from HRESULT: 0x800700AA)"}` + "\n"

// alwaysBusy answers every request that way, in the order of their IDs.
type alwaysBusy struct{ answered int }

func (r *alwaysBusy) Read(p []byte) (int, error) {
	r.answered++
	return copy(p, fmt.Sprintf(busyReply, r.answered)), nil
}

func alwaysBusyBridge(t *testing.T) *Bridge {
	t.Helper()

	b := bridgeOver(&bridgeInput{}, &alwaysBusy{})

	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	})

	return b
}

func TestABusyWatchIsAskedAgainUntilItIsFree(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b, input := scriptedBridge(fmt.Sprintf(busyReply, 1) + fmt.Sprintf(busyReply, 2) + `{"id":3,"ok":true,"b64":"aGk="}` + "\n")
		started := time.Now()

		data, err := (&Device{bridge: b}).Read(t.Context(), "GARMIN/test.txt")
		if err != nil || string(data) != "hi" || input.writes != 3 || time.Since(started) != 2*busyPause {
			t.Fatalf("read %q, %v after %d requests in %v", data, err, input.writes, time.Since(started))
		}
	})
}

func TestABusyWatchIsReportedAfterAWhile(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := alwaysBusyBridge(t)
		started := time.Now()

		_, err := (&Device{bridge: b}).Read(t.Context(), "GARMIN/test.txt")
		if want := "watch is busy: The requested resource is in use. (Exception from HRESULT: 0x800700AA)"; !errors.Is(err, device.ErrBusy) || err.Error() != want || time.Since(started) != busyLimit {
			t.Fatalf("read = %v after %v", err, time.Since(started))
		}
	})
}

func TestACallerWhoLeavesDoesNotWaitForABusyWatch(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := alwaysBusyBridge(t)

		ctx, leave := context.WithTimeout(t.Context(), busyPause/2)
		defer leave()

		started := time.Now()

		_, err := (&Device{bridge: b}).Read(ctx, "GARMIN/test.txt")
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, device.ErrBusy) || time.Since(started) != busyPause/2 || b.closed.Load() {
			t.Fatalf("read = %v after %v, closed=%t", err, time.Since(started), b.closed.Load())
		}
	})
}

func TestAClosedDeviceAsksNothing(t *testing.T) {
	t.Parallel()

	b, input := scriptedBridge("{\"id\":1,\"ok\":true}\n")
	d := &Device{bridge: b}

	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := d.Read(t.Context(), "GARMIN/test.txt"); !errors.Is(err, device.ErrDisconnected) || input.writes != 0 {
		t.Fatalf("read = %v after %d requests", err, input.writes)
	}
}

func TestBridgeRejectsBeforeIOWithoutBreakingSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		req  map[string]any
		stop bool
		want error
	}{
		{name: "cancelled before write", req: pathReq("read", "GARMIN/test.txt"), stop: true, want: context.Canceled},
		{name: "invalid path", req: pathReq("read", "GARMIN/../test.txt"), want: device.ErrInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			b, input := scriptedBridge("{\"id\":1,\"ok\":true}\n")

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.stop {
				cancel()
			}

			if _, err := b.call(ctx, tt.req); !errors.Is(err, tt.want) || errors.Is(err, device.ErrDisconnected) || b.closed.Load() || input.writes != 0 {
				t.Fatalf("rejection: %v, closed=%t, writes=%d", err, b.closed.Load(), input.writes)
			}

			if _, err := b.call(t.Context(), pathReq("read", "GARMIN/test.txt")); err != nil {
				t.Fatalf("session unusable after pre-I/O rejection: %v", err)
			}
		})
	}
}

func TestBridgeBrokenResponseIsDisconnectedWithoutPayload(t *testing.T) {
	t.Parallel()

	for _, reply := range []string{"", "{\"b64\":\"secret-file-content\"\n"} {
		t.Run(reply, func(t *testing.T) {
			t.Parallel()

			b, _ := scriptedBridge(reply)
			if _, err := b.call(t.Context(), pathReq("read", "GARMIN/test.txt")); !errors.Is(err, device.ErrDisconnected) || strings.Contains(err.Error(), "secret-file-content") {
				t.Fatalf("broken response = %v", err)
			}
		})
	}
}

func TestRemoteErrorClassification(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		message  string
		notFound bool
		want     error
		never    error
	}{
		{name: "bridge reports absence", message: "GARMIN/test.txt", notFound: true, want: device.ErrNotFound},
		{name: "absence is not a disconnect", message: "GARMIN/test.txt", notFound: true, never: device.ErrDisconnected},
		{name: "busy", message: "0x800700AA: processing another operation", want: device.ErrBusy},
		{name: "unplug before a block of a write", message: "A device which does not exist was specified. (Exception from HRESULT: 0x800701B1)", want: device.ErrDisconnected},
		{name: "unplug during a block of a write", message: "The I/O operation has been aborted because of either a thread exit or an application request. (Exception from HRESULT: 0x800703E3)", want: device.ErrDisconnected},
		{name: "unplug", message: "0x8007048F: device not found", want: device.ErrDisconnected},
		{name: "unplug is not absence", message: "0x8007048F: device not found", never: device.ErrNotFound},
		{name: "ordinary error mentioning bridge", message: "invalid application bridge label", never: device.ErrDisconnected},
		{name: "failure whose text mentions not found", message: "Element not found. (Exception from HRESULT: 0x80070490)", never: device.ErrNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := remoteError(pathReq("read", "GARMIN/test.txt"), &response{Error: tt.message, NotFound: tt.notFound})
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("classification = %v, want %v", err, tt.want)
			}

			if tt.never != nil && errors.Is(err, tt.never) {
				t.Fatalf("classification = %v, must not be %v", err, tt.never)
			}
		})
	}
}

func TestAFailureNamesWhatWasAskedFor(t *testing.T) {
	t.Parallel()

	const refusal = "Error HRESULT E_FAIL has been returned from a call to a COM component."

	for name, tt := range map[string]struct {
		req  map[string]any
		resp response
		want string
	}{
		"a file the watch refuses":  {req: pathReq("write", "Music/notes.txt"), resp: response{Error: refusal}, want: "write Music/notes.txt: " + refusal},
		"a raw operation":           {req: map[string]any{"op": "mtpread"}, resp: response{Error: refusal}, want: refusal},
		"the root of the storage":   {req: pathReq("list", ""), resp: response{Error: refusal}, want: refusal},
		"a file that is missing":    {req: pathReq("stat", "GARMIN/a.txt"), resp: response{Error: "GARMIN/a.txt", NotFound: true}, want: "stat GARMIN/a.txt: not found"},
		"a folder that is missing":  {req: pathReq("read", "GARMIN/Text/a.txt"), resp: response{Error: "GARMIN/Text", NotFound: true}, want: "read GARMIN/Text/a.txt: not found: GARMIN/Text"},
		"a device that is missing":  {req: map[string]any{"op": "open"}, resp: response{Error: "The system cannot find the file specified. (Exception from HRESULT: 0x80070002)", NotFound: true}, want: "not found: The system cannot find the file specified. (Exception from HRESULT: 0x80070002)"},
		"a watch that is no longer": {req: pathReq("read", "GARMIN/a.txt"), resp: response{Error: "0x802A0002"}, want: "watch disconnected: 0x802A0002"},
	} {
		if err := remoteError(tt.req, &tt.resp); err.Error() != tt.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBridgeAbsenceComesFromItsFlagNotItsText(t *testing.T) {
	t.Parallel()

	flagged, _ := scriptedBridge("{\"id\":1,\"ok\":false,\"error\":\"GARMIN/test.txt is missing\",\"notFound\":true}\n")
	if _, err := flagged.call(t.Context(), pathReq("read", "GARMIN/test.txt")); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("flagged absence = %v", err)
	}

	unflagged, _ := scriptedBridge("{\"id\":1,\"ok\":false,\"error\":\"storage object not found while reading\"}\n")
	if _, err := unflagged.call(t.Context(), pathReq("read", "GARMIN/test.txt")); err == nil || errors.Is(err, device.ErrNotFound) {
		t.Fatalf("failure reported as absence: %v", err)
	}
}

// lateCancelContext reports cancellation from its nth Err call on, as a context
// cancelled while the caller waits for the bridge lock does.
type lateCancelContext struct{ calls, live int }

func (*lateCancelContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (*lateCancelContext) Done() <-chan struct{}       { return nil }
func (*lateCancelContext) Value(any) any               { return nil }

func (c *lateCancelContext) Err() error {
	c.calls++
	if c.calls > c.live {
		return context.Canceled
	}

	return nil
}

func TestBridgeCallCancelledWhileWaitingWritesNothing(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		live   int
		nextID int
	}{
		{name: "cancelled before the lock is acquired", live: 1},
		{name: "cancelled while the request is encoded", live: 2, nextID: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			b, input := scriptedBridge(fmt.Sprintf("{\"id\":%d,\"ok\":true}\n", tt.nextID+1))
			ctx := &lateCancelContext{live: tt.live}

			if _, err := b.call(ctx, pathReq("read", "GARMIN/test.txt")); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled call = %v", err)
			}

			if input.writes != 0 || b.nextID != tt.nextID {
				t.Fatalf("cancelled call reached the bridge: writes=%d nextID=%d", input.writes, b.nextID)
			}

			if _, err := b.call(t.Context(), pathReq("read", "GARMIN/test.txt")); err != nil {
				t.Fatalf("bridge unusable after a cancelled call: %v", err)
			}
		})
	}
}

func TestBridgeCancelledAfterWriteIsDisconnected(t *testing.T) {
	t.Parallel()

	reader, writer := io.Pipe()

	t.Cleanup(func() { _ = writer.Close() })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	b := newBridge(cancelInput{cancel: cancel}, reader, new(bridgeDiagnostics), reader.Close, func() error { return nil })
	if _, err := b.call(ctx, pathReq("read", "GARMIN/test.txt")); !errors.Is(err, context.Canceled) || !errors.Is(err, device.ErrDisconnected) {
		t.Fatalf("in-flight cancellation = %v", err)
	}
}

// So it does not matter in which encoding PowerShell reads its input.
func TestRequestsAreASCII(t *testing.T) {
	t.Parallel()

	b, input := scriptedBridge("{\"id\":1,\"ok\":true}\n")
	d := &Device{bridge: b}

	const path = "GARMIN/Музыка 😀.mp3"
	if err := d.Write(t.Context(), path, []byte("data")); err != nil {
		t.Fatal(err)
	}

	if bytes.ContainsFunc(input.Bytes(), func(r rune) bool { return r >= utf8.RuneSelf }) {
		t.Fatalf("sent %q", input.String())
	}

	var req struct{ Path, B64 string }
	if err := json.Unmarshal(input.Bytes(), &req); err != nil || req.Path != path || req.B64 != "ZGF0YQ==" {
		t.Fatalf("request = %+v, %v", req, err)
	}
}

type cancelInput struct{ cancel context.CancelFunc }

func (w cancelInput) Write(data []byte) (int, error) { w.cancel(); return len(data), nil }
func (cancelInput) Close() error                     { return nil }

func TestPick(t *testing.T) {
	t.Parallel()

	const iface = "{6ac27878-a6fa-4155-ba85-f98f491d4f33}"

	watch := device.Info{ID: `\\?\usb#vid_091e&pid_514a#0000e4f9adae#` + iface, Name: "vívoactive 5", Manufacturer: "Garmin"}
	// A USB drive: Windows lists mass storage through the same API.
	ssd := device.Info{ID: `\\?\swd#wpdbusenum#{4f2da7fb-bd09-11f1-bd01-34fd70d7c8b8}#0000000000100000#` + iface, Name: "Ubuntu", Manufacturer: "TUF"}
	phone := device.Info{ID: `\\?\usb#vid_18d1&pid_4ee1#1234#` + iface, Name: "Pixel", Manufacturer: "Google"}
	unnamed := device.Info{ID: `\\?\usb#VID_091E&PID_514A#0000#` + iface, Name: "MTP Device"}

	tests := []struct {
		name    string
		devices []device.Info
		id      string
		want    string // ID of the chosen device
		wantErr string // part of the error text
	}{
		{name: "nothing connected", wantErr: "no portable device connected"},
		{name: "nothing connected, explicit id", id: watch.ID, wantErr: "no portable device connected"},
		{name: "watch alone", devices: []device.Info{watch}, want: watch.ID},
		{name: "usb drive alone is not the watch", devices: []device.Info{ssd}, wantErr: "no Garmin device among 1 portable device(s): Ubuntu (TUF)"},
		{name: "phone and drive, no watch", devices: []device.Info{phone, ssd}, wantErr: "among 2 portable device(s): Pixel (Google), Ubuntu (TUF)"},
		{name: "watch after other devices", devices: []device.Info{ssd, phone, watch}, want: watch.ID},
		{name: "garmin by usb vendor id only", devices: []device.Info{ssd, unnamed}, want: unnamed.ID},
		{name: "explicit id wins over the watch", devices: []device.Info{watch, ssd}, id: ssd.ID, want: ssd.ID},
		{name: "explicit id missing", devices: []device.Info{watch}, id: "nope", wantErr: `device "nope" not found among 1 portable devices`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := pick(tt.devices, tt.id)
			if err != nil {
				if tt.wantErr == "" || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("pick() error = %v, want %q", err, tt.wantErr)
				}

				return
			}

			if tt.wantErr != "" {
				t.Fatalf("pick() = %q, want error %q", got.ID, tt.wantErr)
			}

			if got.ID != tt.want {
				t.Errorf("pick() = %q, want %q", got.ID, tt.want)
			}
		})
	}
}

func TestTrimInfo(t *testing.T) {
	t.Parallel()

	got := trimInfo([]device.Info{
		{ID: ` \\?\swd#wpdbusenum#x `, Name: "Ubuntu ", Manufacturer: "TUF     ", Description: " Ubuntu\t"},
		{ID: "watch", Name: "vívoactive 5", Manufacturer: "Garmin"},
	})

	want := []device.Info{
		{ID: ` \\?\swd#wpdbusenum#x `, Name: "Ubuntu", Manufacturer: "TUF", Description: "Ubuntu"},
		{ID: "watch", Name: "vívoactive 5", Manufacturer: "Garmin"},
	}

	if !slices.Equal(got, want) {
		t.Errorf("trimInfo() = %q, want %q", got, want)
	}
}

func TestBridgeReplyBeforeCancellationIsSuccess(t *testing.T) {
	t.Parallel()

	b, input := scriptedBridge("{\"id\":1,\"ok\":true}\n{\"id\":2,\"ok\":true}\n")
	// Live through admission; cancelled once the request is on the pipe.
	ctx := &lateCancelContext{live: 3}

	if _, err := b.call(ctx, pathReq("delete", "GARMIN/NewFiles/a.fit")); err != nil {
		t.Fatalf("answered request reported as failed: %v", err)
	}

	if b.closed.Load() {
		t.Fatal("cancellation after the reply stopped the bridge")
	}

	if _, err := b.call(t.Context(), pathReq("stat", "GARMIN")); err != nil || input.writes != 2 {
		t.Fatalf("bridge unusable after an answered request: %v, writes=%d", err, input.writes)
	}
}

func TestWriteFinishesAfterCallerCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	b := bridgeOver(cancelInput{cancel: cancel}, strings.NewReader("{\"id\":1,\"ok\":true}\n"))
	d := &Device{bridge: b}

	if err := d.Write(ctx, "GARMIN/Music/book.mp3", []byte("audio")); err != nil {
		t.Fatalf("admitted write interrupted by caller: %v", err)
	}

	if b.closed.Load() {
		t.Fatal("caller cancellation stopped the bridge during a write")
	}

	cancelled, stop := context.WithCancel(t.Context())
	stop()

	if err := d.Write(cancelled, "GARMIN/Music/book.mp3", []byte("audio")); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled write = %v", err)
	}
}

func mtpReply(id int, data []byte, params ...uint32) string {
	p, _ := json.Marshal(params)
	if params == nil {
		p = []byte("[]")
	}

	return fmt.Sprintf("{\"id\":%d,\"ok\":true,\"code\":%d,\"params\":%s,\"b64\":%q}\n", id, ptp.OK, p, base64.StdEncoding.EncodeToString(data))
}

func handleList(handles ...uint32) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(handles)))
	for _, h := range handles {
		b = binary.LittleEndian.AppendUint32(b, h)
	}

	return b
}
