package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/app"
	watchcli "github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	watchStorageDir = "GARMIN"
	watchCatCommand = "cat"
)

// watchCommand runs a command of the watch feature over dev, built as a command
// line builds it, and returns what it printed.
func watchCommand(t *testing.T, dev device.Device, asJSON bool, args ...string) string {
	t.Helper()

	host := app.ThisComputer()
	runtime := app.NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return dev, nil }, host)

	var out, diagnostics bytes.Buffer

	services, err := app.NewCommandContainer(runtime, host, clix.Output{Out: clix.NewPrinter(&out), ErrOut: clix.NewPrinter(&diagnostics), JSON: asJSON}, "dev", "")
	if err != nil {
		t.Fatal(err)
	}

	commands, err := di.Get[*watchcli.Commands](services)
	if err != nil {
		t.Fatal(err)
	}

	if err := clix.Dispatch(t.Context(), program, watchcli.Table(), commands, args, clix.NewPrinter(&diagnostics)); err != nil || diagnostics.Len() != 0 {
		t.Fatalf("%q: error=%v diagnostics=%s", args, err, &diagnostics)
	}

	if err := runtime.Close(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}

	return out.String()
}

func TestWatchCLIReadContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		cmd  string
		args []string
		json bool
		hash string
	}{
		{name: "info text", cmd: infoCommand, hash: "a45243bedada3754fd4008c80fd8c38e6b84a821b0f35b17b1d6bef262e60612"},
		{name: "info JSON", cmd: infoCommand, json: true, hash: "918027973413c7e47f03fd95185965d53962ddaa40b1611df83f7555fe583c29"},
		{name: "list text", cmd: "ls", args: []string{watchStorageDir}, hash: "3c9fda9c6036f1cf1e381855c971c8c3f8a87404d2c0cadb2e61c63789954fd6"},
		{name: "list JSON", cmd: "ls", args: []string{watchStorageDir}, json: true, hash: "f68106f20d987560fcc0269b013fc907aca8ff790a2a6b97a8f002a14132b1f8"},
		{name: "decode text", cmd: "decode", args: []string{watchsession.PathSettings}, hash: "775cafea06677caec6e73fd15356ae14694071f34d9e9341b1cfb1b92e157317"},
		{name: "decode JSON", cmd: "decode", args: []string{watchsession.PathSettings}, json: true, hash: "e3394a14f78098c189cca55179db9886834fbe51ac380873eec382ab494c8da0"},
		{name: "cat text", cmd: watchCatCommand, args: []string{"GARMIN/notes.txt"}, hash: "52f000e01e486d4b4caca23e88c4a003305ba77b294fd563237f1012a3451ad3"},
		{name: "cat binary", cmd: watchCatCommand, args: []string{"GARMIN/sample.bin"}, hash: "068a9db2aec30c1c6f182c6c9e6ed8f34b8b6e1d303e9918a29534d481bef126"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			dev, _ := testdump.Watch(t)
			out := watchCommand(t, dev, test.json, append([]string{test.cmd}, test.args...)...)
			testdump.CheckDigest(t, []byte(out), test.hash)
		})
	}
}

func TestWatchCLIBackupContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		json bool
		hash string
	}{
		{name: "text", hash: "5cd9fcab25da9b3e3071fd81cb84fbdbd1ae831c194015c433435f81a5ec48ec"},
		{name: "JSON flag", json: true, hash: "c403ee77f3da5cc10ecd7798dfc51d2af45e9a347bae3ec7007498b01b3f92fc"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			dev, _ := testdump.Watch(t)
			dest := t.TempDir()
			out := watchCommand(t, dev, test.json, "backup", dest)

			testdump.CheckDigest(t, []byte(strings.ReplaceAll(out, dest, "<backup>")), test.hash)

			for _, path := range []string{"Music/song.mp3", "Podcasts/episode.mp3", "Audiobooks/chapter.mp3"} {
				if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(path))); !os.IsNotExist(err) {
					t.Fatalf("default skip changed for %s: %v", path, err)
				}
			}

			backup, err := os.OpenRoot(dest)
			if err != nil {
				t.Fatal(err)
			}
			defer backup.Close()

			backupData, err := backup.ReadFile("GARMIN/notes.txt")
			if err != nil || string(backupData) != "synthetic text\n" {
				t.Fatalf("backup text=%q error=%v", backupData, err)
			}
		})
	}
}

func TestWatchCLIMutationsAndExportPreserveBytes(t *testing.T) {
	t.Parallel()

	_, root := testdump.Watch(t)
	input, exported := filepath.Join(t.TempDir(), "input"), filepath.Join(t.TempDir(), "exported")

	data := []byte{0, 0xff, 0x7f, 1}
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}

	var printed strings.Builder

	for _, args := range [][]string{
		{"mkdir", "GARMIN/export"},
		{"put", input, "GARMIN/export/file.bin"},
		{watchCatCommand, "-o", exported, "GARMIN/export/file.bin"},
		{"rm", "GARMIN/export/file.bin"},
	} {
		dev, err := testdump.OpenWatch(root)
		if err != nil {
			t.Fatal(err)
		}

		printed.WriteString(watchCommand(t, dev, false, args...))
	}

	back, err := os.ReadFile(exported)
	if err != nil || !bytes.Equal(back, data) {
		t.Fatalf("export changed bytes=%x error=%v", back, err)
	}

	if _, err := os.Stat(filepath.Join(root, "GARMIN", "export", "file.bin")); !os.IsNotExist(err) {
		t.Fatalf("the deleted file is still there: %v", err)
	}

	if printed.String() != "wrote 4 bytes to GARMIN/export/file.bin\n" {
		t.Fatalf("mutation output=%q", &printed)
	}
}
