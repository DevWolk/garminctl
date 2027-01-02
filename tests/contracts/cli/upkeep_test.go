package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// copies is the folder of this computer that took the memory dumps.
var copies = regexp.MustCompile(`copies in \S+;`)

const (
	upkeepCommand = "upkeep"
	satelliteWord = "satellite"
)

const upkeepDumps = `dump  Garmin/Debug/dump/RAM.zip                   0.0 MiB  2026-11-20T08:00:00  newest, kept
dump  Garmin/Debug/dump/RAM_bak1.zip              3.5 MiB  2026-11-10T08:00:00  removable
dump  Garmin/Debug/dump/RAM_bak2.zip              0.0 MiB  2026-11-01T08:00:00  removable
upkeep free-space copies the removable dumps to the computer and frees 3.5 MiB.
`

func TestUpkeepCLI(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		args []string
		want string
	}{
		"crashes": {[]string{"crashes"}, `2025-11-25T19:46:40Z Assert                   software 12.34    x2
2025-11-24T16:00:20Z RTL Trap                 software 12.34    x2
2025-10-09T08:53:20Z Abnormal Powerdown       software 12.30    x1
file  Garmin/Debug/dump/RAM.zip                              3000  memory dump
file  Garmin/Debug/dump/RAM_bak1.zip                      3670016  memory dump
file  Garmin/Debug/dump/RAM_bak2.zip                         1000  memory dump
file  Garmin/Debug/err_log.bak                                180  crash log
file  Garmin/Debug/err_log.txt                                370  crash log
file  Garmin/Debug/notes.txt                                    5  other
`},
		"storage": {[]string{"storage"}, `logs           3.5 MiB  6 files
activities     0.0 MiB  1 files
apps           0.0 MiB  1 files
` + upkeepDumps + `This connection reports no capacity, so system space is not shown.
`},
		"what would be removed": {[]string{"free-space", "-dry-run"}, upkeepDumps},
		"free space": {[]string{"free-space"}, `removed Garmin/Debug/dump/RAM_bak1.zip (3.5 MiB)
removed Garmin/Debug/dump/RAM_bak2.zip (0.0 MiB)
copies in <cache>; freed 3.5 MiB
`},
		"satellite data": {[]string{satelliteWord}, `GARMIN/RemoteSW/CPE.BIN  55296 bytes
An update downloads fresh data from Garmin and writes it over this file; the watch reads it after unplug.
`},
		"update of the satellite data": {[]string{satelliteWord, "update"}, `CPE.BIN  55296 bytes, downloaded, written and read back
The watch reads the new data after you unplug it.
`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			host, root := testHost(t), testdump.UpkeepRoot(t)
			host.Transport = testdump.SatelliteTransport{TB: t}

			dump, recorded := filepath.Join(root, "GARMIN", "Debug", "dump", "RAM_bak1.zip"), time.Date(2026, time.November, 10, 8, 0, 0, 0, time.UTC)
			if err := os.WriteFile(dump, make([]byte, 7<<19), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := os.Chtimes(dump, recorded, recorded); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer

			err := run(host, append([]string{rootFlag, root, upkeepCommand}, test.args...), &stdout, &stderr)
			if got := copies.ReplaceAllString(stdout.String(), "copies in <cache>;"); err != nil || stderr.Len() > 0 || got != test.want {
				t.Errorf("%v %s\ngot:\n%s\nwant:\n%s", err, &stderr, got, test.want)
			}
		})
	}
}

func TestUpkeepCLIOfAWatchWithoutAnyOfIt(t *testing.T) {
	t.Parallel()

	for command, want := range map[string]string{
		"crashes":     "The error log is empty.\n",
		"free-space":  "Nothing to remove.\n",
		satelliteWord: "The watch holds no satellite data file garminctl refreshes; it gets satellite data from the phone.\n",
	} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			err := run(testHost(t), []string{rootFlag, testdump.Root(t), upkeepCommand, command}, &stdout, &stderr)
			if err != nil || stderr.Len() > 0 || stdout.String() != want {
				t.Errorf("%v %s\ngot:\n%s\nwant:\n%s", err, &stderr, &stdout, want)
			}
		})
	}
}

// The data is of 1970, and the service asks to wait.
func TestUpkeepCLINamesTheAgeOfSatelliteDataAndTheWait(t *testing.T) {
	t.Parallel()

	host, root := testHost(t), testdump.Root(t)
	host.Transport = testdump.SatelliteTransport{TB: t, Limited: true}

	folder, data := filepath.Join(root, "GARMIN", "RemoteSW"), testdump.UpkeepGPE(t, 8<<10)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(folder, "GPE.BIN"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := run(host, []string{rootFlag, root, upkeepCommand, satelliteWord, "update"}, io.Discard, io.Discard); exitCode(err) != 1 {
		t.Fatalf("a service that asks to wait: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := run(host, []string{rootFlag, root, upkeepCommand, satelliteWord}, &stdout, &stderr); err != nil {
		t.Fatalf("%v %s", err, &stderr)
	}

	want := fmt.Sprintf("GARMIN/RemoteSW/GPE.BIN  %d bytes  from 1970-01-01T00:00:01Z, out of date\nGarmin's service asked to wait until <time>.\nAn update downloads fresh data from Garmin and writes it over this file; the watch reads it after unplug.\n", len(data))
	if got := regexp.MustCompile(`until \S+Z`).ReplaceAllString(stdout.String(), "until <time>"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
