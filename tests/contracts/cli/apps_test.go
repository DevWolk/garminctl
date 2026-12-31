package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	appsSettingsCommand = "app-settings"
	activityKind        = "activity"
	appSchemaCommand    = "app-schema"
	appPendingCommand   = "app-pending"
	nothing             = "missing" // names what does not exist
)

func TestAppsCLIContracts(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	testdump.AppEnvironment(t)

	for _, test := range []struct { //nolint:paralleltest // cases share the process schema client and cache environment
		name, cmd string
		args      []string
		json      bool
		hash      string
	}{
		{name: "list text", cmd: "apps", hash: "2e9b23f6d6a1911c385b7f97c07b8c41f5ebacf0b24cbb2da141fc9706902635"},
		{name: "list JSON", cmd: "apps", json: true, hash: "dff319c7bb522ac24e1ff4a4c82a718e92b421cc124e7cfc828a608fefb0d242"},
		{name: "pending text", cmd: appPendingCommand, hash: "7d12575ee0d9c266658e7b48f8538764f35e6eb4318caab02c113dcaaa410f84"},
		{name: "pending JSON", cmd: appPendingCommand, json: true, hash: "e33a114d4ba1120c741f0dc59a0175222b2b471a927cc29c5bd05acacecbd8e0"},
		{name: "settings text", cmd: appsSettingsCommand, args: []string{testdump.AppRef}, hash: "688c4b910cd92e9eb6b051eea183c8ea575255d816430ef3ca5ad1e36c9fa099"},
		{name: "settings JSON", cmd: appsSettingsCommand, args: []string{testdump.AppRef}, json: true, hash: "e4695bc49fb8c8d333beb24e746c8ac30867785e06e69618eaa89fcfe268d598"},
		{name: "schema text", cmd: appSchemaCommand, args: []string{testdump.AppRef}, hash: "04b9f959168e9a8bc588e9222f4afc7ce03c0028da84b3269e96fa65b9e51b10"},
		{name: "schema JSON", cmd: appSchemaCommand, args: []string{testdump.AppRef}, json: true, hash: "467b5594597f3a3735e58a62c1dc56e7cb7e6239653be452c29e6b8aab9f96eb"},
		{name: "set text", cmd: appsSettingsCommand, args: []string{setSubcommand, testdump.AppRef, "Mode=Night"}, hash: "f853dbbc140fb9a782101b688619c195a208cd0e3b0055f604ae697c248d8cee"},
		{name: "set JSON", cmd: appsSettingsCommand, args: []string{setSubcommand, testdump.AppRef, "Mode=Night"}, json: true, hash: "5039b4dfbfe04b08dd888398f00f96c9558fbf6fc25b9379c2ddb25a15537e19"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dev, root := testdump.Apps(t)
			if err := dev.Close(); err != nil {
				t.Fatal(err)
			}

			var out, diagnostics bytes.Buffer

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(argv, test.cmd)

			argv = append(argv, test.args...)
			if err := run(argv, &out, &diagnostics); err != nil || diagnostics.Len() != 0 {
				t.Fatalf("command error=%v diagnostics=%s", err, &diagnostics)
			}

			testdump.CheckDigest(t, out.Bytes(), test.hash)
		})
	}
}

// The arrangement output names a timestamped registry copy, so it is checked
// by content.
func TestAppsArrangeCLI(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	testdump.AppEnvironment(t)

	dev, root := testdump.Apps(t)
	if err := dev.Close(); err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		args []string
		ok   bool
		want string
	}{
		{[]string{"app-order", activityKind, "Bike", "Yoga"}, true, "activity order: Bike, Yoga, Walk, Run,"},
		{[]string{"app-favourite", activityKind, "Walk"}, true, "favourites: Walk"},
		{[]string{"app-hide", "activity:Walk"}, true, "queued in GARMIN/Apps/IN.BIN"},
		{[]string{appPendingCommand}, true, "activity   Walk                         -> hidden, favourite\nactivity order: Bike, Yoga, Walk, Run,"},
		{[]string{"app-favourite", "-layout", "request", activityKind, "Walk"}, false, "cannot be added"},
		{[]string{appPendingCommand, "cancel"}, true, "dropped"},
		{[]string{appPendingCommand}, true, "no app-list changes waiting"},
		{[]string{appPendingCommand, "cancel"}, false, "no app changes are waiting"},
		{[]string{"app-order", activityKind}, false, "usage: garminctl app-order"},
	} {
		var out, diagnostics bytes.Buffer

		err := run(append([]string{rootFlag, root}, step.args...), &out, &diagnostics)
		if (err == nil) != step.ok || diagnostics.Len() != 0 {
			t.Fatalf("%v: error=%v diagnostics=%s", step.args, err, &diagnostics)
		}

		text := out.String()
		if err != nil {
			text = err.Error()
		}

		if !strings.Contains(text, step.want) {
			t.Fatalf("%v: %q does not contain %q", step.args, text, step.want)
		}
	}
}

// A wrong value is a mistake in the command line; an app that is not there is not.
func TestAppsCLIExitStatusOfARefusal(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	testdump.AppEnvironment(t)

	dev, root := testdump.Apps(t)
	if err := dev.Close(); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		args []string
		code int
	}{
		{[]string{appSchemaCommand, testdump.AppRef, "Missing"}, 2},
		{[]string{"app-settings", "set", testdump.AppRef, "Missing=1"}, 2},
		{[]string{"app-order", "-layout", nothing, activityKind, "Bike"}, 2},
		{[]string{appSchemaCommand, nothing}, 1},
		{[]string{"app-rm", nothing}, 1},
	} {
		if err := run(append([]string{rootFlag, root}, tt.args...), io.Discard, io.Discard); exitCode(err) != tt.code {
			t.Errorf("%v: exit=%d error=%v", tt.args, exitCode(err), err)
		}
	}
}

// A key that the form does not have is an error, not an empty answer.
func TestAppSchemaCLIPicksOneSetting(t *testing.T) { //nolint:paralleltest // replaces the shared schema HTTP client and cache environment
	testdump.AppEnvironment(t)

	dev, root := testdump.Apps(t)
	if err := dev.Close(); err != nil {
		t.Fatal(err)
	}

	schema := func(key string) (string, error) {
		var out, diagnostics bytes.Buffer

		err := run([]string{rootFlag, root, appSchemaCommand, testdump.AppRef, key}, &out, &diagnostics)

		return out.String(), err
	}

	if out, err := schema("Mode"); err != nil || !strings.Contains(out, "\nMode  [select]") || strings.Contains(out, "\nTitle") {
		t.Errorf("one setting: %v\n%s", err, out)
	}

	if out, err := schema("nonsense"); err == nil || out != "" || !strings.Contains(err.Error(), `has no setting "nonsense"`) {
		t.Errorf("unknown setting: %v\n%s", err, out)
	}
}
