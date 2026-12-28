package apps

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	kindActivity     = "activity"
	fixtureYoga      = "Yoga"
	fixtureWalk      = "Walk"
	fixtureTreadmill = "Treadmill"
	fixtureBike      = "Bike"
	fixtureRun       = "Run"
	fixtureRoutes    = "Fixture Routes"
	fixtureWalkID    = "c0ffee15-600d-5403-0000-000000000000"
)

func names(apps []App, kind string) []string {
	var out []string

	for _, a := range apps {
		if a.TypeName == kind {
			out = append(out, a.Name)
		}
	}

	return out
}

func parseFixture(t *testing.T, out []byte) []App {
	t.Helper()

	apps, err := ParseAppsConfig(out)
	if err != nil {
		t.Fatal(err)
	}

	return apps
}

// arrangeIn runs an arrangement and returns the IN.BIN it wrote.
func arrangeIn(t *testing.T, sess *watchsession.Session, a Arrangement) (*ArrangeResult, []byte) {
	t.Helper()

	res, err := (ArrangeAction{}).Run(t.Context(), sess, a)
	if err != nil {
		t.Fatal(err)
	}

	in, err := sess.ReadFile(t.Context(), PathAppsIn)
	if err != nil {
		t.Fatal(err)
	}

	return res, in
}

// checkOnlyKindMoved fails when an entry of another kind changed or moved.
func checkOnlyKindMoved(t *testing.T, before, after []App, kind string) {
	t.Helper()

	if len(after) != len(before) {
		t.Fatalf("IN.BIN has %d entries, OUT.BIN %d", len(after), len(before))
	}

	for i := range before {
		if before[i].TypeName != after[i].TypeName || (before[i].TypeName != kind && before[i] != after[i]) {
			t.Fatalf("entry %d moved: %+v -> %+v", i, before[i], after[i])
		}
	}
}

// checkRequestEntries matches each request entry with the registry, checks the
// favourite flags and returns the activity names in order.
func checkRequestEntries(t *testing.T, before []App, req []requestEntry, favourites map[string]bool) []string {
	t.Helper()

	byID := map[string]App{}
	for _, a := range before {
		byID[a.ID+a.TypeName] = a
	}

	var activities []string

	for _, r := range req {
		a, found := byID[r.id+appTypeNames[r.kind]]
		if !found || a.Hidden != r.disabled {
			t.Fatalf("entry %+v does not match the registry", r)
		}

		if a.TypeName != kindActivity {
			continue
		}

		activities = append(activities, a.Name)

		if fav, named := favourites[a.Name]; r.set != named || r.favourite != fav {
			t.Fatalf("%s favourite=%+v, want named=%v %v", a.Name, r, named, fav)
		}
	}

	return activities
}

func TestArrangeRegistryLayoutReordersOneKind(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, out, _ := registryFixture(t)
	sess := watchsession.New(d)
	before := parseFixture(t, out)

	res, in := arrangeIn(t, sess, Arrangement{Kind: kindActivity, Order: []string{fixtureBike, fixtureYoga}})

	want := []string{fixtureBike, fixtureYoga, fixtureWalk, fixtureRun, fixtureTreadmill, fixtureTreadmill, fixtureRoutes}
	if res.Layout != LayoutRegistry || !slices.Equal(res.Order, want) || res.Backup == "" || len(in) != len(out) {
		t.Fatalf("result=%+v, %d bytes for %d", res, len(in), len(out))
	}

	after := parseFixture(t, in)
	checkOnlyKindMoved(t, before, after, kindActivity)

	if got := names(after, kindActivity); !slices.Equal(got, want) {
		t.Fatalf("activities=%v", got)
	}

	if _, err := (ArrangeAction{}).Run(t.Context(), sess, Arrangement{Layout: LayoutRequest, Kind: kindActivity, Order: []string{fixtureWalk}}); err == nil || !strings.Contains(err.Error(), "cannot be added") || d.writes != 1 {
		t.Fatalf("request layout over a pending IN.BIN: %v, writes=%d", err, d.writes)
	}
}

// TestChangesOfOneUnplugAddUp queues an order, a hidden entry and favourites
// one after the other and wants all of them in the last IN.BIN.
func TestChangesOfOneUnplugAddUp(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, out, _ := registryFixture(t)
	sess := watchsession.New(d)

	arrangeIn(t, sess, Arrangement{Kind: kindActivity, Order: []string{fixtureBike}, Favourite: []string{fixtureYoga, fixtureWalk}})

	if _, err := (VisibilityAction{}).Run(t.Context(), sess, "activity:"+fixtureWalk, true); err != nil {
		t.Fatal(err)
	}

	arrangeIn(t, sess, Arrangement{Kind: "glance", Order: []string{"Stress"}})

	res, in := arrangeIn(t, sess, Arrangement{Kind: kindActivity, Order: []string{fixtureYoga}, Unfavourite: []string{fixtureYoga}})
	if !slices.Equal(res.Favourite, []string{fixtureWalk}) || !slices.Equal(res.Order[:3], []string{fixtureYoga, fixtureBike, fixtureWalk}) {
		t.Fatalf("result=%+v", res)
	}

	queued, err := os.ReadFile(filepath.Join(filepath.Dir(res.Backup), "IN.BIN"))
	if err != nil || slices.Equal(queued, in) {
		t.Fatalf("the backup must hold the earlier IN.BIN: %v", err)
	}

	want := registryFixtureApps()
	for i := range want {
		if want[i].name == fixtureWalk {
			want[i].hidden, want[i].favourite = true, true
		}
	}

	moveFirst(want, 8, fixtureBike)
	moveFirst(want, 8, fixtureYoga)
	moveFirst(want, 2, "Stress")

	if string(in) != string(encodeRegistryFixture(t, want)) {
		t.Fatalf("IN.BIN = %+v", parseFixture(t, in))
	}

	changes, err := (PendingRegistryAction{}).Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	after := parseFixture(t, in)

	wantChanges := &PendingChanges{
		Entries: []AppChange{{ID: fixtureWalkID, Name: fixtureWalk, TypeName: kindActivity, Hidden: new(true), Favourite: new(true)}},
		Order:   []KindOrder{{TypeName: "glance", Apps: orderApps(after, "glance")}, {TypeName: kindActivity, Apps: orderApps(after, kindActivity)}},
	}
	if !reflect.DeepEqual(changes, wantChanges) {
		t.Fatalf("pending = %+v\nwant %+v", changes, wantChanges)
	}

	if now, err := sess.ReadFile(t.Context(), PathAppsConfig); err != nil || string(now) != string(out) {
		t.Fatalf("OUT.BIN changed: %v", err)
	}
}

// TestAMoveBuildsOnTheQueuedOrder moves entries next to others after another
// order was queued, as the web page does.
func TestAMoveBuildsOnTheQueuedOrder(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, _, _ := registryFixture(t)
	sess := watchsession.New(d)

	arrangeIn(t, sess, Arrangement{Kind: kindActivity, Order: []string{fixtureBike, fixtureYoga}})

	res, _ := arrangeIn(t, sess, Arrangement{Kind: kindActivity, Order: []string{fixtureRun, fixtureRoutes}, Before: fixtureYoga})
	if want := []string{fixtureBike, fixtureRun, fixtureRoutes, fixtureYoga, fixtureWalk, fixtureTreadmill, fixtureTreadmill}; !slices.Equal(res.Order, want) {
		t.Fatalf("order = %q, want %q", res.Order, want)
	}

	if _, err := (ArrangeAction{}).Run(t.Context(), sess, Arrangement{Kind: kindActivity, Order: []string{"Swim"}}); err == nil || !strings.Contains(err.Error(), "waiting in GARMIN/Apps/IN.BIN") {
		t.Fatalf("a missing entry of the queue: %v", err)
	}
}

// TestEntriesWithOneID keeps every slot filled when two entries share kind and id.
func TestEntriesWithOneID(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, _, _ := registryFixture(t)

	apps := registryFixtureApps()
	for i := range apps {
		if apps[i].name == fixtureYoga {
			apps[i].id = fixtureWalkID
		}
	}

	if err := d.Device.Write(t.Context(), PathAppsConfig, encodeRegistryFixture(t, apps)); err != nil {
		t.Fatal(err)
	}

	res, in := arrangeIn(t, watchsession.New(d), Arrangement{Kind: kindActivity, Order: []string{fixtureYoga}, Favourite: []string{fixtureYoga}})
	if len(parseFixture(t, in)) != len(apps) || !slices.Equal(res.Order[:2], []string{fixtureYoga, fixtureWalk}) || !slices.Equal(res.Favourite, []string{fixtureYoga}) {
		t.Fatalf("result = %+v", res)
	}
}

// TestAnUndoneChangeLeavesNoQueue treats an IN.BIN equal to OUT.BIN, and an
// empty one, as nothing waiting.
func TestAnUndoneChangeLeavesNoQueue(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, _, _ := registryFixture(t)
	sess := watchsession.New(d)

	arrangeIn(t, sess, Arrangement{Kind: kindActivity, Favourite: []string{fixtureWalk}})
	arrangeIn(t, sess, Arrangement{Kind: kindActivity, Unfavourite: []string{fixtureWalk}})
	arrangeIn(t, sess, Arrangement{Layout: LayoutRequest, Kind: kindActivity, Favourite: []string{fixtureWalk}})

	if err := d.Device.Write(t.Context(), PathAppsIn, nil); err != nil {
		t.Fatal(err)
	}

	changes, err := (PendingRegistryAction{}).Run(t.Context(), watchsession.New(d))
	if err != nil || len(changes.Entries)+len(changes.Order) != 0 {
		t.Fatalf("pending = %+v, %v", changes, err)
	}
}

// moveFirst puts the named entry before the others of its kind.
func moveFirst(apps []registryFixtureApp, kind uint64, name string) {
	first := slices.IndexFunc(apps, func(a registryFixtureApp) bool { return a.kind == kind })
	at := slices.IndexFunc(apps, func(a registryFixtureApp) bool { return a.kind == kind && a.name == name })
	moved := apps[at]
	copy(apps[first+1:at+1], apps[first:at])
	apps[first] = moved
}

func orderApps(apps []App, kind string) []OrderApp {
	var out []OrderApp

	for _, a := range apps {
		if a.TypeName == kind {
			out = append(out, OrderApp{ID: a.ID, Name: a.Name})
		}
	}

	return out
}

func TestArrangeRefusesAnEntryWithoutAFavouriteField(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, out, _ := registryFixture(t)

	short, err := rewriteApps(out, func(_ App, f []pbField) ([]pbField, error) {
		return slices.DeleteFunc(f, func(x pbField) bool { return x.num == fieldFavourite }), nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := d.Device.Write(t.Context(), PathAppsConfig, short); err != nil {
		t.Fatal(err)
	}

	_, err = (ArrangeAction{}).Run(t.Context(), watchsession.New(d), Arrangement{Kind: kindActivity, Favourite: []string{fixtureWalk}})
	if err == nil || !strings.Contains(err.Error(), "no favourite field") || d.writes != 0 {
		t.Fatalf("error=%v writes=%d", err, d.writes)
	}
}

func TestArrangeRequestLayoutListsEveryEntry(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, out, _ := registryFixture(t)
	sess := watchsession.New(d)
	before := parseFixture(t, out)

	res, in := arrangeIn(t, sess, Arrangement{Layout: LayoutRequest, Kind: "Activity", Order: []string{fixtureYoga}, Favourite: []string{fixtureWalk}, Unfavourite: []string{fixtureYoga}})
	if !slices.Equal(res.Favourite, []string{fixtureWalk}) || res.Order[0] != fixtureYoga {
		t.Fatalf("result=%+v", res)
	}

	req, ok := parseRequestLayout(in)
	if !ok || len(req) != len(before) {
		t.Fatalf("request layout: ok=%v entries=%d want %d", ok, len(req), len(before))
	}

	activities := checkRequestEntries(t, before, req, map[string]bool{fixtureWalk: true, fixtureYoga: false})
	if activities[0] != fixtureYoga || activities[1] != fixtureWalk {
		t.Fatalf("activities=%v", activities)
	}
}

// TestARequestLayoutTakesNoMoreChanges keeps a pending request-layout IN.BIN
// whole and lists what it will do.
func TestARequestLayoutTakesNoMoreChanges(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, _, _ := registryFixture(t)
	sess := watchsession.New(d)

	_, in := arrangeIn(t, sess, Arrangement{Layout: LayoutRequest, Kind: kindActivity, Order: []string{fixtureYoga}, Favourite: []string{fixtureWalk}})

	want := registryFixtureApps()
	moveFirst(want, 8, fixtureYoga)

	changes, err := (PendingRegistryAction{}).Run(t.Context(), sess)
	if err != nil {
		t.Fatal(err)
	}

	wantChanges := &PendingChanges{
		Entries: []AppChange{{ID: fixtureWalkID, Name: fixtureWalk, TypeName: kindActivity, Favourite: new(true)}},
		Order:   []KindOrder{{TypeName: kindActivity, Apps: orderApps(parseFixture(t, encodeRegistryFixture(t, want)), kindActivity)}},
	}
	if !reflect.DeepEqual(changes, wantChanges) {
		t.Fatalf("pending = %+v\nwant %+v", changes, wantChanges)
	}

	const refusal = "request-layout arrangement"

	if _, err := (VisibilityAction{}).Run(t.Context(), sess, "activity:"+fixtureWalk, true); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("visibility: %v", err)
	}

	if _, err := (ArrangeAction{}).Run(t.Context(), sess, Arrangement{Kind: kindActivity, Order: []string{fixtureWalk}}); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("registry layout: %v", err)
	}

	if now, err := sess.ReadFile(t.Context(), PathAppsIn); err != nil || string(now) != string(in) || d.writes != 1 {
		t.Fatalf("IN.BIN changed: %v, %d writes", err, d.writes)
	}
}

func TestArrangeRefusals(t *testing.T) { //nolint:paralleltest // registryCache changes process cache-directory environment
	registryCache(t)

	d, _, _ := registryFixture(t)
	sess := watchsession.New(d)

	for _, test := range []struct {
		a    Arrangement
		want string
	}{
		{Arrangement{Layout: "xml", Kind: kindActivity, Order: []string{fixtureWalk}}, "layout is"},
		{Arrangement{Kind: kindActivity}, "name entries"},
		{Arrangement{Kind: "watchface2", Order: []string{fixtureWalk}}, `no "watchface2" entries`},
		{Arrangement{Kind: kindActivity, Order: []string{fixtureTreadmill}}, "name one as kind:id: activity:c0ffee15-600d-5401"},
		{Arrangement{Kind: kindActivity, Order: []string{"Swim"}}, `no activity entry "Swim"`},
		{Arrangement{Kind: kindActivity, Order: []string{fixtureWalk, "walk"}}, "named twice"},
		{Arrangement{Kind: kindActivity, Before: fixtureWalk, Favourite: []string{fixtureYoga}}, "to move before"},
		{Arrangement{Kind: kindActivity, Order: []string{fixtureWalk}, Before: fixtureWalk}, "before itself"},
		{Arrangement{Kind: kindActivity, Order: []string{fixtureWalk}, Before: "Swim"}, `no activity entry "Swim"`},
		{Arrangement{Layout: LayoutRequest, Kind: kindActivity, Favourite: []string{fixtureWalk}, Unfavourite: []string{fixtureWalk}}, "named twice"},
	} {
		if _, err := (ArrangeAction{}).Run(t.Context(), sess, test.a); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%+v: %v, want %q", test.a, err, test.want)
		}
	}

	if d.writes != 0 {
		t.Fatalf("a refused arrangement wrote %d files", d.writes)
	}
}
