package wpd

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/device/ptp"
)

// Windows leaves out the folders that the watch hides, and what is in them. These
// files are reached with raw operations, which the MTP driver passes on.

var (
	_ device.HiddenFS        = (*Device)(nil)
	_ device.HiddenReader    = (*Device)(nil)
	_ device.StorageReporter = (*Device)(nil)
	_ device.RawMTPReader    = (*Device)(nil)
)

// MtpRead runs a raw operation that may answer with data. An answer other than OK
// is no error here.
func (d *Device) MtpRead(ctx context.Context, opcode uint32, params []uint32) (data []byte, code uint32, results []uint32, err error) {
	return d.operation(ctx, "mtpread", opcode, params, nil)
}

func (d *Device) operation(ctx context.Context, op string, opcode uint32, params []uint32, in []byte) (data []byte, code uint32, results []uint32, err error) {
	// PowerShell takes a missing list for a list of one zero.
	req := map[string]any{"op": op, "opcode": opcode, "params": append([]uint32{}, params...)}
	if in != nil {
		req["b64"] = base64.StdEncoding.EncodeToString(in)
	}

	resp, err := d.bridge.call(ctx, req)
	if err != nil {
		return nil, 0, nil, err
	}

	data, err = base64.StdEncoding.DecodeString(resp.B64)

	return data, resp.Code, resp.Params, err
}

// transact is ptp.Transact over the bridge, which has to know where the data goes.
func (d *Device) transact(ctx context.Context, op uint16, params []uint32, in []byte) ([]byte, []uint32, error) {
	direction := "mtpread"

	switch {
	case in != nil:
		direction = "mtpwrite"
	case op == ptp.OpDeleteObject:
		direction = "mtpnodata"
	}

	data, code, results, err := d.operation(ctx, direction, uint32(op), params, in)
	if err == nil && code != ptp.OK {
		err = ptp.Error{Op: op, Code: uint16(code)} //nolint:gosec // an MTP answer has 16 bits
	}

	return data, results, err
}

// find follows a path, and then name, through hidden folders. The first element of
// the path is never hidden, so the driver knows the handles of the storage and of
// that folder.
func (d *Device) find(ctx context.Context, path string, name ...string) (ptp.Storage, ptp.Object, error) {
	parts := ptp.Split(path)
	if len(parts) == 0 {
		return ptp.Storage{}, ptp.Object{}, fmt.Errorf("%w: hidden files are looked for in a folder", device.ErrInvalidArgument)
	}

	resp, err := d.bridge.call(ctx, pathReq("objectid", parts[0]))
	if err != nil {
		return ptp.Storage{}, ptp.Object{}, err
	}

	// The driver names them s<hex storage ID> and o<hex handle>.
	id, idErr := strconv.ParseUint(strings.TrimPrefix(resp.Storage, "s"), 16, 32)

	handle, handleErr := strconv.ParseUint(strings.TrimPrefix(resp.Object, "o"), 16, 32)
	if err := errors.Join(idErr, handleErr); err != nil {
		return ptp.Storage{}, ptp.Object{}, fmt.Errorf("the driver names %s in another way: %w", parts[0], err)
	}

	storage := ptp.Storage{ID: uint32(id), Transact: d.transact}
	first := ptp.Object{Handle: uint32(handle), Name: parts[0], Dir: true}
	object, err := storage.Find(ctx, first, append(parts[1:], name...))

	return storage, object, err
}

// ListHidden lists a folder with the objects that an ordinary listing hides.
func (d *Device) ListHidden(ctx context.Context, dir string) ([]device.Entry, error) {
	storage, folder, err := d.find(ctx, dir)
	if err != nil {
		return nil, err
	}

	return storage.List(ctx, folder, true)
}

// ReadHidden reads a file from a folder that may be hidden.
func (d *Device) ReadHidden(ctx context.Context, dir, name string) ([]byte, error) {
	storage, file, err := d.find(ctx, dir, name)
	if err != nil {
		return nil, err
	}

	return storage.Read(ctx, file)
}

// WriteHidden writes a file into a folder that may be hidden, in the place of one
// of that name.
func (d *Device) WriteHidden(ctx context.Context, dir, name string, data []byte) error {
	storage, folder, err := d.find(ctx, dir)
	if err != nil {
		return err
	}

	return storage.Write(ctx, folder, name, data)
}

// DeleteHidden deletes a file from a folder that may be hidden.
func (d *Device) DeleteHidden(ctx context.Context, dir, name string) error {
	storage, file, err := d.find(ctx, dir, name)
	if err != nil {
		return err
	}

	return storage.Delete(ctx, file)
}

// Storage reports capacity and free space.
func (d *Device) Storage(ctx context.Context) (device.Storage, error) {
	storage, _, err := d.find(ctx, "GARMIN")
	if err != nil {
		return device.Storage{}, err
	}

	return storage.Info(ctx)
}
