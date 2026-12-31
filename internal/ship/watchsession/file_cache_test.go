package watchsession

import (
	"context"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

type cacheDevice struct {
	device.Device
	reads int
	err   error
}

func (d *cacheDevice) Read(context.Context, string) ([]byte, error) {
	d.reads++
	return []byte("data"), d.err
}

func TestFileCacheInvalidationScopeAndErrors(t *testing.T) {
	t.Parallel()

	d := &cacheDevice{}
	sess := New(d)
	read := func(p string) {
		t.Helper()

		if _, err := sess.ReadThrough(t.Context(), p, true); err != nil {
			t.Fatal(err)
		}
	}
	read("FileA")
	read("filea")
	read("FileB")
	sess.Invalidate("FILEA")
	read("fileb")
	read("filea")

	if d.reads != 3 {
		t.Fatalf("case-insensitive path invalidation changed scope: reads=%d", d.reads)
	}

	sess.Refresh()

	d.err = device.ErrDisconnected
	if _, err := sess.ReadThrough(t.Context(), "filea", true); !errors.Is(err, device.ErrDisconnected) || err.Error() != "read filea: watch disconnected" {
		t.Fatalf("read error contract changed: %v", err)
	}

	d.err = nil

	read("filea")

	if d.reads != 5 {
		t.Fatalf("failed read entered cache: reads=%d", d.reads)
	}
}
