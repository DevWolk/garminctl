package cli

import (
	"bytes"
	"context"
	"encoding/hex"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// diagnosticDevice keeps hidden files by path and answers raw operations.
type diagnosticDevice struct {
	device.Device
	files  map[string][]byte
	lost   int  // bytes that a read leaves out
	sealed bool // a read gives other bytes than were written, as in the app folder
	trace  []string
	opcode uint32
	params []uint32
}

func (d *diagnosticDevice) ListHidden(_ context.Context, dir string) ([]device.Entry, error) {
	d.trace = append(d.trace, "list "+dir)

	entries := []device.Entry{{Name: "MAIL", Dir: true}}
	for name, data := range d.files {
		entries = append(entries, device.Entry{Name: path.Base(name), Size: int64(len(data))})
	}

	return entries, nil
}

func (d *diagnosticDevice) WriteHidden(_ context.Context, dir, name string, data []byte) error {
	d.trace = append(d.trace, "write "+dir+"/"+name)
	d.files[dir+"/"+name] = bytes.Clone(data)

	return nil
}

func (d *diagnosticDevice) ReadHidden(_ context.Context, dir, name string) ([]byte, error) {
	d.trace = append(d.trace, "read "+dir+"/"+name)

	data := bytes.Clone(d.files[dir+"/"+name])[d.lost:]
	if d.sealed {
		slices.Reverse(data)
	}

	return data, nil
}

func (d *diagnosticDevice) DeleteHidden(_ context.Context, dir, name string) error {
	d.trace = append(d.trace, "delete "+dir+"/"+name)
	delete(d.files, dir+"/"+name)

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

	return &Commands{Out: clix.NewPrinter(out), ErrOut: clix.NewPrinter(new(bytes.Buffer)), Manager: manager}, out
}

func TestHiddenListsAFolderAndTestsWriting(t *testing.T) {
	t.Parallel()

	const folder, test = "GARMIN/APPS/MEDIA", "GARMIN/APPS/MEDIA/GCTLTEST.TMP"

	writeTest := []string{"hidden", "-write-test", folder}

	for name, tt := range map[string]struct {
		args   []string
		sealed bool
		trace  []string
		report string // on standard error
	}{
		"list": {args: []string{"hidden", folder}, trace: []string{"list " + folder}},
		"write test": {
			args:   writeTest,
			trace:  []string{"write " + test, "read " + test, "delete " + test, "list " + folder},
			report: "a temporary file was written, read back and deleted\n",
		},
		"write test in the app folder of a watch": {
			args:   writeTest,
			sealed: true,
			trace:  []string{"write " + test, "read " + test, "delete " + test, "list " + folder},
			report: "a temporary file was written, read back and deleted\nthe watch gave back other bytes than were written\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			d := &diagnosticDevice{files: map[string][]byte{folder + "/A.PRG": []byte("123456789")}, sealed: tt.sealed}
			c, out := overDevice(t, d)

			var report bytes.Buffer

			c.ErrOut = clix.NewPrinter(&report)

			if err := dispatch(t, c, tt.args...); err != nil {
				t.Fatal(err)
			}

			if want := "MAIL/     \nA.PRG  9  \n"; out.String() != want || report.String() != tt.report || !reflect.DeepEqual(d.trace, tt.trace) {
				t.Fatalf("printed %q and %q after %q", out, &report, d.trace)
			}
		})
	}
}

func TestHiddenWriteTestCountsWhatItReadsBack(t *testing.T) {
	t.Parallel()

	d := &diagnosticDevice{files: map[string][]byte{}, lost: 1}

	c, _ := overDevice(t, d)
	if err := dispatch(t, c, "hidden", "-write-test", "GARMIN"); err == nil || !strings.Contains(err.Error(), "1049 bytes came back for the 1050 written") || len(d.files) != 0 {
		t.Fatalf("error=%v, left %v", err, d.files)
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

// folderDevice is a folder of files, without the operations of a watch on USB.
type folderDevice struct{ device.Device }

func (folderDevice) Close() error { return nil }

func TestDiagnosticsNeedAWatchOnUSB(t *testing.T) {
	t.Parallel()

	c, _ := overDevice(t, folderDevice{})

	for command, tt := range map[string]struct{ argument, want string }{
		"hidden": {"GARMIN", "hidden needs a watch on USB"},
		"mtp":    {"1009", "mtp requires the Windows MTP bridge"},
	} {
		if err := dispatch(t, c, command, tt.argument); clix.ExitCode(err) != 1 || err.Error() != tt.want {
			t.Errorf("%s = %v", command, err)
		}
	}
}
