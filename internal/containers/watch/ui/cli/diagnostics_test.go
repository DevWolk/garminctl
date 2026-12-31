package cli

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type diagnosticDevice struct {
	device.Device
	trace  []string
	data   []byte
	opcode uint32
	params []uint32
}

func (d *diagnosticDevice) Handles(_ context.Context, path string) (uint32, uint32, error) {
	d.trace = append(d.trace, "handles:"+path)
	return 0x11, 0x22, nil
}

func (d *diagnosticDevice) FindChild(_ context.Context, _, parent uint32, name string) (device.MTPObject, bool, error) {
	d.trace = append(d.trace, fmt.Sprintf("find:%x:%s", parent, name))
	if name == "GCTLTEST.TMP" {
		return device.MTPObject{Handle: 0x99, Name: name, Size: uint32(len(d.data))}, d.data != nil, nil
	}

	return device.MTPObject{Handle: parent + 0x11, Name: name, Format: 0x3001}, true, nil
}

func (d *diagnosticDevice) AllChildren(_ context.Context, _, parent uint32) ([]device.MTPObject, error) {
	d.trace = append(d.trace, fmt.Sprintf("children:%x", parent))
	return []device.MTPObject{{Handle: 0x55, Name: "hidden.PRG", Format: 0x3000, Size: 9}}, nil
}

func (d *diagnosticDevice) SendFile(_ context.Context, _, parent uint32, name string, data []byte) (uint32, error) {
	d.trace = append(d.trace, fmt.Sprintf("send:%x:%s", parent, name))
	d.data = bytes.Clone(data)

	return 0x99, nil
}

func (d *diagnosticDevice) ReadHandle(_ context.Context, handle uint32) ([]byte, error) {
	d.trace = append(d.trace, fmt.Sprintf("read:%x", handle))
	return bytes.Clone(d.data), nil
}

func (d *diagnosticDevice) DeleteHandle(_ context.Context, handle uint32) error {
	d.trace = append(d.trace, fmt.Sprintf("delete:%x", handle))
	d.data = nil

	return nil
}

func (d *diagnosticDevice) MtpRead(_ context.Context, opcode uint32, params []uint32) ([]byte, uint32, []uint32, error) {
	d.opcode, d.params = opcode, params
	return []byte{0xaa}, 0x2001, []uint32{7}, nil
}

func (*diagnosticDevice) Close() error { return nil }

// overDevice returns the commands over dev and what they print.
func overDevice(t *testing.T, dev device.Device) (*Commands, *bytes.Buffer) {
	t.Helper()

	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })

	t.Cleanup(func() {
		if err := manager.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	out := new(bytes.Buffer)

	return &Commands{Out: clix.NewPrinter(out), Manager: manager}, out
}

func TestHiddenUsesOptionalDiagnostics(t *testing.T) {
	t.Parallel()

	d := &diagnosticDevice{}

	c, out := overDevice(t, d)
	if err := dispatch(t, c, "hidden", "GARMIN/APPS/MEDIA"); err != nil {
		t.Fatal(err)
	}

	const want = "GARMIN/APPS/MEDIA: storage 0x00000011 handle 0x00000044\n  0x00000055  hidden.PRG               file 9\n"
	if out.String() != want {
		t.Fatalf("hidden output = %q", out.String())
	}

	wantTrace := []string{"handles:GARMIN", "find:22:APPS", "find:33:MEDIA", "children:44"}
	if !reflect.DeepEqual(d.trace, wantTrace) {
		t.Fatalf("hidden trace = %q", d.trace)
	}
}

func TestHiddenWriteDiagnosticsUseTheSameHandles(t *testing.T) {
	t.Parallel()

	d := &diagnosticDevice{}

	c, _ := overDevice(t, d)
	if err := dispatch(t, c, "hidden", "-write-test", "GARMIN/APPS/MEDIA"); err != nil {
		t.Fatal(err)
	}

	want := []string{"handles:GARMIN", "find:22:APPS", "find:33:MEDIA", "children:44", "find:44:GCTLTEST.TMP", "send:44:GCTLTEST.TMP", "find:44:GCTLTEST.TMP", "read:99", "delete:99", "find:44:GCTLTEST.TMP"}
	if !reflect.DeepEqual(d.trace, want) || d.data != nil {
		t.Fatalf("write/read/delete diagnostics trace=%q remaining=%q", d.trace, d.data)
	}
}

func TestMTPUsesOptionalReader(t *testing.T) {
	t.Parallel()

	d := &diagnosticDevice{}

	c, out := overDevice(t, d)
	if err := dispatch(t, c, "mtp", "0x1009", "AB"); err != nil {
		t.Fatal(err)
	}

	want := "response 0x2001 params [7], 1 bytes\n" + hex.Dump([]byte{0xaa})
	if d.opcode != 0x1009 || !reflect.DeepEqual(d.params, []uint32{0xab}) || out.String() != want {
		t.Fatalf("raw read opcode=%x params=%x output=%q", d.opcode, d.params, out.String())
	}
}

type hiddenOnlyDevice struct{ device.Device }

func (*hiddenOnlyDevice) ListHidden(context.Context, string) ([]device.Entry, error) {
	return nil, errors.New("ordinary hidden listing is not handle diagnostics")
}

func (*hiddenOnlyDevice) WriteHidden(context.Context, string, string, []byte) error {
	return errors.New("unsupported test write")
}

func (*hiddenOnlyDevice) DeleteHidden(context.Context, string, string) error {
	return errors.New("unsupported test delete")
}

var _ device.HiddenFS = (*hiddenOnlyDevice)(nil)

func (*hiddenOnlyDevice) Close() error { return nil }

func TestHiddenFSDoesNotAdvertiseRawDiagnostics(t *testing.T) {
	t.Parallel()

	c, _ := overDevice(t, &hiddenOnlyDevice{})

	for command, argument := range map[string]string{"hidden": "GARMIN", "mtp": "1009"} {
		if err := dispatch(t, c, command, argument); clix.ExitCode(err) != 1 || err.Error() != command+" requires the Windows MTP bridge" {
			t.Errorf("%s = %v", command, err)
		}
	}
}
