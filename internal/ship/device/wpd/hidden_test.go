package wpd

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/device/ptp"
)

const garminObjectReply = "{\"id\":1,\"ok\":true,\"objectId\":\"o10\",\"storage\":\"s10001\"}\n"

// objectInfo is a GetObjectInfo dataset for a file, or a folder when dir.
func objectInfo(name string, size uint32, dir bool) []byte {
	fixed := make([]byte, 52)
	binary.LittleEndian.PutUint32(fixed[8:], size)

	if dir {
		binary.LittleEndian.PutUint16(fixed[4:], 0x3001)
	}

	b := slices.Concat(fixed, []byte{byte(len(name) + 1)})
	for _, unit := range append(utf16.Encode([]rune(name)), 0) {
		b = binary.LittleEndian.AppendUint16(b, unit)
	}

	return b
}

// asked names the requests that the bridge got.
func asked(t *testing.T, input *bridgeInput) []string {
	t.Helper()

	var out []string

	for line := range strings.Lines(input.String()) {
		var req struct {
			Op     string
			Opcode uint32
			Params []uint32
			B64    *string
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			t.Fatal(err)
		}

		name := req.Op
		if req.Opcode != 0 {
			data, _ := json.Marshal(req.Params)
			name += " " + fmt.Sprintf("%04X", req.Opcode) + " " + string(data)
		}

		if req.B64 != nil {
			name += " with data"
		}

		out = append(out, name)
	}

	return out
}

func TestHiddenFilesGoThroughRawOperations(t *testing.T) {
	t.Parallel()

	b, input := scriptedBridge(garminObjectReply +
		mtpReply(2, handleList(0x20)) + mtpReply(3, handleList(0x20)) + mtpReply(4, objectInfo("RemoteSW", 0, true)) +
		mtpReply(5, handleList()) + mtpReply(6, handleList(0x30)) + mtpReply(7, objectInfo("GPE.bin", 4, false)) +
		mtpReply(8, nil) + mtpReply(9, nil, 0x10001, 0x20, 0x31) + mtpReply(10, nil) + mtpReply(11, objectInfo("GPE.bin", 5, false)))
	d := &Device{bridge: b}

	if err := d.WriteHidden(t.Context(), "GARMIN/RemoteSW", "gpe.bin", []byte("fresh")); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"find",
		"mtpread 1007 [65537,0,16]", "mtpread 9002 [65537,16]", "mtpread 1008 [32]",
		"mtpread 1007 [65537,0,32]", "mtpread 9002 [65537,32]", "mtpread 1008 [48]",
		"mtpnodata 100B [48,0]", "mtpwrite 100C [65537,32] with data", "mtpwrite 100D [] with data", "mtpread 1008 [49]",
	}
	if got := asked(t, input); !slices.Equal(got, want) {
		t.Fatalf("requests = %q", got)
	}

	if content := base64.StdEncoding.EncodeToString([]byte("fresh")); !strings.Contains(input.String(), `"b64":"`+content+`"`) {
		t.Fatalf("the content was not sent: %s", input)
	}
}

func TestHiddenFilesAreListedReadAndDeletedThroughTheBridge(t *testing.T) {
	t.Parallel()

	// Only Garmin's own operation names the file.
	lookup := garminObjectReply + mtpReply(2, handleList()) + mtpReply(3, handleList(0x30)) + mtpReply(4, objectInfo("GPE.bin", 4, false))

	listing, _ := scriptedBridge(lookup)
	if entries, err := (&Device{bridge: listing}).ListHidden(t.Context(), "GARMIN"); err != nil || !slices.Equal(entries, []device.Entry{{Name: "GPE.bin", Size: 4}}) {
		t.Errorf("list = %v, %v", entries, err)
	}

	reading, _ := scriptedBridge(lookup + mtpReply(5, []byte("data")))
	if data, err := (&Device{bridge: reading}).ReadHidden(t.Context(), "GARMIN", "GPE.bin"); err != nil || string(data) != "data" {
		t.Errorf("read = %q, %v", data, err)
	}

	deleting, input := scriptedBridge(lookup + mtpReply(5, nil))
	if err := (&Device{bridge: deleting}).DeleteHidden(t.Context(), "GARMIN", "GPE.bin"); err != nil || !slices.Contains(asked(t, input), "mtpnodata 100B [48,0]") {
		t.Errorf("delete = %v after %q", err, asked(t, input))
	}
}

func TestRawAnswerOtherThanOKIsAnError(t *testing.T) {
	t.Parallel()

	b, input := scriptedBridge(garminObjectReply + "{\"id\":2,\"ok\":true,\"code\":8194}\n")
	d := &Device{bridge: b}

	_, err := d.Storage(t.Context())
	if want := (ptp.Error{Op: ptp.OpGetStorageInfo, Code: 0x2002}); !errors.Is(err, want) || input.writes != 2 {
		t.Fatalf("storage = %v after %d requests", err, input.writes)
	}
}

// An empty name must not stand for the folder itself.
func TestAHiddenNameStaysInItsFolder(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"", ".", "..", "a/b"} {
		b, input := scriptedBridge(garminObjectReply)
		d := &Device{bridge: b}

		if err := d.DeleteHidden(t.Context(), "GARMIN", name); !errors.Is(err, device.ErrInvalidArgument) || input.writes != 1 {
			t.Errorf("delete %q = %v after %d requests", name, err, input.writes)
		}
	}
}

func TestReadHiddenReportsAMissingFile(t *testing.T) {
	t.Parallel()

	b, _ := scriptedBridge(garminObjectReply + mtpReply(2, handleList()) + mtpReply(3, handleList()))
	d := &Device{bridge: b}

	if _, err := d.ReadHidden(t.Context(), "GARMIN", "GPE.bin"); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
}
