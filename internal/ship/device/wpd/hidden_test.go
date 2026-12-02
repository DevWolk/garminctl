package wpd

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

const garminObjectReply = "{\"id\":1,\"ok\":true,\"objectId\":\"o10\",\"storage\":\"s10001\"}\n"

// objectInfo is a GetObjectInfo dataset for a file, or a folder when dir.
func objectInfo(t *testing.T, parent uint32, name string, size uint32, dir bool) []byte {
	t.Helper()

	b, err := objectInfoDataset(0x10001, parent, name, size)
	if err != nil {
		t.Fatal(err)
	}

	if dir {
		binary.LittleEndian.PutUint16(b[4:], 0x3001)
	}

	return b
}

func TestReadHiddenWalksHiddenFolders(t *testing.T) {
	t.Parallel()

	content := []byte{0x2a, 0x12, 0xa0, 0x02}
	b, input := scriptedBridge(garminObjectReply +
		mtpReply(2, handleList(0x20)) + // GetObjectHandles of GARMIN
		mtpReply(3, objectInfo(t, 0x10, "RemoteSW", 0, true)) +
		mtpReply(4, handleList(0x20)) + // 0x9002 of GARMIN: the same folder
		mtpReply(5, handleList()) + // GetObjectHandles of RemoteSW: the file is hidden
		mtpReply(6, handleList(0x30)) + // 0x9002 of RemoteSW
		mtpReply(7, objectInfo(t, 0x20, "CPE.BIN", 4, false)) +
		mtpReply(8, content)) // GetObject
	d := &Device{bridge: b}

	got, err := d.ReadHidden(t.Context(), "GARMIN/RemoteSW", "cpe.bin")
	if err != nil || string(got) != string(content) || input.writes != 8 {
		t.Fatalf("read = %x, %v after %d requests", got, err, input.writes)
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
