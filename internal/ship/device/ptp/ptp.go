// Package ptp finds, reads and writes the files of a watch through operations of
// the Picture Transfer Protocol, on which MTP is built. It reaches the folders that
// an ordinary listing hides. A transport supplies the way to send one operation.
package ptp

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// Operations.
const (
	OpOpenSession      = 0x1002
	OpCloseSession     = 0x1003
	OpGetStorageIDs    = 0x1004
	OpGetStorageInfo   = 0x1005
	OpGetObjectHandles = 0x1007
	OpGetObjectInfo    = 0x1008
	OpGetObject        = 0x1009
	OpDeleteObject     = 0x100B
	OpSendObjectInfo   = 0x100C
	OpSendObject       = 0x100D
	OpGarminObjectIDs  = 0x9002 // Garmin: the objects of a folder, hidden ones included
)

// Answers.
const (
	OK                 = 0x2001
	sessionNotOpen     = 0x2003
	invalidTransaction = 0x2004
	invalidHandle      = 0x2009
	deviceBusy         = 0x2019
	invalidParameter   = 0x201D
	SessionAlreadyOpen = 0x201E
)

// Error is an answer other than OK.
type Error struct{ Op, Code uint16 }

func (e Error) Error() string {
	text := fmt.Sprintf("operation 0x%04X: MTP response 0x%04X", e.Op, e.Code)
	if kind := e.Unwrap(); kind != nil {
		return kind.Error() + " (" + text + ")"
	}

	return text
}

func (e Error) Unwrap() error {
	switch e.Code {
	case sessionNotOpen, invalidTransaction:
		return device.ErrDisconnected
	case invalidHandle:
		return device.ErrNotFound
	case deviceBusy, SessionAlreadyOpen:
		return device.ErrBusy
	case invalidParameter:
		return device.ErrInvalidArgument
	default:
		return nil
	}
}

// Object is a file or a folder of the watch.
type Object struct {
	device.Entry

	Handle uint32
}

const (
	undefinedFormat = 0x3000
	folderFormat    = 0x3001
	infoHeader      = 52 // the fixed part of ObjectInfo, before the name
	maxNameUnits    = 254
)

func parseObject(handle uint32, data []byte) (Object, error) {
	if len(data) <= infoHeader {
		return Object{}, fmt.Errorf("short MTP ObjectInfo of %d bytes", len(data))
	}

	name, err := parseString(data[infoHeader:])
	if err != nil {
		return Object{}, err
	}

	return Object{
		Handle: handle, Name: name,
		Dir:  binary.LittleEndian.Uint16(data[4:]) == folderFormat,
		Size: int64(binary.LittleEndian.Uint32(data[8:])),
	}, nil
}

// parseString reads a string: its length in one byte, then UTF-16 with a NUL.
func parseString(data []byte) (string, error) {
	count := int(data[0])
	if len(data) < 1+2*count {
		return "", errors.New("truncated MTP string")
	}

	units := make([]uint16, count)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[1+2*i:])
	}

	return strings.TrimRight(string(utf16.Decode(units)), "\x00"), nil
}

// encodeObject describes a file or folder that is about to be sent.
func encodeObject(storage, parent uint32, name string, size int, dir bool) ([]byte, error) {
	units := utf16.Encode([]rune(name))
	if len(units) > maxNameUnits {
		return nil, fmt.Errorf("%w: a name of %d characters is longer than MTP allows", device.ErrInvalidArgument, len(units))
	}

	if size > math.MaxUint32 {
		return nil, fmt.Errorf("%w: a file of %d bytes is larger than MTP can describe", device.ErrInvalidArgument, size)
	}

	data := make([]byte, infoHeader, infoHeader+2*len(units)+6)
	binary.LittleEndian.PutUint32(data, storage)
	binary.LittleEndian.PutUint16(data[4:], undefinedFormat)
	binary.LittleEndian.PutUint32(data[8:], uint32(size))     //nolint:gosec // bounded above
	binary.LittleEndian.PutUint16(data[12:], undefinedFormat) // Garmin wants it for the thumbnail too
	binary.LittleEndian.PutUint32(data[38:], parent)

	if dir {
		binary.LittleEndian.PutUint16(data[4:], folderFormat)
		binary.LittleEndian.PutUint16(data[42:], 1) // an ordinary folder
	}

	data = append(data, byte(len(units)+1)) //nolint:gosec // at most maxNameUnits
	for _, unit := range append(units, 0) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}

	return append(data, 0, 0, 0), nil // no dates and no keywords
}

// ParseHandles reads an array of numbers. What follows it is not looked at.
func ParseHandles(data []byte) ([]uint32, error) {
	if len(data) < 4 || (len(data)-4)/4 < int(binary.LittleEndian.Uint32(data)) {
		return nil, fmt.Errorf("truncated MTP array of %d bytes", len(data))
	}

	out := make([]uint32, binary.LittleEndian.Uint32(data))
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(data[4+4*i:])
	}

	return out, nil
}

// ValidName accepts one element of a path. The watch names its own objects: a
// separator or a dot name would lead a backup out of its folder.
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

// Split returns the elements of a path on the watch; the storage itself has none.
func Split(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" || path == "." {
		return nil
	}

	return strings.Split(path, "/")
}

// Transact sends one operation, with data when it is not nil, and returns the data
// and the parameters of the answer. An answer other than OK is an Error.
type Transact func(ctx context.Context, op uint16, params []uint32, data []byte) (answer []byte, results []uint32, err error)

// Storage is the storage of a watch.
type Storage struct {
	ID       uint32
	Transact Transact
}

// Info reports capacity and free space.
func (s Storage) Info(ctx context.Context) (device.Storage, error) {
	data, _, err := s.Transact(ctx, OpGetStorageInfo, []uint32{s.ID}, nil)
	if err != nil {
		return device.Storage{}, err
	}

	// Three words of types and access come first, a count of free objects comes
	// before the description.
	if len(data) < 27 {
		return device.Storage{}, fmt.Errorf("short MTP StorageInfo of %d bytes", len(data))
	}

	description, err := parseString(data[26:])

	return device.Storage{CapacityBytes: binary.LittleEndian.Uint64(data[6:]), FreeBytes: binary.LittleEndian.Uint64(data[14:]), Description: description}, err
}

func (s Storage) object(ctx context.Context, handle uint32) (Object, error) {
	data, _, err := s.Transact(ctx, OpGetObjectInfo, []uint32{handle}, nil)
	if err != nil {
		return Object{}, err
	}

	return parseObject(handle, data)
}

// question is one way to ask for the objects of a folder.
type question struct {
	op     uint16
	params []uint32
}

// handles names the objects of a folder. With hidden it also asks Garmin's own
// operation, which some watches lack. A watch may refuse one of the two, the ordinary
// one for a hidden folder; an answer that cannot be read is an error.
func (s Storage) handles(ctx context.Context, folder Object, hidden bool) ([]uint32, error) {
	if !folder.Dir {
		return nil, fmt.Errorf("%w: %s is a file", device.ErrInvalidArgument, folder.Name)
	}

	questions := []question{{OpGetObjectHandles, []uint32{s.ID, 0, folder.Handle}}}
	if hidden {
		questions = append(questions, question{OpGarminObjectIDs, []uint32{s.ID, folder.Handle}})
	}

	var found []uint32

	refusals := make([]error, 0, len(questions))

	for _, ask := range questions {
		data, _, err := s.Transact(ctx, ask.op, ask.params, nil)
		if errors.Is(err, device.ErrBusy) || err != nil && device.Lost(ctx, err) != nil {
			return nil, err
		}

		if err != nil {
			refusals = append(refusals, err)
			continue
		}

		handles, err := listedHandles(data)
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", folder.Name, err)
		}

		for _, handle := range handles {
			if !slices.Contains(found, handle) {
				found = append(found, handle)
			}
		}
	}

	if len(refusals) == len(questions) {
		return nil, changed(folder, refusals[0])
	}

	return found, nil
}

// listedHandles reads the answer to a question for objects. No data stands for none.
func listedHandles(data []byte) ([]uint32, error) {
	if len(data) == 0 {
		return nil, nil
	}

	return ParseHandles(data)
}

// changed is the error for an object that the watch named a moment ago and does not
// know any more. It is no "not found": what the folder holds is then unknown, and a
// caller must not go on as if the name it looks for were free.
func changed(folder Object, err error) error {
	if errors.Is(err, device.ErrNotFound) {
		return fmt.Errorf("%s changed while it was read", folder.Name)
	}

	return err
}

// List describes what is in a folder, with hidden that too which an ordinary
// listing leaves out. An object with an unusable name is left out.
func (s Storage) List(ctx context.Context, folder Object, hidden bool) ([]device.Entry, error) {
	handles, err := s.handles(ctx, folder, hidden)
	if err != nil {
		return nil, err
	}

	entries := make([]device.Entry, 0, len(handles))

	for _, handle := range handles {
		object, err := s.object(ctx, handle)
		if err != nil {
			return nil, changed(folder, err)
		}

		if ValidName(object.Name) {
			entries = append(entries, object.Entry)
		}
	}

	return entries, nil
}

// child looks for an object of a folder by its name, hidden or not.
func (s Storage) child(ctx context.Context, folder Object, name string) (object Object, found bool, err error) {
	if !ValidName(name) {
		return Object{}, false, fmt.Errorf("%w: file name %q", device.ErrInvalidArgument, name)
	}

	handles, err := s.handles(ctx, folder, true)
	if err != nil {
		return Object{}, false, err
	}

	for _, handle := range handles {
		object, err := s.object(ctx, handle)
		if err != nil {
			return Object{}, false, changed(folder, err)
		}

		if strings.EqualFold(object.Name, name) {
			return object, true, nil
		}
	}

	return Object{}, false, nil
}

// Find follows the elements of a path from a folder, hidden ones too.
func (s Storage) Find(ctx context.Context, from Object, path []string) (Object, error) {
	for _, name := range path {
		next, found, err := s.child(ctx, from, name)
		if err != nil {
			return Object{}, err
		}

		if !found {
			return Object{}, fmt.Errorf("%s: %w", name, device.ErrNotFound)
		}

		from = next
	}

	return from, nil
}

// Read returns the content of a file.
func (s Storage) Read(ctx context.Context, file Object) ([]byte, error) {
	if file.Dir {
		return nil, fmt.Errorf("%s is a folder, not a file: %w", file.Name, device.ErrNotFound)
	}

	data, _, err := s.Transact(ctx, OpGetObject, []uint32{file.Handle}, nil)

	return data, err
}

// Delete deletes a file, or a folder with what is in it.
func (s Storage) Delete(ctx context.Context, object Object) error {
	_, _, err := s.Transact(ctx, OpDeleteObject, []uint32{object.Handle, 0}, nil)

	return err
}

// Write puts a file into a folder in the place of one of that name.
func (s Storage) Write(ctx context.Context, folder Object, name string, data []byte) error {
	// Refuse a name or a size before the old file goes.
	info, err := encodeObject(s.ID, folder.Handle, name, len(data), false)
	if err != nil {
		return err
	}

	old, found, err := s.child(ctx, folder, name)
	if err != nil {
		return err
	}

	if old.Dir {
		return fmt.Errorf("%w: %s is a folder", device.ErrInvalidArgument, name)
	}

	// The watch holds neither file until the end, so a caller who leaves does not
	// interrupt it. An abort of the transport still does.
	ctx, cancel, err := device.Detached(ctx, len(data))
	if err != nil {
		return err
	}
	defer cancel()

	if found {
		if err := s.Delete(ctx, old); err != nil {
			return fmt.Errorf("replace %s: %w", name, err)
		}
	}

	file, err := s.send(ctx, folder.Handle, info)
	if err != nil {
		return err
	}

	if data == nil {
		data = []byte{} // an empty file is sent too
	}

	if _, _, err := s.Transact(ctx, OpSendObject, nil, data); err != nil {
		_ = s.Delete(ctx, file) // half a file is worse than none

		return fmt.Errorf("write %s: %w", name, err)
	}

	written, err := s.object(ctx, file.Handle)
	if err != nil {
		return fmt.Errorf("check %s: %w", name, err)
	}

	if written.Dir || written.Size != int64(len(data)) {
		_ = s.Delete(ctx, file)

		return fmt.Errorf("write %s: the watch reports %d bytes after writing %d", name, written.Size, len(data))
	}

	return nil
}

// MakeFolder creates a folder unless there is one.
func (s Storage) MakeFolder(ctx context.Context, parent Object, name string) error {
	info, err := encodeObject(s.ID, parent.Handle, name, 0, true)
	if err != nil {
		return err
	}

	old, found, err := s.child(ctx, parent, name)
	if err != nil {
		return err
	}

	if found && !old.Dir {
		return fmt.Errorf("%w: %s is a file", device.ErrInvalidArgument, name)
	}

	if found {
		return nil
	}

	_, err = s.send(ctx, parent.Handle, info)

	return err
}

// send announces an object and returns the one the watch made for it.
func (s Storage) send(ctx context.Context, folder uint32, info []byte) (Object, error) {
	_, results, err := s.Transact(ctx, OpSendObjectInfo, []uint32{s.ID, folder}, info)
	if err != nil {
		return Object{}, err
	}

	if len(results) < 3 {
		return Object{}, fmt.Errorf("the watch named no object for a new file: %v", results)
	}

	return Object{Handle: results[2]}, nil
}
