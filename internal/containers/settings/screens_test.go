package settings

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// sportsDevice lists files by name and fails to read the one called failing.
type sportsDevice struct {
	device.Device

	failing string
	err     error
}

func (d sportsDevice) List(ctx context.Context, dir string) ([]device.Entry, error) {
	entries, err := d.Device.List(ctx, dir)
	slices.SortFunc(entries, func(a, b device.Entry) int { return strings.Compare(a.Name, b.Name) })

	return entries, err
}

func (d sportsDevice) Read(ctx context.Context, p string) ([]byte, error) {
	if path.Base(p) == d.failing {
		return nil, d.err
	}

	return d.Device.Read(ctx, p)
}

// sportsFolder is a watch with the activities "Walk" and "bike", a broken file,
// a folder and a file of another kind.
func sportsFolder(t *testing.T) sportsDevice {
	t.Helper()

	root := testdump.Root(t)
	testdump.ActivityProfile(t, root)

	sports := filepath.Join(root, "GARMIN", "Sports")

	b := fit.NewBuilder(2100, true)
	if err := b.Write(12, []fit.FieldDef{{Num: 3, Size: 8, BaseType: fit.BaseString}, {Num: 0, Size: 1, BaseType: fit.BaseEnum}}, map[uint8]any{3: "bike", 0: 2}); err != nil {
		t.Fatal(err)
	}

	err := errors.Join(
		os.Mkdir(filepath.Join(sports, "Old.fit"), 0o750),
		os.Rename(filepath.Join(sports, "WalkingWalk.fit"), filepath.Join(sports, "A_Walk.FIT")),
		os.WriteFile(filepath.Join(sports, "B_Ride.fit"), b.Bytes(), 0o600),
		os.WriteFile(filepath.Join(sports, "Z_Broken.fit"), []byte("broken"), 0o600),
		os.WriteFile(filepath.Join(sports, "notes.txt"), []byte("notes"), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	return sportsDevice{Device: dev}
}

func TestScreensListsTheProfilesByName(t *testing.T) {
	t.Parallel()

	sess := watchsession.New(sportsFolder(t))
	screens := New(fit.MustProfile(), nil, nil).Screens

	got, err := screens.Run(t.Context(), sess, "")
	if err != nil {
		t.Fatal(err)
	}

	const heartRate = "heart rate"

	walk := ActivityProfile{File: "A_Walk.FIT", Name: "Walk", Sport: "walking", SubSport: "generic", Screens: []DataScreen{
		{Kind: dataPage, On: true, Fields: []string{"timer", "distance", "pace", heartRate}},
		{Kind: dataPage, On: true, Fields: []string{"timer", "steps", "calories", heartRate}},
		{Kind: dataPage, Fields: []string{"heart rate zone", heartRate, "average heart rate"}},
		{Kind: "heart rate gauge", On: true, Fields: []string{"heart rate zone", heartRate, "average heart rate"}},
	}}

	want := []ActivityProfile{
		{File: "Z_Broken.fit", Screens: []DataScreen{}, Error: "fit: not a FIT file"},
		{File: "B_Ride.fit", Name: "bike", Sport: "cycling", Screens: []DataScreen{}},
		walk,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("profiles = %+v\nwant       %+v", got, want)
	}

	for _, query := range []string{"wALK", "Walking", "a_walk"} {
		if got, err := screens.Run(t.Context(), sess, query); err != nil || !reflect.DeepEqual(got, []ActivityProfile{walk}) {
			t.Fatalf("profiles for %q = %+v, error = %v", query, got, err)
		}
	}
}

// The caller drops a lost watch only when it is told about it; any other
// failure concerns one file.
func TestScreensTellsALostWatchFromAnUnreadableFile(t *testing.T) {
	t.Parallel()

	dev := sportsFolder(t)
	dev.failing, dev.err = "B_Ride.fit", device.ErrDisconnected

	if got, err := New(fit.MustProfile(), nil, nil).Screens.Run(t.Context(), watchsession.New(dev), ""); !errors.Is(err, device.ErrDisconnected) {
		t.Fatalf("lost watch: profiles = %+v, error = %v", got, err)
	}

	dev.err = device.ErrBusy

	got, err := New(fit.MustProfile(), nil, nil).Screens.Run(t.Context(), watchsession.New(dev), "")
	if err != nil || len(got) != 3 || !slices.ContainsFunc(got, func(p ActivityProfile) bool {
		return p.File == "B_Ride.fit" && strings.Contains(p.Error, device.ErrBusy.Error())
	}) {
		t.Fatalf("unreadable file: profiles = %+v, error = %v", got, err)
	}
}

func TestScreensWithoutAnActivityFolder(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	got, err := New(fit.MustProfile(), nil, nil).Screens.Run(t.Context(), watchsession.New(dev), "")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("profiles = %#v, error = %v", got, err)
	}
}

func TestScreensFollowThePositionAndCount(t *testing.T) {
	t.Parallel()

	type screen struct{ enabled, count, position, kind, hidden, first, second any }

	b := fit.NewBuilder(2100, true)

	for _, s := range []screen{
		{enabled: 1, count: 2, kind: 32, first: 87, second: 84},                 // no position
		{enabled: 1, count: 1, position: 2, kind: 0, first: 56, second: 6},      // a left over entry
		{enabled: 1, count: 9, position: 1, kind: 128, first: 9999, second: 48}, // unknown page and field, a count too high
		{enabled: 1, count: 2, position: 0, kind: 20, hidden: 1, second: 13},    // hidden, an empty entry
		{}, // an unused slot
	} {
		err := b.Write(mesgDataScreen, []fit.FieldDef{
			{Num: screenFields, Size: 4, BaseType: fit.BaseUint16},
			{Num: screenEnabled, Size: 1, BaseType: fit.BaseEnum},
			{Num: screenFieldCount, Size: 1, BaseType: fit.BaseUint8},
			{Num: screenPosition, Size: 1, BaseType: fit.BaseUint8},
			{Num: screenKind, Size: 1, BaseType: fit.BaseEnum},
			{Num: screenHidden, Size: 1, BaseType: fit.BaseEnum},
		}, map[uint8]any{
			screenFields: []any{s.first, s.second}, screenEnabled: s.enabled, screenFieldCount: s.count,
			screenPosition: s.position, screenKind: s.kind, screenHidden: s.hidden,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	got := ActivityProfile{File: "Fixture.fit", Screens: []DataScreen{}}
	ScreensAction{fit.MustProfile()}.decode(&got, b.Bytes())

	want := ActivityProfile{File: "Fixture.fit", Screens: []DataScreen{
		{Kind: dataPage, Fields: []string{"heart rate"}},
		{Kind: "kind 128", On: true, Fields: []string{"field 9999", "speed"}},
		{Kind: dataPage, On: true, Fields: []string{"timer"}},
		{Kind: "lap banner", On: true, Fields: []string{"last lap time", "last lap distance"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("profile = %+v\nwant      %+v", got, want)
	}
}

type lostSports struct{ device.Device }

func (lostSports) List(context.Context, string) ([]device.Entry, error) {
	return nil, device.ErrDisconnected
}

// The caller drops a lost watch only when it is told about it.
func TestScreensReportsALostWatch(t *testing.T) {
	t.Parallel()

	sess := watchsession.New(lostSports{})

	if _, err := New(fit.MustProfile(), nil, nil).Screens.Run(t.Context(), sess, ""); !errors.Is(err, device.ErrDisconnected) {
		t.Fatalf("error = %v", err)
	}
}
