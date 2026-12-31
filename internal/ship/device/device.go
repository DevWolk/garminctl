// Package device abstracts watch filesystems through WPD, native Linux MTP
// or DirFS for mass-storage mounts and offline dumps.
package device

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when a path does not exist on the device.
var ErrNotFound = errors.New("not found")

// ErrDisconnected means that the transport session can no longer be used.
// It may wrap cancellation after a transaction was admitted to the transport.
var ErrDisconnected = errors.New("watch disconnected")

// ErrBusy means that the device or its interface is in use by another operation.
var ErrBusy = errors.New("watch is busy")

// ErrInvalidArgument identifies rejected device paths or operation parameters.
var ErrInvalidArgument = errors.New("invalid device argument")

// Lost returns the error of a read after which nothing else can be read either,
// because the watch is gone or the work was cancelled, with the reason for that.
// It is nil for every other failure, so a caller may leave out a part it can do
// without.
func Lost(ctx context.Context, err error) error {
	cancelled := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
	if !errors.Is(err, ErrDisconnected) && !cancelled && ctx.Err() == nil {
		return nil
	}

	if reason := context.Cause(ctx); reason != nil && !errors.Is(err, reason) {
		err = errors.Join(err, reason)
	}

	return err
}

// TransferTimeout bounds a transfer of size bytes that runs without the
// caller's cancellation: two minutes plus one second per 256 KiB.
func TransferTimeout(size int) time.Duration {
	return 2*time.Minute + time.Duration(max(size, 0)/(256<<10))*time.Second
}

// Detached keeps ctx's values but not its cancellation, bounded by
// TransferTimeout(size). A write switches to it right before its first change, so
// that a cancelled caller cannot leave the watch with neither file or with half
// of one. A caller who has left before that gets the error and changes nothing.
func Detached(ctx context.Context, size int) (context.Context, context.CancelFunc, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), TransferTimeout(size))

	return detached, cancel, nil
}

// CancelGrace is how long a transport waits for the answer to a request whose
// caller has gone. The watch answers most requests within 0.3 seconds, and a
// stopping process gives its jobs 3.
const CancelGrace = 2 * time.Second

// Lingering keeps ctx's values and deadline, but a cancellation of ctx ends it
// only after CancelGrace. A transport runs every request under it: interrupting
// one request ends the connection for everyone who uses it.
func Lingering(ctx context.Context) (context.Context, context.CancelFunc) {
	var cancel context.CancelFunc

	lingering := context.WithoutCancel(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		lingering, cancel = context.WithDeadline(lingering, deadline)
	} else {
		lingering, cancel = context.WithCancel(lingering)
	}

	stop := context.AfterFunc(ctx, func() {
		grace := time.NewTimer(CancelGrace)
		defer grace.Stop()

		select {
		case <-grace.C:
			cancel()
		case <-lingering.Done():
		}
	})

	return lingering, func() { stop(); cancel() }
}

// Entry describes a file or directory on the device.
type Entry struct {
	Name     string `json:"name"`
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified string `json:"modified,omitempty"`
}

// Storage is the watch's storage capacity as it reports it.
type Storage struct {
	CapacityBytes uint64 `json:"capacityBytes"`
	FreeBytes     uint64 `json:"freeBytes"`
	Description   string `json:"description,omitempty"`
}

// StorageReporter is implemented by devices that can report their storage.
type StorageReporter interface {
	Storage(ctx context.Context) (Storage, error)
}

// Aborter interrupts in-flight I/O without acquiring its transaction lock.
// The connection owner still calls Close after the operation unwinds.
type Aborter interface {
	Abort()
}

// ReconnectPolicy allows a connection owner to forbid transparent reopen inside
// dependent operation groups. Transports without automatic retry need no policy.
type ReconnectPolicy interface {
	SetAutoReconnect(enabled bool)
}

// HiddenFS provides access to folders hidden from ordinary MTP listings.
// Paths use the same slash-separated format as Device.
type HiddenFS interface {
	ListHidden(ctx context.Context, dir string) ([]Entry, error)
	WriteHidden(ctx context.Context, dir, name string, data []byte) error
	DeleteHidden(ctx context.Context, dir, name string) error
}

// HiddenReader reads one file from a folder the ordinary listing may hide.
// It is separate from HiddenFS so transports and fakes add it on their own.
type HiddenReader interface {
	ReadHidden(ctx context.Context, dir, name string) ([]byte, error)
}

// MTPObject is the subset of GetObjectInfo used by handle diagnostics.
type MTPObject struct {
	Handle uint32
	Parent uint32
	Format uint16
	Size   uint32
	Name   string
}

// IsDir reports whether the object is a folder (PTP association).
func (o MTPObject) IsDir() bool { return o.Format == 0x3001 }

// RawMTPReader is an optional diagnostic capability. A data-in opcode is not
// necessarily read-only; callers must not add automatic retries for unknown ops.
type RawMTPReader interface {
	MtpRead(ctx context.Context, opcode uint32, params []uint32) ([]byte, uint32, []uint32, error)
}

// MTPDiagnostics provides optional handle-based diagnostics. It is distinct
// from HiddenFS: ordinary app-file operations should use HiddenFS. The current
// WPD implementation supports it; a native MTP transport need not implement it.
// Callers use it only inside the connection owner's active lease.
type MTPDiagnostics interface {
	Handles(ctx context.Context, path string) (uint32, uint32, error)
	AllChildren(ctx context.Context, storage, parent uint32) ([]MTPObject, error)
	FindChild(ctx context.Context, storage, parent uint32, name string) (MTPObject, bool, error)
	SendFile(ctx context.Context, storage, parent uint32, name string, data []byte) (uint32, error)
	ReadHandle(ctx context.Context, handle uint32) ([]byte, error)
	DeleteHandle(ctx context.Context, handle uint32) error
}

// Info identifies a device.
type Info struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Description  string `json:"description,omitempty"`
}

// Device is a file store on the watch. Paths are slash separated and
// relative to the storage root, e.g. "GARMIN/Settings/Settings.fit".
// Name matching is case-insensitive. Read returns a buffer the caller owns:
// an implementation neither keeps nor reuses it.
type Device interface {
	Info() Info
	List(ctx context.Context, path string) ([]Entry, error)
	Stat(ctx context.Context, path string) (Entry, error)
	Read(ctx context.Context, path string) ([]byte, error)
	Write(ctx context.Context, path string, data []byte) error
	Delete(ctx context.Context, path string) error
	Mkdir(ctx context.Context, path string) error
	Close() error
}
