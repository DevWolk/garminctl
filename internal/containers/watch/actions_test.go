package watch_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func TestSummaryUsesSuppliedRegistryCapability(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		err  error
		want int
	}{
		{name: "count", want: 8},
		{name: "optional error", err: errors.New("registry unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			dev, _ := testdump.Watch(t)
			sess := watchsession.New(dev)

			t.Cleanup(func() { _ = sess.Close() })

			calls := 0
			count := func(ctx context.Context, got *watchsession.Session) (int, error) {
				calls++

				if got != sess || ctx != t.Context() {
					t.Error("counter received a different Session/context")
				}

				return 8, test.err
			}

			sum, err := watch.New(nil, fit.MustProfile(), count, nil, "", nil).Summary.Run(t.Context(), sess)
			if err != nil || sum == nil || sum.AppCount != test.want || sum.PendingNewFiles != 2 || calls != 1 {
				t.Fatalf("summary=%+v error=%v counter calls=%d", sum, err, calls)
			}
		})
	}
}

type readWatch struct {
	device.Device
	reads int
}

func (d *readWatch) Read(ctx context.Context, p string) ([]byte, error) {
	d.reads++
	return d.Device.Read(ctx, p)
}

func TestDecodeRetainsFreshReadAndCachePopulation(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Watch(t)
	d := &readWatch{Device: dev}
	sess := watchsession.New(d)

	t.Cleanup(func() { _ = sess.Close() })

	action := watch.New(nil, fit.MustProfile(), nil, nil, "", nil).Decode

	first, err := action.Run(t.Context(), sess, watchsession.PathSettings)
	if err != nil {
		t.Fatal(err)
	}

	second, err := action.Run(t.Context(), sess, watchsession.PathSettings)
	if err != nil || len(first) == 0 || !reflect.DeepEqual(first, second) || d.reads != 2 {
		t.Fatalf("fresh decode reads=%d error=%v", d.reads, err)
	}

	if _, err := sess.ReadCached(t.Context(), watchsession.PathSettings); err != nil || d.reads != 2 {
		t.Fatalf("decode did not populate shared cache: reads=%d error=%v", d.reads, err)
	}
}

func TestDeleteFilePreviewRefusesWhatRunRefuses(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Watch(t)
	sess := watchsession.New(dev)

	t.Cleanup(func() { _ = sess.Close() })

	for _, p := range []string{"GARMIN/Settings", watchsession.PathSettings} {
		_, preview := (watch.DeleteFileAction{}).Preview(t.Context(), sess, p)
		run := (watch.DeleteFileAction{}).Run(t.Context(), sess, p)

		if !errors.Is(preview, device.ErrInvalidArgument) || run == nil || run.Error() != preview.Error() {
			t.Errorf("%s: preview=%v run=%v, want the same refusal", p, preview, run)
		}
	}

	entry, err := watch.DeleteFileAction{}.Preview(t.Context(), sess, "GARMIN/notes.txt")
	if err != nil || entry.Name != "notes.txt" {
		t.Fatalf("file=%+v error=%v", entry, err)
	}

	if err := (watch.DeleteFileAction{}).Run(t.Context(), sess, "GARMIN/notes.txt"); err != nil {
		t.Fatal(err)
	}

	if _, err := sess.Stat(t.Context(), "GARMIN/notes.txt"); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("deleted file: %v", err)
	}
}
