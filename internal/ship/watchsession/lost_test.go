package watchsession

import (
	"context"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// goneDevice has every capability, and every call finds that the watch is gone.
type goneDevice struct{ device.Device }

func (goneDevice) List(context.Context, string) ([]device.Entry, error) {
	return nil, device.ErrDisconnected
}

func (goneDevice) Stat(context.Context, string) (device.Entry, error) {
	return device.Entry{}, device.ErrDisconnected
}

func (goneDevice) Read(context.Context, string) ([]byte, error) { return nil, device.ErrDisconnected }
func (goneDevice) Write(context.Context, string, []byte) error  { return device.ErrDisconnected }
func (goneDevice) Mkdir(context.Context, string) error          { return device.ErrDisconnected }

func (goneDevice) Storage(context.Context) (device.Storage, error) {
	return device.Storage{}, device.ErrDisconnected
}

func (goneDevice) ListHidden(context.Context, string) ([]device.Entry, error) {
	return nil, device.ErrDisconnected
}

func (goneDevice) ReadHidden(context.Context, string, string) ([]byte, error) {
	return nil, device.ErrDisconnected
}

func (goneDevice) WriteHidden(context.Context, string, string, []byte) error {
	return device.ErrDisconnected
}

func (goneDevice) DeleteHidden(context.Context, string, string) error {
	return device.ErrDisconnected
}

func (goneDevice) MtpRead(context.Context, uint32, []uint32) ([]byte, uint32, []uint32, error) {
	return nil, 0, nil, device.ErrDisconnected
}

func (goneDevice) Handles(context.Context, string) (storage, handle uint32, err error) {
	return 0, 0, device.ErrDisconnected
}

func (goneDevice) AllChildren(context.Context, uint32, uint32) ([]device.MTPObject, error) {
	return nil, device.ErrDisconnected
}

func (goneDevice) FindChild(context.Context, uint32, uint32, string) (device.MTPObject, bool, error) {
	return device.MTPObject{}, false, device.ErrDisconnected
}

func (goneDevice) SendFile(context.Context, uint32, uint32, string, []byte) (uint32, error) {
	return 0, device.ErrDisconnected
}

func (goneDevice) ReadHandle(context.Context, uint32) ([]byte, error) {
	return nil, device.ErrDisconnected
}
func (goneDevice) DeleteHandle(context.Context, uint32) error { return device.ErrDisconnected }

// The work may leave a part out or describe the error, so the session itself
// remembers what every call found.
func TestEveryCallNoticesALostWatch(t *testing.T) {
	t.Parallel()

	const file = "GARMIN/test.fit"

	for name, call := range map[string]func(context.Context, *Session) error{
		"list":          func(ctx context.Context, s *Session) error { _, err := s.List(ctx, "GARMIN"); return err },
		"stat":          func(ctx context.Context, s *Session) error { _, err := s.Stat(ctx, file); return err },
		"read":          func(ctx context.Context, s *Session) error { _, err := s.ReadFile(ctx, file); return err },
		"read cached":   func(ctx context.Context, s *Session) error { _, err := s.ReadCached(ctx, file); return err },
		"device XML":    func(ctx context.Context, s *Session) error { _, err := s.DeviceXML(ctx); return err },
		"write":         func(ctx context.Context, s *Session) error { return s.WriteFile(ctx, file, nil) },
		"make folder":   func(ctx context.Context, s *Session) error { return s.Mkdir(ctx, "GARMIN/new") },
		"storage":       func(ctx context.Context, s *Session) error { _, err := s.StorageInfo(ctx); return err },
		"list hidden":   func(ctx context.Context, s *Session) error { _, err := s.ListHidden(ctx, "GARMIN"); return err },
		"read hidden":   func(ctx context.Context, s *Session) error { _, err := s.ReadHidden(ctx, "GARMIN", "a"); return err },
		"write hidden":  func(ctx context.Context, s *Session) error { return s.WriteHidden(ctx, "GARMIN", "a", nil) },
		"delete hidden": func(ctx context.Context, s *Session) error { return s.DeleteHidden(ctx, "GARMIN", "a") },
		"raw MTP": func(ctx context.Context, s *Session) error {
			_, _, _, err := s.RawMTPRead(ctx, 0x1001, nil)
			return err
		},
		"diagnostics": func(ctx context.Context, s *Session) error {
			return s.WithDiagnostics(ctx, func(d *Diagnostics) error { _, _, err := d.Handles("GARMIN"); return err })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			session := New(goneDevice{})
			if err := call(t.Context(), session); !errors.Is(err, device.ErrDisconnected) || !session.lost.Load() {
				t.Fatalf("call = %v, noticed %t", err, session.lost.Load())
			}
		})
	}
}

// goneAfterStat loses the watch between the check of a file and its deletion.
type goneAfterStat struct{ goneDevice }

func (goneAfterStat) Stat(context.Context, string) (device.Entry, error) { return device.Entry{}, nil }

func (goneAfterStat) Delete(context.Context, string) error { return device.ErrDisconnected }

func TestDeleteNoticesALostWatch(t *testing.T) {
	t.Parallel()

	session := New(goneAfterStat{})
	if err := session.DeleteFile(t.Context(), "GARMIN/test.fit"); !errors.Is(err, device.ErrDisconnected) || !session.lost.Load() {
		t.Fatalf("delete = %v, noticed %t", err, session.lost.Load())
	}
}
