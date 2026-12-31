package ptp

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

const (
	apps, media, old, next = 2, 3, 4, 99
	newApp, oldApp         = "NEW.PRG", "OLD.PRG"
)

type file struct {
	name        string
	parent      uint32
	dir, hidden bool
	data        []byte
}

// watch is a storage with the hidden folder Apps/Media. It records the operations
// it gets and may refuse some.
type watch struct {
	files  map[uint32]file
	ops    []uint16
	refuse map[uint16]error
	onOp   func(op uint16)
	short  bool // it loses the last byte of a new file
	cut    bool // and of Garmin's listing
}

func newWatch() *watch {
	return &watch{files: map[uint32]file{
		apps:  {name: "Apps", parent: 1, dir: true},
		media: {name: "Media", parent: apps, dir: true, hidden: true},
		old:   {name: oldApp, parent: media, hidden: true, data: []byte("old app")},
	}}
}

func (w *watch) storage() Storage { return Storage{ID: 0x10001, Transact: w.transact} }

func (w *watch) folder() Object {
	return Object{Handle: media, Name: "Media", Dir: true}
}

func numbers(values ...uint32) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(values)))
	for _, v := range values {
		b = binary.LittleEndian.AppendUint32(b, v)
	}

	return b
}

// listing answers a question for the objects of a folder.
func (w *watch) listing(op uint16, folder uint32) []byte {
	handles := slices.DeleteFunc(slices.Sorted(maps.Keys(w.files)), func(h uint32) bool {
		return w.files[h].parent != folder || w.files[h].hidden && op == OpGetObjectHandles
	})

	answer := numbers(handles...)
	if w.cut && op == OpGarminObjectIDs {
		answer = answer[:len(answer)-1]
	}

	return answer
}

func (w *watch) transact(ctx context.Context, op uint16, params []uint32, data []byte) ([]byte, []uint32, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	w.ops = append(w.ops, op)
	if w.onOp != nil {
		w.onOp(op)
	}

	if err := w.refuse[op]; err != nil {
		return nil, nil, err
	}

	switch op {
	case OpGetObjectHandles, OpGarminObjectIDs:
		return w.listing(op, params[len(params)-1]), nil, nil
	case OpGetObjectInfo:
		f := w.files[params[0]]
		info, err := encodeObject(0x10001, f.parent, f.name, len(f.data), f.dir)

		return info, nil, err
	case OpGetObject:
		return w.files[params[0]].data, nil, nil
	case OpDeleteObject:
		delete(w.files, params[0])
	case OpSendObjectInfo:
		object, err := parseObject(next, data)
		w.files[next] = file{name: object.Name, parent: params[1], dir: object.Dir, hidden: true}

		return nil, []uint32{params[0], params[1], next}, err
	case OpSendObject:
		if data == nil {
			return nil, nil, errors.New("the content of a file is missing")
		}

		f := w.files[next]
		f.data = slices.Clone(data)

		if w.short {
			f.data = f.data[:len(data)-1]
		}

		w.files[next] = f
	default:
		return nil, nil, fmt.Errorf("unexpected operation 0x%04X", op)
	}

	return nil, nil, nil
}

func TestStorageReachesHiddenFiles(t *testing.T) {
	t.Parallel()

	s := newWatch().storage()
	appsFolder := Object{Handle: apps, Name: "Apps", Dir: true}

	visible, err := s.List(t.Context(), appsFolder, false)
	if err != nil || len(visible) != 0 {
		t.Fatalf("ordinary listing = %v, %v", visible, err)
	}

	hidden, err := s.List(t.Context(), appsFolder, true)
	if err != nil || !slices.Equal(hidden, []device.Entry{{Name: "Media", Dir: true}}) {
		t.Fatalf("listing with hidden = %v, %v", hidden, err)
	}

	folder, err := s.Find(t.Context(), appsFolder, []string{"MEDIA"})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Write(t.Context(), folder, "old.prg", []byte("newer app")); err != nil {
		t.Fatal(err)
	}

	written, err := s.Find(t.Context(), folder, []string{oldApp})
	if err != nil || written.Handle != next {
		t.Fatalf("after the replacement = %+v, %v", written, err)
	}

	if data, err := s.Read(t.Context(), written); err != nil || string(data) != "newer app" {
		t.Fatalf("read = %q, %v", data, err)
	}

	if err := s.Delete(t.Context(), written); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Find(t.Context(), folder, []string{oldApp}); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("a deleted file = %v", err)
	}
}

// Once the old file goes, or the new one is announced, the caller cannot stop it.
func TestWriteIsCancelledOnlyBeforeItsFirstChange(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, file string
		leaveAt    uint16
		written    bool
	}{
		{name: "replacement, at the delete", file: oldApp, leaveAt: OpDeleteObject, written: true},
		{name: "new file, at its announcement", file: newApp, leaveAt: OpSendObjectInfo, written: true},
		{name: "replacement, at the last lookup", file: oldApp, leaveAt: OpGetObjectInfo},
		{name: "new file, at the last lookup", file: newApp, leaveAt: OpGetObjectInfo},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, leave := context.WithCancel(t.Context())
			defer leave()

			w := newWatch()
			w.onOp = func(op uint16) {
				if op == tt.leaveAt {
					leave()
				}
			}

			err := w.storage().Write(ctx, w.folder(), tt.file, []byte("new app"))
			if (err == nil) != tt.written || !tt.written && !errors.Is(err, context.Canceled) {
				t.Fatalf("write = %v", err)
			}

			if w.files[next].name == tt.file != tt.written || !tt.written && w.files[old].name == "" {
				t.Fatalf("files after the write = %+v", w.files)
			}
		})
	}
}

func TestWriteRefusesBeforeItChangesAnything(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"", "..", "a/b", `a\b`, "a\x00b", strings.Repeat("a", 255), "Folder"} {
		w := newWatch()
		w.files[5] = file{name: "Folder", parent: media, dir: true}

		if err := w.storage().Write(t.Context(), w.folder(), name, []byte("data")); !errors.Is(err, device.ErrInvalidArgument) || len(w.files) != 4 {
			t.Errorf("write %q = %v, files %v", name, err, w.files)
		}
	}
}

// Whoever cannot see the whole folder does not know whether a name is free.
func TestNothingChangesInAFolderThatCannotBeRead(t *testing.T) {
	t.Parallel()

	unknown := func(ops ...uint16) map[uint16]error {
		refuse := map[uint16]error{}
		for _, op := range ops {
			refuse[op] = Error{Op: op, Code: invalidHandle}
		}

		return refuse
	}

	for name, w := range map[string]*watch{
		"a listed object is gone": {refuse: unknown(OpGetObjectInfo)},
		"the folder is gone":      {refuse: unknown(OpGetObjectHandles, OpGarminObjectIDs)},
		"the listing is cut":      {cut: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w.files = newWatch().files
			s, folder := w.storage(), w.folder()

			_, listErr := s.List(t.Context(), folder, true)
			_, findErr := s.Find(t.Context(), folder, []string{oldApp})

			for what, err := range map[string]error{
				"list": listErr, "find": findErr,
				"write":       s.Write(t.Context(), folder, oldApp, []byte("new app")),
				"make folder": s.MakeFolder(t.Context(), folder, "New"),
			} {
				if err == nil || errors.Is(err, device.ErrNotFound) {
					t.Errorf("%s = %v", what, err)
				}
			}

			if len(w.files) != 3 || string(w.files[old].data) != "old app" {
				t.Errorf("the watch holds %v", w.files)
			}
		})
	}
}

func TestWriteSendsAnEmptyFile(t *testing.T) {
	t.Parallel()

	w := newWatch()
	if err := w.storage().Write(t.Context(), w.folder(), newApp, nil); err != nil || w.files[next].name != newApp {
		t.Fatalf("write = %v, files %v", err, w.files)
	}
}

func TestAFolderIsNoFile(t *testing.T) {
	t.Parallel()

	w := newWatch()
	s, file := w.storage(), Object{Handle: old, Name: oldApp}

	_, readErr := s.Read(t.Context(), w.folder())
	_, listErr := s.List(t.Context(), file, true)
	makeErr := s.MakeFolder(t.Context(), w.folder(), oldApp)

	if !errors.Is(readErr, device.ErrNotFound) || !errors.Is(listErr, device.ErrInvalidArgument) || !errors.Is(makeErr, device.ErrInvalidArgument) {
		t.Errorf("read = %v, list = %v, make = %v", readErr, listErr, makeErr)
	}

	if slices.Contains(w.ops, OpGetObject) || slices.Contains(w.ops, OpSendObjectInfo) {
		t.Errorf("operations = %x", w.ops)
	}
}

func TestMakeFolderOnce(t *testing.T) {
	t.Parallel()

	w := newWatch()
	for range 2 {
		if err := w.storage().MakeFolder(t.Context(), w.folder(), "Mail"); err != nil {
			t.Fatal(err)
		}
	}

	if made := w.files[next]; made.name != "Mail" || !made.dir || w.ops[len(w.ops)-1] == OpSendObjectInfo {
		t.Fatalf("files = %+v after operations %x", w.files, w.ops)
	}
}

// The watch names its objects, and a backup writes them under these names.
func TestListLeavesOutUnusableNames(t *testing.T) {
	t.Parallel()

	s := Storage{Transact: func(_ context.Context, op uint16, params []uint32, _ []byte) ([]byte, []uint32, error) {
		if op != OpGetObjectInfo {
			return numbers(1, 2), nil, nil
		}

		info, err := encodeObject(1, media, "A.PRG", 0, false)
		if params[0] == 2 {
			copy(info[53:], "/") // instead of the A
		}

		return info, nil, err
	}}

	entries, err := s.List(t.Context(), newWatch().folder(), true)
	if err != nil || !slices.Equal(entries, []device.Entry{{Name: "A.PRG"}}) {
		t.Fatalf("list = %v, %v", entries, err)
	}
}

func TestWriteNeedsTheHandleOfTheNewFile(t *testing.T) {
	t.Parallel()

	var sent bool

	s := Storage{Transact: func(_ context.Context, op uint16, _ []uint32, _ []byte) ([]byte, []uint32, error) {
		sent = sent || op == OpSendObject
		return nil, nil, nil
	}}

	if err := s.Write(t.Context(), newWatch().folder(), newApp, []byte("new app")); err == nil || sent {
		t.Fatalf("write = %v, content sent = %t", err, sent)
	}
}

func TestWriteLeavesNoHalfFile(t *testing.T) {
	t.Parallel()

	for name, w := range map[string]*watch{
		"refused content": {files: map[uint32]file{}, refuse: map[uint16]error{OpSendObject: Error{Op: OpSendObject, Code: 0x200C}}},
		"another size":    {files: map[uint32]file{}, short: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := w.storage().Write(t.Context(), w.folder(), newApp, []byte("new app")); err == nil || len(w.files) != 0 {
				t.Fatalf("write = %v, files %v", err, w.files)
			}
		})
	}
}

// The content has arrived. Without an answer about it the file stays.
func TestWriteKeepsAFileItCannotCheck(t *testing.T) {
	t.Parallel()

	w := newWatch()
	w.onOp = func(op uint16) {
		if op == OpSendObject {
			w.refuse = map[uint16]error{OpGetObjectInfo: device.ErrBusy}
		}
	}

	if err := w.storage().Write(t.Context(), w.folder(), oldApp, []byte("new app")); !errors.Is(err, device.ErrBusy) || string(w.files[next].data) != "new app" {
		t.Fatalf("write = %v, files %v", err, w.files)
	}
}

func TestAListingNeedsOneAnswer(t *testing.T) {
	t.Parallel()

	refused := func(op uint16) error { return Error{Op: op, Code: 0x2002} }

	for _, tt := range []struct {
		name             string
		ordinary, garmin error
		found            bool
		want             error
	}{
		{name: "both answer", found: true},
		{name: "a hidden folder is refused", ordinary: refused(OpGetObjectHandles), found: true},
		{name: "no Garmin operation", garmin: refused(OpGarminObjectIDs)},
		{name: "neither", ordinary: refused(OpGetObjectHandles), garmin: refused(OpGarminObjectIDs), want: refused(OpGetObjectHandles)},
		{name: "busy", ordinary: device.ErrBusy, want: device.ErrBusy},
		{name: "busy at the second", garmin: device.ErrBusy, want: device.ErrBusy},
		{name: "gone", garmin: device.ErrDisconnected, want: device.ErrDisconnected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := newWatch()
			w.refuse = map[uint16]error{OpGetObjectHandles: tt.ordinary, OpGarminObjectIDs: tt.garmin}

			entries, err := w.storage().List(t.Context(), w.folder(), true)
			if !errors.Is(err, tt.want) || len(entries) == 1 != tt.found {
				t.Fatalf("list = %v, %v", entries, err)
			}
		})
	}
}

func TestAnAnswerWithoutDataIsAnEmptyFolder(t *testing.T) {
	t.Parallel()

	s := Storage{Transact: func(context.Context, uint16, []uint32, []byte) ([]byte, []uint32, error) { return nil, nil, nil }}

	if entries, err := s.List(t.Context(), newWatch().folder(), true); err != nil || len(entries) != 0 {
		t.Fatalf("list with no data = %v, %v", entries, err)
	}
}

func TestObjectInfoBytes(t *testing.T) {
	t.Parallel()

	const (
		fixed = "000000000000000000000000000000000000000000000000" + "07000000"
		file  = "0100010000300000090000000030" + fixed + "00000000000000000000" + "03" + "4100e9000000" + "000000"
		dir   = "0100010001300000000000000030" + fixed + "01000000000000000000" + "02" + "44000000" + "000000"
	)

	data, err := encodeObject(0x10001, 7, "Aé", 9, false)
	if err != nil || hex.EncodeToString(data) != file {
		t.Fatalf("file = %x, %v", data, err)
	}

	folder, err := encodeObject(0x10001, 7, "D", 0, true)
	if err != nil || hex.EncodeToString(folder) != dir {
		t.Fatalf("folder = %x, %v", folder, err)
	}

	want := Object{Handle: 5, Name: "Aé", Size: 9}
	if got, err := parseObject(5, data); err != nil || got != want {
		t.Fatalf("parsed = %+v, %v", got, err)
	}

	for _, cut := range [][]byte{data[:52], data[:56]} {
		if _, err := parseObject(5, cut); err == nil {
			t.Errorf("accepted %d bytes", len(cut))
		}
	}
}

func TestParseHandles(t *testing.T) {
	t.Parallel()

	if got, err := ParseHandles(append(numbers(7, 8), 1, 2)); err != nil || !slices.Equal(got, []uint32{7, 8}) {
		t.Fatalf("array with a tail = %v, %v", got, err)
	}

	for _, cut := range [][]byte{nil, numbers(7)[:3], numbers(7, 8)[:11]} {
		if _, err := ParseHandles(cut); err == nil {
			t.Errorf("accepted %x", cut)
		}
	}
}

func TestStorageInfoNeedsADescription(t *testing.T) {
	t.Parallel()

	data := make([]byte, 27)
	binary.LittleEndian.PutUint64(data[6:], 1000)
	binary.LittleEndian.PutUint64(data[14:], 400)

	storage := func(data []byte) Storage {
		return Storage{Transact: func(context.Context, uint16, []uint32, []byte) ([]byte, []uint32, error) { return data, nil, nil }}
	}

	if got, err := storage(data).Info(t.Context()); err != nil || got != (device.Storage{CapacityBytes: 1000, FreeBytes: 400}) {
		t.Fatalf("storage = %+v, %v", got, err)
	}

	if _, err := storage(data[:26]).Info(t.Context()); err == nil {
		t.Fatal("accepted 26 bytes")
	}
}

func TestErrorNamesItsKind(t *testing.T) {
	t.Parallel()

	for code, want := range map[uint16]error{
		0x2003: device.ErrDisconnected, 0x2004: device.ErrDisconnected, 0x2009: device.ErrNotFound,
		0x2019: device.ErrBusy, 0x201E: device.ErrBusy, 0x201D: device.ErrInvalidArgument,
	} {
		if err := error(Error{Op: OpGetObject, Code: code}); !errors.Is(err, want) {
			t.Errorf("0x%04X = %v", code, err)
		}
	}

	if err := (Error{Op: OpGetObject, Code: 0x2002}); err.Unwrap() != nil || err.Error() != "operation 0x1009: MTP response 0x2002" {
		t.Errorf("an answer without a kind = %v", err)
	}
}
