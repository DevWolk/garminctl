package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// Help and a mistake cost nothing: they open no watch, ask no service and start
// no server. Each command also finds its feature this way, which the compiler
// does not check.
func TestEveryCommandReadsItsLineFirst(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "no-watch")
	inUsage, inHelp := regexp.MustCompile(`\[-([a-z0-9-]+)`), regexp.MustCompile(`(?m)^  -([a-z0-9-]+)`)

	names := func(matches [][]string) []string {
		found := make([]string, 0, len(matches))
		for _, match := range matches {
			found = append(found, match[1])
		}

		return slices.Sorted(slices.Values(found))
	}

	for _, command := range commands() {
		t.Run(command.Name, func(t *testing.T) {
			t.Parallel()

			line := append([]string{rootFlag, missing}, strings.Fields(command.Name)...)

			var out, help bytes.Buffer
			if err := run(append(line, "-h"), &out, &help); clix.ExitCode(err) != 0 || out.Len() != 0 {
				t.Fatalf("-h = %v, output %q", err, &out)
			}

			if usage := "usage: " + strings.TrimSpace("garminctl "+command.Name+" "+command.Args) + "\n\n" + command.Help + "\n"; !strings.HasPrefix(help.String(), usage) {
				t.Errorf("help:\n%s\nwant first:\n%s", &help, usage)
			}

			if usage, flags := names(inUsage.FindAllStringSubmatch(command.Args, -1)), names(inHelp.FindAllStringSubmatch(help.String(), -1)); !slices.Equal(usage, flags) {
				t.Errorf("the usage names the flags %q, the command takes %q", usage, flags)
			}

			var diagnostics bytes.Buffer
			if err := run(append(line, "-no-such-flag"), &out, &diagnostics); clix.ExitCode(err) != 2 || out.Len()+diagnostics.Len() != 0 {
				t.Errorf("an unknown flag = %v, output %q%q", err, &out, &diagnostics)
			}
		})
	}
}

// asked returns how many words a usage asks for, and how many it takes.
func asked(usage string) (least, most int) {
	for word := range strings.FieldsSeq(regexp.MustCompile(`\[-[^]]*\]`).ReplaceAllString(usage, "")) {
		most++

		if !strings.HasPrefix(word, "[") {
			least++
		}

		if strings.Contains(word, "...") {
			return least, clix.Any
		}
	}

	return least, most
}

// The words that the help names are the words that a command takes.
func TestEveryCommandCountsItsWords(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "no-watch")

	refused := func(t *testing.T, command clix.Command[*cli], words int) {
		t.Helper()

		line := slices.Concat([]string{rootFlag, missing}, strings.Fields(command.Name), slices.Repeat([]string{"1"}, words))

		var out, diagnostics bytes.Buffer

		err := run(line, &out, &diagnostics)
		if clix.ExitCode(err) != 2 || !strings.Contains(err.Error(), "usage: "+strings.TrimSpace("garminctl "+command.Name+" "+command.Args)) || out.Len() != 0 {
			t.Errorf("with %d words = %v, output %q", words, err, &out)
		}
	}

	for _, command := range commands() {
		t.Run(command.Name, func(t *testing.T) {
			t.Parallel()

			least, most := asked(command.Args)
			if least > 0 {
				refused(t, command, least-1)
			}

			if most != clix.Any {
				refused(t, command, most+1)
			}
		})
	}
}

// Without a watch and without a sign-in these get as far as they can.
func TestSomeCommandsNeedNoWatch(t *testing.T) {
	t.Parallel()

	const signedOut = "not signed in"

	missing := filepath.Join(t.TempDir(), "no-watch")

	list := filepath.Join(t.TempDir(), "sets.json")
	if err := os.WriteFile(list, []byte(`[{"reps":10}]`), 0o600); err != nil {
		t.Fatal(err)
	}

	track := filepath.Join(t.TempDir(), "ride.gpx")
	if err := os.WriteFile(track, []byte("<gpx/>"), 0o600); err != nil {
		t.Fatal(err)
	}

	for line, want := range map[string]string{
		"cat a":                  missing, // the control: this one needs it
		"settings snapshots":     "",
		"settings diff a b":      "snapshot",
		"cloud status":           "",
		"cloud get /a":           signedOut,
		"cloud post /a":          signedOut,
		"cloud get1 a":           signedOut,
		"cloud post1 a":          signedOut,
		"health":                 signedOut,
		"health sets 5 " + list:  signedOut,
		"health rm-activity 5":   signedOut,
		"health import " + track: signedOut,
		"workouts":               signedOut,
		"version":                "",
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()

			err := run(append([]string{rootFlag, missing}, strings.Fields(line)...), io.Discard, io.Discard)
			if got := fmt.Sprint(err); (want == "" && err != nil) || !strings.Contains(got, want) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	t.Parallel()

	for args, code := range map[string]int{"-h": 0, "": 2} {
		var out, help bytes.Buffer
		if err := run(strings.Fields(args), &out, &help); clix.ExitCode(err) != code || out.Len() != 0 {
			t.Fatalf("%q = %v, output %q", args, err, &out)
		}

		for _, command := range commands() {
			if !strings.Contains(help.String(), "\n  "+strings.TrimSpace(command.Name+" "+command.Args)) {
				t.Errorf("%q does not list %s", args, command.Name)
			}
		}
	}
}
