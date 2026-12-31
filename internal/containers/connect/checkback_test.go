package connect

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// fitFile builds a FIT file of fileType with one message mesg.
func fitFile(t *testing.T, fileType int, mesg uint16) []byte {
	t.Helper()

	b := fit.NewBuilder(21217, false)
	if err := b.Write(0, []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseEnum}}, map[uint8]any{0: fileType}); err != nil {
		t.Fatal(err)
	}

	if err := b.Write(mesg, []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseUint8}}, map[uint8]any{0: 1}); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

func TestIsCheckBack(t *testing.T) {
	t.Parallel()

	if !isCheckBack(fitFile(t, 39, 197)) {
		t.Fatal("a type-39 file with message 197 was not recognised")
	}

	for name, data := range map[string][]byte{
		"settings change":     fitFile(t, 41, 197),
		"type 39 without 197": fitFile(t, 39, 2),
		"not FIT":             []byte("synthetic payload"),
	} {
		if isCheckBack(data) {
			t.Errorf("%s recognised as check_back", name)
		}
	}
}

func TestAnAppFileGoesToTheAppFolder(t *testing.T) {
	t.Parallel()

	for _, fileType := range []string{"PRG", "brain"} {
		var message DeviceMessage

		message.MetaData.FileType = fileType

		if got := targetFor(new(deviceinfo.DeviceXML), message); path.Dir(got) != apps.AppFolder || path.Ext(got) != ".PRG" {
			t.Errorf("a %s file goes to %q", fileType, got)
		}
	}
}

// checkBackClient has one check_back file in the queue.
func checkBackClient(t *testing.T, acknowledge syncTransport) *gc.Client {
	t.Helper()

	payload := fitFile(t, 39, 197)

	return syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case syntheticFilePath:
			return syncResponse(req, payload), nil
		case syntheticAckPath:
			return acknowledge(req)
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
	})
}

func TestPullAcknowledgesCheckBackWithoutWriting(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	var acks atomic.Int32

	client := checkBackClient(t, func(req *http.Request) (*http.Response, error) {
		acks.Add(1)
		return syncResponse(req, nil), nil
	})

	files, err := PullTask{}.Run(t.Context(), cloudOn(t, dev, client, Config{CacheDir: t.TempDir(), Deliveries: NewDeliveries()}), quiet)
	if err != nil {
		t.Fatal(err)
	}

	written, _ := os.ReadDir(filepath.Join(root, "GARMIN", "NewFiles"))
	if len(files) != 1 || files[0].Skipped == "" || files[0].Path != "" || acks.Load() != 1 || len(written) != 0 {
		t.Fatalf("pulled=%+v acks=%d written=%d", files, acks.Load(), len(written))
	}

	if n, failure := Written(files); n != 0 || failure != "" {
		t.Fatalf("Written = %d %q", n, failure)
	}
}

func TestCheckBackThatCannotBeAcknowledgedIsNamed(t *testing.T) {
	t.Parallel()

	client := checkBackClient(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("connection reset") })

	files, err := PullTask{}.Run(t.Context(), cloudOn(t, &queueWatch{}, client, Config{}), quiet)
	if err != nil || len(files) != 1 || !strings.HasPrefix(files[0].Error, "not written, and Connect was not told: ") {
		t.Fatalf("pulled %+v, %v", files, err)
	}
}
