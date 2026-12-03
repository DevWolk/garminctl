package apps

import (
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

	res, in := arrangeIn(t, sess, Arrangement{Kind: kindActivity, Order: []string{"Bike", fixtureYoga}})

	want := []string{"Bike", fixtureYoga, fixtureWalk, "Run", fixtureTreadmill, fixtureTreadmill, "Fixture Routes"}
	if res.Layout != LayoutRegistry || !slices.Equal(res.Order, want) || res.Backup == "" || len(in) != len(out) {
		t.Fatalf("result=%+v, %d bytes for %d", res, len(in), len(out))
	}

	after := parseFixture(t, in)
	checkOnlyKindMoved(t, before, after, kindActivity)

	if got := names(after, kindActivity); !slices.Equal(got, want) {
		t.Fatalf("activities=%v", got)
	}

	if _, err := (ArrangeAction{}).Run(t.Context(), sess, Arrangement{Kind: kindActivity, Order: []string{fixtureWalk}}); err == nil || !strings.Contains(err.Error(), "waiting for the unplug") || d.writes != 1 {
		t.Fatalf("second arrangement over a pending IN.BIN: %v, writes=%d", err, d.writes)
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

	changes, err := (PendingRegistryAction{}).Run(t.Context(), sess)
	if err != nil || len(changes) != 0 {
		t.Fatalf("pending=%v %v", changes, err)
	}

	if _, err := (VisibilityAction{}).Run(t.Context(), sess, "activity:"+fixtureWalk, true); err == nil || !strings.Contains(err.Error(), "app arrangement") {
		t.Fatalf("visibility over a request-layout IN.BIN: %v", err)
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
		{Arrangement{Kind: kindActivity, Favourite: []string{fixtureWalk}}, "no known favourite field"},
		{Arrangement{Kind: kindActivity}, "name entries"},
		{Arrangement{Kind: "watchface2", Order: []string{fixtureWalk}}, `no "watchface2" entries`},
		{Arrangement{Kind: kindActivity, Order: []string{fixtureTreadmill}}, "matches several"},
		{Arrangement{Kind: kindActivity, Order: []string{"Swim"}}, "is not a activity"},
		{Arrangement{Kind: kindActivity, Order: []string{fixtureWalk, "walk"}}, "named twice"},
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
