package connect

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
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

func TestPullAcknowledgesCheckBackWithoutWriting(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	var acks atomic.Int32

	payload := fitFile(t, 39, 197)
	client := syncTestClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case deviceMessagesPath:
			return syncResponse(req, syncMessages()), nil
		case syntheticFilePath:
			return syncResponse(req, payload), nil
		case syntheticAckPath:
			acks.Add(1)
			return syncResponse(req, nil), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
	})

	files, err := PullTask{}.Run(t.Context(), NewCloud(watchsession.New(dev), client, Config{CacheDir: t.TempDir(), Claims: new(MessageClaims)}), nil)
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
