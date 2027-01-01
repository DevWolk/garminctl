package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestInfoShowsWhatWaitsForTheUnplug(t *testing.T) {
	t.Parallel()

	const sent = "c2fc782d-084e-4110-b7e3-eebf9fb072f5.FIT"

	root, host := testdump.Root(t), testHost(t)

	data, err := os.ReadFile(filepath.Join("..", "..", "..", "internal", "ship", "fit", "testdata", sent))
	if err == nil {
		err = errors.Join(os.Mkdir(filepath.Join(root, "GARMIN", "NewFiles"), 0o750), os.WriteFile(filepath.Join(root, "GARMIN", "NewFiles", sent), data, 0o600))
	}

	if err != nil {
		t.Fatal(err)
	}

	var output, diagnostics bytes.Buffer
	if err := run(host, []string{"-root", root, "settings", "set", "deviceSettings.backlightMode=off"}, &output, &diagnostics); err != nil {
		t.Fatal(err)
	}

	output.Reset()

	if err := run(host, []string{"-root", root, "info"}, &output, &diagnostics); err != nil {
		t.Fatal(err)
	}

	got := regexp.MustCompile(`[0-9a-f-]{36}\.FIT`).ReplaceAllStringFunc(output.String(), func(name string) string {
		if name == sent {
			return name
		}

		return "<uuid>.FIT"
	})

	for _, want := range []string{
		"NewFiles:   2 pending\n",
		"  Settings changes, from garminctl (<uuid>.FIT)\n    deviceSettings.backlightMode: autoBrightness → off\n",
		"  Settings changes, from Garmin Connect (" + sent + ")\n    userProfile.elevSetting: statute → metric\n    deviceSettings.mountingSide: right → left\n    15 cannot be compared",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output:\n%s\nwithout:\n%s", got, want)
		}
	}
}
