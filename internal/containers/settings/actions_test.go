package settings

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type actionDevice struct {
	device.Device
	reads map[string]int
}

func (d *actionDevice) Read(ctx context.Context, path string) ([]byte, error) {
	d.reads[path]++
	return d.Device.Read(ctx, path)
}

func actionFixture(t *testing.T) (*watchsession.Session, *actionDevice) {
	t.Helper()

	d, err := device.NewDirFS(testdump.Root(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	if err := d.Mkdir(t.Context(), PathNewFiles); err != nil {
		t.Fatal(err)
	}

	counter := &actionDevice{Device: d, reads: map[string]int{}}

	return watchsession.New(counter), counter
}

func TestActionsShareSessionCacheAndInvalidateAfterApply(t *testing.T) {
	t.Parallel()
	sess, d := actionFixture(t)
	profile := fit.MustProfile()

	read := NewReadAction(profile)
	for range 2 {
		if view, err := read.Run(t.Context(), sess); err != nil || len(view.Rows()) == 0 {
			t.Fatalf("read=%+v error=%v", view, err)
		}
	}

	if d.reads[PathSettings] != 1 {
		t.Fatalf("repeated read missed shared cache: %v", d.reads)
	}

	fields, err := NewSchemaAction(profile).Run("deviceSettings")
	if err != nil || len(fields) == 0 {
		t.Fatalf("schema=%v error=%v", fields, err)
	}

	result, err := NewApplyAction(profile).Run(t.Context(), sess, []Change{{Mesg: "2", Field: "58", Value: 1500}})
	if err != nil || len(result.Changes) != 1 {
		t.Fatalf("apply=%+v error=%v", result, err)
	}

	if d.reads[PathSettings] != 1 {
		t.Fatalf("apply bypassed shared cache: %v", d.reads)
	}

	if _, err := read.Run(t.Context(), sess); err != nil {
		t.Fatal(err)
	}

	if d.reads[PathSettings] != 2 {
		t.Fatalf("write failed to invalidate read cache: %v", d.reads)
	}
}

func TestApplyPreservesRequiredXMLAndExistingNewFiles(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, missing string }{
		{name: "metadata", missing: watchsession.PathDeviceXML},
		{name: "queue directory", missing: PathNewFiles},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sess, d := actionFixture(t)
			if err := d.Delete(t.Context(), test.missing); err != nil {
				t.Fatal(err)
			}

			result, err := NewApplyAction(fit.MustProfile()).Run(t.Context(), sess, []Change{{Mesg: "2", Field: "58", Value: 1500}})
			if result != nil || !errors.Is(err, device.ErrNotFound) {
				t.Fatalf("missing %s changed policy: result=%+v error=%v", test.missing, result, err)
			}
		})
	}
}

func TestPlanWritesNothingAndMarksValuesAlreadySet(t *testing.T) {
	t.Parallel()

	sess, d := actionFixture(t)
	profile := fit.MustProfile()

	view, err := NewReadAction(profile).Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	current, other := undocumentedScalar(t, view)
	field := strconv.Itoa(int(current.FieldNum))

	result, err := NewApplyAction(profile).Plan(t.Context(), sess, []Change{
		{Mesg: "2", Field: field, Value: current.Raw},
		{Mesg: "2", Field: field, Value: other},
	})
	if err != nil {
		t.Fatal(err)
	}

	if !result.DryRun || result.Path != "" || result.Bytes == 0 || len(result.Changes) != 2 {
		t.Fatalf("plan result = %+v", result)
	}

	if !result.Changes[0].AlreadySet || result.Changes[1].AlreadySet {
		t.Fatalf("alreadySet = %v, %v; want true, false", result.Changes[0].AlreadySet, result.Changes[1].AlreadySet)
	}

	entries, err := d.List(t.Context(), PathNewFiles)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatalf("dry run wrote %d files to %s", len(entries), PathNewFiles)
	}
}

// undocumentedScalar returns an undocumented deviceSettings field with an
// integer value, which a change addresses by number and sends unscaled, and a
// different value that fits the same byte.
func undocumentedScalar(t *testing.T, view *View) (Row, int64) {
	t.Helper()

	for _, r := range view.Rows() {
		raw, ok := r.Raw.(int64)
		if !ok {
			if u, isUint := r.Raw.(uint64); isUint && u < 200 {
				raw, ok = int64(u), true
			}
		}

		if r.MesgNum != 2 || r.Known || !ok || raw < 0 || raw >= 200 {
			continue
		}

		return Row{MesgNum: r.MesgNum, FieldNum: r.FieldNum, Raw: raw}, raw + 1
	}

	t.Fatal("fixture has no undocumented integer deviceSettings field")

	return Row{}, 0
}

func TestSameRawMatchesOnlyEqualIntegers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		prev any
		raw  int64
		want bool
	}{
		{name: "signed", prev: int64(-3), raw: -3, want: true},
		{name: "unsigned", prev: uint64(7), raw: 7, want: true},
		{name: "different", prev: uint64(7), raw: 8},
		{name: "invalid", prev: nil, raw: 0},
		{name: "float", prev: 7.0, raw: 7},
		{name: "string", prev: "7", raw: 7},
		{name: "array", prev: []any{uint64(7)}, raw: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := sameRaw(test.prev, test.raw); got != test.want {
				t.Fatalf("sameRaw(%v, %d) = %v; want %v", test.prev, test.raw, got, test.want)
			}
		})
	}
}
