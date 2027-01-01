package contracts

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// What differs from run to run.
var (
	timeOfNow  = regexp.MustCompile(`"(applied|created|modified)":( *)"20[^"]+"`)
	snapshotID = regexp.MustCompile(`"(id|from)":( *)"20[0-9-]+"`)
	randomName = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
)

func withCourses(tb testing.TB) string {
	tb.Helper()

	root := testdump.NavigationRoot(tb)
	testdump.NavigationCourseInput(tb, root)

	return root
}

func withFolder(name string) func(testing.TB) string {
	return func(tb testing.TB) string {
		tb.Helper()

		root := testdump.Root(tb)
		if err := os.Mkdir(filepath.Join(root, "GARMIN", name), 0o750); err != nil {
			tb.Fatal(err)
		}

		return root
	}
}

// sportFile is an activity profile of a sport, by its number in the FIT profile.
func sportFile(t *testing.T, sport uint8) string {
	t.Helper()

	b := fit.NewBuilder(2100, true)
	if err := b.Write(12, []fit.FieldDef{{Num: 0, Size: 1, BaseType: fit.BaseEnum}}, map[uint8]any{0: sport}); err != nil {
		t.Fatal(err)
	}

	return string(b.Bytes())
}

// The tests of the page draw these answers, each the answer to the last request.
func TestThePageTestsHaveRealAnswers(t *testing.T) {
	t.Parallel()

	const (
		course   = "POST /api/navigation/course?name=Park%20loop.gpx " + testdump.NavigationGPX
		places   = "POST /api/navigation/places?name=Park%20loop.gpx " + testdump.NavigationGPX
		snapshot = "POST " + snapshotsPath
		change   = `POST /api/settings/apply {"changes":[{"mesg":"2","field":"12","value":"off"},{"mesg":"222","field":"2","index":1,"value":1}]}`
		profile  = "POST /api/file?path=GARMIN/Sports/Walk.fit "
	)

	for name, tt := range map[string]struct {
		watch    func(testing.TB) string
		requests []string // METHOD PATH BODY
	}{
		"activity":           {testdump.HealthRoot, []string{"GET " + healthFixtureActivityURL}},
		"challenges":         {testdump.Root, []string{"GET /api/health/challenges"}},
		"connect-activities": {testdump.Root, []string{"GET /api/connect/activities?limit=5"}},
		"connect-activity":   {testdump.Root, []string{"GET " + connectActivityPath}},
		"crashes":            {testdump.UpkeepRoot, []string{"GET " + upkeepCrashesRoute}},
		"day":                {testdump.HealthRoot, []string{"GET " + healthFixtureDayURL}},
		"diff":               {withFolder("Sports"), []string{profile + sportFile(t, 1), snapshot, profile + sportFile(t, 2), "GET /api/settings/diff?to=watch"}},
		"gear":               {testdump.Root, []string{"GET /api/gear"}},
		"goals":              {testdump.Root, []string{"GET /api/health/goals?status=active"}},
		"hydration":          {testdump.Root, []string{`POST /api/health/hydration {"ml":300,"date":"2000-01-02"}`}},
		"import":             {testdump.Root, []string{"POST /api/connect/import?name=ride.tcx <TrainingCenterDatabase></TrainingCenterDatabase>"}},
		"navigation":         {withCourses, []string{course, places, "GET /api/navigation"}},
		"pending":            {withFolder("NewFiles"), []string{change, "GET /api/files/pending"}},
		"satellite":          {testdump.UpkeepRoot, []string{"GET /api/upkeep/satellite"}},
		"sent-course":        {withCourses, []string{course}},
		"sent-places":        {withCourses, []string{places}},
		"snapshots":          {testdump.Root, []string{snapshot, "GET " + snapshotsPath}},
		"storage":            {testdump.UpkeepRoot, []string{"GET /api/upkeep/storage"}},
		"verify":             {withFolder("NewFiles"), []string{change, "GET /api/settings/verify"}},
		"weigh-ins":          {testdump.Root, []string{"GET /api/health/weight?date=2000-01-02"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := tt.watch(t)
			ts := serveContractRoot(t, signedInHost(t, testdump.HealthClient(t, "")), func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			var data []byte

			for _, request := range tt.requests {
				method, rest, _ := strings.Cut(request, " ")
				path, body, _ := strings.Cut(rest, " ")
				_, data = contractAnswer(t, ts, method, path, body, http.StatusOK)
			}

			data = timeOfNow.ReplaceAll(data, []byte(`"$1":$2"2027-01-01T12:00:00Z"`))
			data = snapshotID.ReplaceAll(data, []byte(`"$1":$2"20270101-120000-1"`))
			data = randomName.ReplaceAll(data, []byte("00000000-0000-4000-8000-000000000000"))

			file := filepath.Join("..", "ui", "answers", name+".json")
			if want, err := os.ReadFile(file); err != nil || !bytes.Equal(data, want) {
				t.Errorf("%s is not the answer (%v):\n%s", file, err, data)
			}
		})
	}
}
