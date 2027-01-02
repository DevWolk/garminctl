package watch_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type summaryFaultDevice struct {
	device.Device
	metadata, registry, pending, storage error
	zeroStorage                          bool
	steps                                []string
}

func (d *summaryFaultDevice) Read(ctx context.Context, p string) ([]byte, error) {
	var err error

	switch p {
	case watchsession.PathDeviceXML:
		d.steps = append(d.steps, "metadata")
		err = d.metadata
	case watchsession.PathAppsConfig:
		d.steps = append(d.steps, "registry")
		err = d.registry
	}

	if err != nil {
		return nil, err
	}

	return d.Device.Read(ctx, p)
}

func (d *summaryFaultDevice) List(ctx context.Context, p string) ([]device.Entry, error) {
	d.steps = append(d.steps, "pending")
	if d.pending != nil {
		return nil, d.pending
	}

	return d.Device.List(ctx, p)
}

func (d *summaryFaultDevice) Storage(ctx context.Context) (device.Storage, error) {
	d.steps = append(d.steps, "storage")
	if d.storage != nil || d.zeroStorage {
		return device.Storage{}, d.storage
	}

	reporter, ok := d.Device.(device.StorageReporter)
	if !ok {
		return device.Storage{}, errors.New("fixture storage capability missing")
	}

	return reporter.Storage(ctx)
}

// registryApps is the count registryCount reports, also alongside a failure,
// so only the Summary policy can turn a failed registry into zero apps.
const registryApps = 8

// registryCount stands in for the apps registry count that app supplies. It
// reads the registry through the same Session with the apps owner's cached
// read, so the fault device records and fails the registry step.
func registryCount(ctx context.Context, sess *watchsession.Session) (int, error) {
	_, err := sess.ReadCached(ctx, watchsession.PathAppsConfig)
	return registryApps, err
}

func TestSummaryOptionalFailuresAndReadOrder(t *testing.T) {
	t.Parallel()

	failure := errors.New("synthetic optional failure")
	for _, test := range []struct {
		name                                 string
		metadata, registry, pending, storage error
		zeroStorage                          bool
	}{
		{name: "complete"},
		{name: "registry unavailable", registry: failure},
		{name: "pending unavailable", pending: failure},
		{name: "storage unavailable", storage: failure},
		{name: "zero capacity", zeroStorage: true},
		{name: "metadata required", metadata: failure},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			base, _ := testdump.Watch(t)
			dev := &summaryFaultDevice{Device: base, metadata: test.metadata, registry: test.registry, pending: test.pending, storage: test.storage, zeroStorage: test.zeroStorage}
			sess := watchsession.New(dev)

			t.Cleanup(func() { _ = sess.Close() })

			sum, err := watch.New(nil, fit.MustProfile(), registryCount, nil, "", nil).Summary.Run(t.Context(), sess)
			if test.metadata != nil {
				if !errors.Is(err, failure) || sum != nil || !reflect.DeepEqual(dev.steps, []string{"metadata"}) {
					t.Fatalf("required metadata result=%+v error=%v steps=%v", sum, err, dev.steps)
				}

				return
			}

			if err != nil || sum == nil {
				t.Fatalf("summary=%+v error=%v", sum, err)
			}

			if !reflect.DeepEqual(dev.steps, []string{"metadata", "registry", "pending", "storage"}) {
				t.Fatalf("summary read order=%v", dev.steps)
			}

			if (sum.AppCount == 0) != (test.registry != nil) {
				t.Fatalf("registry fallback app count=%d", sum.AppCount)
			}

			wantPending := 2
			if test.pending != nil {
				wantPending = 0
			}

			if sum.PendingNewFiles != wantPending {
				t.Fatalf("pending=%d want %d", sum.PendingNewFiles, wantPending)
			}

			if (sum.Storage == nil) != (test.storage != nil || test.zeroStorage) {
				t.Fatalf("storage fallback=%+v", sum.Storage)
			}
		})
	}
}

// The metadata comes from the cache, so a lost watch shows only in the reads
// whose other failures the summary leaves out.
func TestSummaryReportsALostWatch(t *testing.T) {
	t.Parallel()

	lost := fmt.Errorf("%w: unplugged", device.ErrDisconnected)
	for name, tc := range map[string]struct {
		dev  *summaryFaultDevice
		want error
	}{
		"registry":  {&summaryFaultDevice{registry: lost}, device.ErrDisconnected},
		"pending":   {&summaryFaultDevice{pending: lost}, device.ErrDisconnected},
		"storage":   {&summaryFaultDevice{storage: lost}, device.ErrDisconnected},
		"cancelled": {&summaryFaultDevice{pending: context.Canceled}, context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc.dev.Device, _ = testdump.Watch(t)
			sess := watchsession.New(tc.dev)

			t.Cleanup(func() { _ = sess.Close() })

			if sum, err := watch.New(nil, fit.MustProfile(), registryCount, nil, "", nil).Summary.Run(t.Context(), sess); !errors.Is(err, tc.want) || sum != nil {
				t.Fatalf("summary=%+v error=%v", sum, err)
			}
		})
	}
}

func TestSummaryZeroJSONAndDecodeErrorContract(t *testing.T) {
	t.Parallel()

	data, err := json.Marshal(watch.Summary{})

	const want = `{"device":{"id":"","name":""},"model":"","partNumber":"","unitId":0,"software":"","appCount":0,"pendingNewFiles":0,"fitProfile":""}`
	if err != nil || string(data) != want {
		t.Fatalf("zero summary=%s error=%v", data, err)
	}

	dev, _ := testdump.Watch(t)
	sess := watchsession.New(dev)

	t.Cleanup(func() { _ = sess.Close() })

	if out, err := watch.New(nil, fit.MustProfile(), nil, nil, "", nil).Decode.Run(t.Context(), sess, "GARMIN/sample.bin"); err == nil || out != nil || !strings.HasPrefix(err.Error(), "GARMIN/sample.bin: ") {
		t.Fatalf("decode result=%v error=%v", out, err)
	}
}
