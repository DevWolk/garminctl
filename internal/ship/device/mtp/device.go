package mtp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/device/ptp"
)

// Device serializes filesystem operations over one native MTP session.
type Device struct {
	mu       sync.Mutex
	protocol protocol
	info     device.Info
	storage  ptp.Storage
	closed   bool
	abort    context.CancelFunc
}

var (
	_ device.Aborter         = (*Device)(nil)
	_ device.HiddenFS        = (*Device)(nil)
	_ device.HiddenReader    = (*Device)(nil)
	_ device.StorageReporter = (*Device)(nil)
)

// root is the folder that holds the visible folders of the storage.
var root = ptp.Object{Handle: 0xffffffff, Name: "/", Dir: true}

var errStorageItself = fmt.Errorf("%w: the path names the storage itself", device.ErrInvalidArgument)

func newDevice(ctx context.Context, w wire, info device.Info) (*Device, error) {
	lifetime, abort := context.WithCancel(context.Background())

	d := &Device{protocol: protocol{wire: w, lifetime: lifetime}, info: info, abort: abort}
	// A session left open by an aborted run answers SessionAlreadyOpen; like
	// libmtp, continue in it.
	if _, _, err := d.protocol.exchange(ctx, ptp.OpOpenSession, []uint32{1}, nil); err != nil && !errors.Is(err, ptp.Error{Op: ptp.OpOpenSession, Code: ptp.SessionAlreadyOpen}) {
		abort()

		_ = w.Close()

		return nil, fmt.Errorf("open MTP session (close the file manager's watch connection first): %w", err)
	}

	id, err := d.storageID(ctx)
	if err != nil {
		_ = d.Close()
		return nil, err
	}

	d.storage = ptp.Storage{ID: id, Transact: d.protocol.exchange}

	return d, nil
}

func (d *Device) storageID(ctx context.Context) (uint32, error) {
	data, _, err := d.protocol.exchange(ctx, ptp.OpGetStorageIDs, nil, nil)
	if err != nil {
		return 0, err
	}

	ids, err := ptp.ParseHandles(data)
	if err == nil && len(ids) != 1 {
		err = fmt.Errorf("expected one Garmin storage, found %d", len(ids))
	}

	if err != nil {
		return 0, err
	}

	return ids[0], nil
}

// Info identifies the selected Garmin USB device.
func (d *Device) Info() device.Info { return d.info }

func (d *Device) list(ctx context.Context, path string, hidden bool) ([]device.Entry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	folder, err := d.storage.Find(ctx, root, ptp.Split(path))
	if err != nil {
		return nil, err
	}

	return d.storage.List(ctx, folder, hidden)
}

// List returns the ordinary visible directory listing.
func (d *Device) List(ctx context.Context, path string) ([]device.Entry, error) {
	return d.list(ctx, path, false)
}

// ListHidden also includes Garmin's vendor-specific hidden objects.
func (d *Device) ListHidden(ctx context.Context, path string) ([]device.Entry, error) {
	return d.list(ctx, path, true)
}

// Stat returns metadata for a watch path.
func (d *Device) Stat(ctx context.Context, path string) (device.Entry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	object, err := d.storage.Find(ctx, root, ptp.Split(path))

	return object.Entry, err
}

// Every path is looked up with the hidden objects, so the operations for hidden
// folders are the ordinary ones.

// Read downloads a file from the watch.
func (d *Device) Read(ctx context.Context, path string) ([]byte, error) {
	return d.read(ctx, ptp.Split(path))
}

// ReadHidden reads a file in a Garmin hidden directory.
func (d *Device) ReadHidden(ctx context.Context, dir, name string) ([]byte, error) {
	return d.read(ctx, append(ptp.Split(dir), name))
}

func (d *Device) read(ctx context.Context, path []string) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	file, err := d.storage.Find(ctx, root, path)
	if err != nil {
		return nil, err
	}

	// A larger data phase exceeds one container and would break the session.
	if file.Size > maxFile {
		return nil, fmt.Errorf("%s is %d bytes; native USB reads files up to 512 MiB", file.Name, file.Size)
	}

	return d.storage.Read(ctx, file)
}

// Write creates or replaces a file.
func (d *Device) Write(ctx context.Context, path string, data []byte) error {
	return d.write(ctx, ptp.Split(path), data)
}

// WriteHidden writes into a Garmin hidden directory.
func (d *Device) WriteHidden(ctx context.Context, dir, name string, data []byte) error {
	return d.write(ctx, append(ptp.Split(dir), name), data)
}

func (d *Device) write(ctx context.Context, path []string, data []byte) error {
	if len(data) > maxFile {
		return fmt.Errorf("%d bytes; native USB writes files up to 512 MiB", len(data))
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	folder, name, err := d.place(ctx, path)
	if err != nil {
		return err
	}

	return d.storage.Write(ctx, folder, name, data)
}

// place finds the folder of a file or folder that may not exist yet.
func (d *Device) place(ctx context.Context, path []string) (folder ptp.Object, name string, err error) {
	if len(path) == 0 {
		return ptp.Object{}, "", errStorageItself
	}

	last := len(path) - 1
	folder, err = d.storage.Find(ctx, root, path[:last])

	return folder, path[last], err
}

// Mkdir creates a directory. Existing directories are accepted.
func (d *Device) Mkdir(ctx context.Context, path string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	parent, name, err := d.place(ctx, ptp.Split(path))
	if err != nil {
		return err
	}

	return d.storage.MakeFolder(ctx, parent, name)
}

// Delete removes one file or directory from the watch.
func (d *Device) Delete(ctx context.Context, path string) error {
	return d.remove(ctx, ptp.Split(path))
}

// DeleteHidden removes an object in a Garmin hidden directory.
func (d *Device) DeleteHidden(ctx context.Context, dir, name string) error {
	return d.remove(ctx, append(ptp.Split(dir), name))
}

func (d *Device) remove(ctx context.Context, path []string) error {
	// The handle of the root would delete everything.
	if len(path) == 0 {
		return errStorageItself
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	object, err := d.storage.Find(ctx, root, path)
	if err != nil {
		return err
	}

	return d.storage.Delete(ctx, object)
}

// Storage reports capacity and free space.
func (d *Device) Storage(ctx context.Context) (device.Storage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.storage.Info(ctx)
}

// Close ends the MTP session and releases USB without resetting the device.
func (d *Device) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	defer d.abort()

	if d.closed {
		return nil
	}

	d.closed = true

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if !d.protocol.broken {
		_, _, _ = d.protocol.exchange(ctx, ptp.OpCloseSession, nil, nil)
	}

	d.protocol.broken = true

	return d.protocol.wire.Close()
}

// Abort cancels active libusb transfers without taking the operation mutex or
// closing endpoint/config handles concurrently with their transfer cleanup.
// The owner calls Close once the operation has unwound.
func (d *Device) Abort() { d.abort() }
