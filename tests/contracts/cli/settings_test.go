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
		{name: "json", args: []string{settingsJSONFlag, settingsContractCommand}, hash: "3faf6ad071f514653f4687a97dccbbd94d69b35f217f9de187acb52a27c6ebf6"},
		{name: "json all", args: []string{settingsJSONFlag, settingsContractCommand, "-all"}, hash: "3faf6ad071f514653f4687a97dccbbd94d69b35f217f9de187acb52a27c6ebf6"},
		{name: "text", args: []string{settingsContractCommand}, hash: "82508c1f1d778526389f64cfd80b3529d3d678ab19d826836bab7adce3f72167"},
		{name: "text all", args: []string{settingsContractCommand, "-all"}, hash: "62d1a930b2e69a17bcf2196f35c6e7cce3b078f948c0dc825351aeab558fb18f"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var out, errOut bytes.Buffer

			args := append([]string{rootFlag, testdump.Root(t)}, test.args...)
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
