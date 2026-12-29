package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	settingsContractCommand = "settings"
	settingsJSONFlag        = "-json"
)

func TestSettingsCLIContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		args []string
		hash string
	}{
		{name: "json", args: []string{settingsJSONFlag, settingsContractCommand}, hash: "368b8b4c56f0012ddb6e887d04b03ac70e40611d8af9f9c0e99986f05dd4e152"},
		{name: "json all", args: []string{settingsJSONFlag, settingsContractCommand, "-all"}, hash: "368b8b4c56f0012ddb6e887d04b03ac70e40611d8af9f9c0e99986f05dd4e152"},
		{name: "screens", args: []string{settingsContractCommand, "screens"}, hash: "d24a05a3dad62d0e9b5d088bad5655558d5cb10b93a12e41c60d606e5323ac81"},
		{name: "text", args: []string{settingsContractCommand}, hash: "6f24d07967f089c2b7d66fc4055ba7c3be1df7e45d5f3e9f919a25fbf4292e3b"},
		{name: "text all", args: []string{settingsContractCommand, "-all"}, hash: "a17d643b66ce8806d80bf1b47df7d30121adebd6f54ab2c313a9f0ad66feca37"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var out, errOut bytes.Buffer

			root := testdump.Root(t)
			testdump.ActivityProfile(t, root)

			args := append([]string{rootFlag, root}, test.args...)
			if err := run(args, &out, &errOut); err != nil || errOut.Len() != 0 {
				t.Fatalf("CLI error=%v stderr=%s", err, errOut.String())
			}

			testdump.CheckDigest(t, out.Bytes(), test.hash)
		})
	}
}

func TestSettingsCLIApplyContract(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	if err := os.Mkdir(filepath.Join(root, "GARMIN", "NewFiles"), 0o750); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if err := run([]string{rootFlag, root, settingsJSONFlag, settingsContractCommand, setSubcommand, "2.58=1500"}, &out, &errOut); err != nil || errOut.Len() != 0 {
		t.Fatalf("apply error=%v stderr=%s", err, errOut.String())
	}

	data := testdump.NormalizePendingPath(t, out.Bytes())
	testdump.CheckDigest(t, data, "f51bebe61f75eeaccf26320c6a5dc38952897e300e5842433e4ac326bf50c6f6")
}

func TestSettingsCLIDryRunWritesNothing(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)

	newFiles := filepath.Join(root, "GARMIN", "NewFiles")
	if err := os.Mkdir(newFiles, 0o750); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if err := run([]string{rootFlag, root, settingsContractCommand, setSubcommand, "2.58=1500", "-dry-run"}, &out, &errOut); err != nil || errOut.Len() != 0 {
		t.Fatalf("dry run error=%v stderr=%s", err, errOut.String())
	}

	if !bytes.Contains(out.Bytes(), []byte("Dry run: nothing was written")) || bytes.Contains(out.Bytes(), []byte("wrote ")) {
		t.Fatalf("dry run output:\n%s", out.String())
	}

	entries, err := os.ReadDir(newFiles)
	if err != nil || len(entries) != 0 {
		t.Fatalf("dry run left %d files in NewFiles, error=%v", len(entries), err)
	}
}

func TestSettingsCLISnapshotDiffVerifyAndFind(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)

	settings := func(args ...string) string {
		t.Helper()

		var out, errOut bytes.Buffer
		if err := run(append([]string{rootFlag, root, settingsContractCommand}, args...), &out, &errOut); err != nil || errOut.Len() != 0 {
			t.Fatalf("settings %v error=%v stderr=%s", args, err, errOut.String())
		}

		return out.String()
	}

	if out := settings("snapshot"); !strings.HasPrefix(out, "saved snapshot ") {
		t.Fatalf("snapshot output: %s", out)
	}

	if out := settings("snapshots"); out == "" {
		t.Fatal("no snapshots listed")
	}

	if out := settings("diff"); !strings.Contains(out, "-> watch\nno differences\n") {
		t.Fatalf("diff output: %s", out)
	}

	if out := settings("verify"); out == "" {
		t.Fatal("verify printed nothing")
	}

	if out := settings("-find", "backlight"); !strings.Contains(strings.ToLower(out), "backlight") {
		t.Fatalf("find output: %s", out)
	}
}
