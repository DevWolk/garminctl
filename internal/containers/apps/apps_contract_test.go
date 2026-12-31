package apps

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/ciq"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const appModeKey = "Mode"

func TestAppDTOZeroContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		in   any
		want string
	}{
		{name: "app", in: App{}, want: `{"id":"","type":0,"typeName":"","name":"","hidden":false,"native":false}`},
		{name: "settings", in: AppSettings{}, want: `{"app":{"id":"","type":0,"typeName":"","name":"","hidden":false,"native":false},"path":"","items":null}`},
		{name: "change", in: AppChange{}, want: `{"id":"","name":"","typeName":""}`},
		{name: "change to off", in: AppChange{Hidden: new(false), Favourite: new(false)}, want: `{"id":"","name":"","typeName":"","hidden":false,"favourite":false}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := json.Marshal(test.in)
			if err != nil || string(got) != test.want {
				t.Fatalf("JSON=%s error=%v want=%s", got, err, test.want)
			}
		})
	}
}

// knownForm is a store that is not asked, since the form of the synthetic watch face
// was read before.
func knownForm(t *testing.T) *ciqstore.Client {
	t.Helper()

	forms := t.TempDir()
	testdump.AppForm(t, forms)

	return ciqstore.New(testdump.Offline{}, forms)
}

func TestAppSettingsEditContracts(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Apps(t)
	sess := appTestSession(t, dev)
	apply := New(knownForm(t), backups(t)).ApplySettings

	const path = "GARMIN/Apps/SETTINGS/" + testdump.AppRef + ".SET"

	before, err := dev.Read(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct { //nolint:paralleltest // invalid edits share one Session and compare the same original bytes
		name string
		key  string
		in   any
		want string
	}{
		{name: "read only", key: "Locked", in: 2, want: "Locked: read-only (informational)"},
		{name: "missing key", key: "Missing", in: 2, want: `Fixture Face has no setting "Missing"`},
		{name: "invalid option", key: appModeKey, in: "missing", want: `Mode: no option matches "missing"`},
		{name: "text limit", key: "Title", in: "longer than twelve", want: "Title: longer than 12 characters"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := apply.Run(t.Context(), sess, testdump.AppRef, map[string]any{test.key: test.in}); err == nil || err.Error() != test.want {
				t.Fatalf("error=%v, want %s", err, test.want)
			}

			after, err := dev.Read(t.Context(), path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("failed edit changed bytes: %v", err)
			}
		})
	}

	updated, err := apply.Run(t.Context(), sess, "face", map[string]any{appModeKey: "Night"})
	if want := []AppSettingItem{{Key: appModeKey, Label: "Display mode", Type: "select", Value: int32(2), ValueLabel: "Night", Options: 2}}; err != nil || !reflect.DeepEqual(updated.Items, want) {
		t.Fatalf("updated=%+v error=%v, want only %+v", updated, err, want)
	}

	after, err := dev.Read(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}

	value, err := ciq.Decode(after)
	if err != nil {
		t.Fatal(err)
	}

	expected := ciq.Dict{
		{Key: appModeKey, Value: int32(2)},
		{Key: "Enabled", Value: true},
		{Key: "Title", Value: "Fixture"},
		{Key: "Locked", Value: int32(7)},
		{Key: "Unknown", Value: []any{int64(1 << 40), nil, float32(1.5)}},
	}
	if !reflect.DeepEqual(value, expected) {
		t.Fatalf("stored order/types/unknown values changed: %#v", value)
	}
}

func TestAppSettingsOfflineFallbackContract(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Apps(t)
	sess := appTestSession(t, dev)
	actions := New(ciqstore.New(testdump.Offline{}, t.TempDir()), backups(t))

	view, err := actions.ReadSettings.Run(t.Context(), sess, testdump.AppRef)
	if err != nil || view.SchemaSource != "" || !strings.Contains(view.SchemaError, "offline app contract fixture") {
		t.Fatalf("fallback=%+v error=%v", view, err)
	}

	if view.Items[0].Type != "int" || view.Items[0].ValueLabel != "" || view.Items[0].Options != 0 {
		t.Fatalf("fallback decoration=%+v", view.Items[0])
	}

	updated, err := actions.ApplySettings.Run(t.Context(), sess, testdump.AppRef, map[string]any{appModeKey: "2"})
	if want := []AppSettingItem{{Key: appModeKey, Type: "int", Value: int32(2)}}; err != nil || !reflect.DeepEqual(updated.Items, want) {
		t.Fatalf("fallback edit=%+v error=%v", updated, err)
	}
}

func TestInstallRefusesOnlyAnotherKindOfFile(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Apps(t)
	sess := appTestSession(t, dev)
	install := InstallPRGAction{}

	// The first bytes of a binary from the SDK and of an encrypted one.
	for _, start := range []string{"\xd0\x00\xd0\x00\x00\x00\x00\x1d", "\xd0\x00\xd0\x0d\x00\x00\x00\x1d", "\xa7\x5c\x81\xe3\x9f\x02\xb6\x4d"} {
		if _, err := install.Run(t.Context(), sess, []byte(start+strings.Repeat("\x00", 64))); err != nil {
			t.Errorf("binary that starts with % x: %v", start, err)
		}
	}

	for name, data := range map[string]string{
		"store package": "PK\x03\x04" + strings.Repeat("\x00", 64),
		"saved page":    "<!DOCTYPE html><html><body>Sign in to download</body></html>",
		"cut short":     "\xd0\x00\xd0\x00",
		"empty":         "",
	} {
		if target, err := install.Run(t.Context(), sess, []byte(data)); err == nil {
			t.Errorf("%s was written to %s", name, target)
		}
	}
}

func TestAppBinaryInstallAndRemoveContracts(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Apps(t)
	sess := appTestSession(t, dev)

	registry, err := dev.Read(t.Context(), PathAppsConfig)
	if err != nil {
		t.Fatal(err)
	}

	data := []byte("\xd0\x00\xd0\x00\x00\x00\x00\x1d\x00\x03\x02\x03\x00\x00\x00\x00")

	target, err := InstallPRGAction{}.Run(t.Context(), sess, data)
	if err != nil || !regexp.MustCompile(`^GARMIN/APPS/MEDIA/[0-9A-F]{8}\.PRG$`).MatchString(target) {
		t.Fatalf("install path=%q error=%v", target, err)
	}

	back, err := dev.Read(t.Context(), target)
	if err != nil || !bytes.Equal(back, data) {
		t.Fatalf("PRG bytes changed: %v", err)
	}

	removed, err := RemoveAction{}.Run(t.Context(), sess, testdump.AppRef+".PRG")

	want := []string{
		"GARMIN/APPS/MEDIA/" + testdump.AppRef + ".PRG", "GARMIN/Apps/SETTINGS/" + testdump.AppRef + ".SET",
		"GARMIN/Apps/DATA/" + testdump.AppRef + ".DAT", "GARMIN/Apps/DATA/" + testdump.AppRef + ".IDX", "GARMIN/Apps/DATA/" + testdump.AppRef + ".IMT",
	}
	if err != nil || !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed=%v error=%v", removed, err)
	}

	for _, path := range want {
		if _, err := dev.Stat(t.Context(), path); err == nil {
			t.Fatalf("removed file remains: %s", path)
		}
	}

	after, err := dev.Read(t.Context(), PathAppsConfig)
	if err != nil || !bytes.Equal(after, registry) {
		t.Fatalf("binary install/removal changed registry bytes: %v", err)
	}
}

func TestRemoveRefusesProtectedRegistryEntries(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Apps(t)
	sess := appTestSession(t, dev)

	registry, err := dev.Read(t.Context(), PathAppsConfig)
	if err != nil {
		t.Fatal(err)
	}

	for ref, want := range map[string]string{
		"Toystore": "the Connect IQ Store app cannot be removed",
		"Timer":    `"Timer" is not an installed Connect IQ app`,
	} {
		removed, err := RemoveAction{}.Run(t.Context(), sess, ref)
		if err == nil || err.Error() != want || len(removed) != 0 {
			t.Fatalf("remove %s: removed=%v error=%v", ref, removed, err)
		}
	}

	after, err := dev.Read(t.Context(), PathAppsConfig)
	if err != nil || !bytes.Equal(after, registry) {
		t.Fatalf("refused removal changed registry bytes: %v", err)
	}
}
