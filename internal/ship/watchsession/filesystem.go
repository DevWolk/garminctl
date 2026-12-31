package watchsession

import (
	"context"
	"errors"
	"fmt"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// ErrCapabilityUnavailable identifies an optional transport capability that
// the connected device does not implement.
var ErrCapabilityUnavailable = errors.New("device capability unavailable")

func capabilityError(name string) error { return fmt.Errorf("%w: %s", ErrCapabilityUnavailable, name) }

// Info returns immutable connection metadata without exposing the transport.
func (s *Session) Info() device.Info { return s.dev.Info() }

// List lists a device directory within the caller's current lease.
func (s *Session) List(ctx context.Context, p string) ([]device.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	entries, err := s.dev.List(ctx, p)

	return entries, s.notice(err)
}

// Stat reads device metadata within the caller's current lease.
func (s *Session) Stat(ctx context.Context, p string) (device.Entry, error) {
	if err := ctx.Err(); err != nil {
		return device.Entry{}, err
	}

	entry, err := s.dev.Stat(ctx, p)

	return entry, s.notice(err)
}

// ReadFile returns fresh bytes without looking up or populating the raw cache.
// It preserves the policy of former direct Device.Read callers.
func (s *Session) ReadFile(ctx context.Context, p string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	data, err := s.dev.Read(ctx, p)

	return data, s.notice(err)
}

// ReadCached returns defensively copied bytes from the generation-aware cache.
func (s *Session) ReadCached(ctx context.Context, p string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return s.ReadThrough(ctx, p, true)
}

func (s *Session) mutate(ctx context.Context, run func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.Refresh()
	defer s.Refresh()

	return s.notice(run())
}

// WriteFile invalidates raw caches before and after a write attempt, including
// failures that may have changed storage or deleted the prior object.
// A file the watch maintains itself (see Protected) is refused.
func (s *Session) WriteFile(ctx context.Context, p string, data []byte) error {
	if Protected(p) {
		return fmt.Errorf("%w: %s is maintained by the watch and is never overwritten; settings changes go through %s", device.ErrInvalidArgument, p, PathNewFiles)
	}

	return s.mutate(ctx, func() error { return s.dev.Write(ctx, p, data) })
}

// DeletableFile returns the file DeleteFile would delete. It refuses a folder,
// which some transports delete with everything in it, and a file the watch
// maintains itself (see Protected).
func (s *Session) DeletableFile(ctx context.Context, p string) (device.Entry, error) {
	if Protected(p) {
		return device.Entry{}, fmt.Errorf("%w: %s is maintained by the watch and is never deleted", device.ErrInvalidArgument, p)
	}

	entry, err := s.Stat(ctx, p)
	if err != nil {
		return device.Entry{}, err
	}

	if entry.Dir {
		return device.Entry{}, fmt.Errorf("%w: %s is a folder; only files can be deleted", device.ErrInvalidArgument, p)
	}

	return entry, nil
}

// DeleteFile deletes one file that DeletableFile accepts and invalidates raw
// caches around the attempt.
func (s *Session) DeleteFile(ctx context.Context, p string) error {
	if _, err := s.DeletableFile(ctx, p); err != nil {
		return err
	}

	return s.mutate(ctx, func() error { return s.dev.Delete(ctx, p) })
}

// Mkdir invalidates raw caches around a directory creation attempt.
func (s *Session) Mkdir(ctx context.Context, p string) error {
	return s.mutate(ctx, func() error { return s.dev.Mkdir(ctx, p) })
}

// StorageInfo reads the optional transport storage report.
func (s *Session) StorageInfo(ctx context.Context) (*device.Storage, error) {
	reporter, ok := s.dev.(device.StorageReporter)
	if !ok {
		return nil, capabilityError("storage report")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	storage, err := reporter.Storage(ctx)
	if err != nil {
		return nil, s.notice(err)
	}

	return &storage, nil
}

// ListHidden uses the existing optional hidden filesystem capability.
func (s *Session) ListHidden(ctx context.Context, dir string) ([]device.Entry, error) {
	hidden, ok := s.dev.(device.HiddenFS)
	if !ok {
		return nil, capabilityError("hidden filesystem")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	entries, err := hidden.ListHidden(ctx, dir)

	return entries, s.notice(err)
}

// ReadHidden reads a file that the ordinary listing may hide.
func (s *Session) ReadHidden(ctx context.Context, dir, name string) ([]byte, error) {
	hidden, ok := s.dev.(device.HiddenReader)
	if !ok {
		return nil, capabilityError("hidden file reads")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	data, err := hidden.ReadHidden(ctx, dir, name)

	return data, s.notice(err)
}

// WriteHidden invalidates raw caches around a hidden-file write attempt.
func (s *Session) WriteHidden(ctx context.Context, dir, name string, data []byte) error {
	hidden, ok := s.dev.(device.HiddenFS)
	if !ok {
		return capabilityError("hidden filesystem")
	}

	return s.mutate(ctx, func() error { return hidden.WriteHidden(ctx, dir, name, data) })
}

// DeleteHidden invalidates raw caches around a hidden-file deletion attempt.
func (s *Session) DeleteHidden(ctx context.Context, dir, name string) error {
	hidden, ok := s.dev.(device.HiddenFS)
	if !ok {
		return capabilityError("hidden filesystem")
	}

	return s.mutate(ctx, func() error { return hidden.DeleteHidden(ctx, dir, name) })
}

// RawMTPRead runs one optional data-in operation within the caller's lease.
// Unknown opcodes can mutate storage: invalidate globally and never add retry.
func (s *Session) RawMTPRead(ctx context.Context, opcode uint32, params []uint32) ([]byte, uint32, []uint32, error) {
	raw, ok := s.dev.(device.RawMTPReader)
	if !ok {
		return nil, 0, nil, capabilityError("raw MTP")
	}

	if err := ctx.Err(); err != nil {
		return nil, 0, nil, err
	}

	s.Refresh()
	defer s.Refresh()

	data, code, answer, err := raw.MtpRead(ctx, opcode, params)

	return data, code, answer, s.notice(err)
}

// SupportsRawMTP reports availability without exposing or invoking the device.
func (s *Session) SupportsRawMTP() bool {
	_, ok := s.dev.(device.RawMTPReader)
	return ok
}
