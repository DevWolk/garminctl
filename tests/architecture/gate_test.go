package architecture

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const workflows = "../../.github/workflows/"

func readText(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}

	return strings.ReplaceAll(string(data), "\r\n", "\n") // a checkout on Windows
}

// make check is the gate on a developer's machine, gate.yml the same gate on
// GitHub. A step that only one of them runs is a step that nobody misses.
func TestGitHubRunsEveryStepOfMakeCheck(t *testing.T) {
	t.Parallel()

	check := regexp.MustCompile(`(?m)^check: (.+?) ##`).FindStringSubmatch(readText(t, "../../.make/quality.mk"))
	if check == nil {
		t.Fatal(".make/quality.mk has no target check with a list of steps")
	}

	gate := readText(t, workflows+"gate.yml")
	if skipped := regexp.MustCompile(`(?m)^ +(- )?(if|continue-on-error):.*`).FindString(gate); skipped != "" {
		t.Errorf("gate.yml has a step that may not run or not count: %s", skipped)
	}

	for _, workflow := range []string{"main.yml", "pull-request.yml"} {
		if !strings.Contains(readText(t, workflows+workflow), "uses: ./.github/workflows/gate.yml\n") {
			t.Errorf("%s does not run the gate", workflow)
		}
	}

	var github []string
	for _, run := range regexp.MustCompile(`(?m)^ +- run: make (\S+)$`).FindAllStringSubmatch(gate, -1) {
		github = append(github, run[1])
	}

	steps := strings.Fields(check[1])
	slices.Sort(steps)
	slices.Sort(github)

	if !slices.Equal(steps, github) {
		t.Fatalf("make check runs %v\ngate.yml runs   %v", steps, github)
	}
}

// A schedule that fails in silence is a check that nobody has.
func TestEveryScheduleIsReportedWhenItFails(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(workflows + "*.y*ml")
	if err != nil {
		t.Fatal(err)
	}

	var scheduled []string

	for _, file := range files {
		text := readText(t, file)
		if !regexp.MustCompile(`(?m)^[^#\n]*\bschedule:`).MatchString(text) {
			continue
		}

		name := regexp.MustCompile(`(?m)^name: (.+)$`).FindStringSubmatch(text)
		if name == nil {
			t.Fatalf("%s runs on a schedule and has no name", file)
		}

		scheduled = append(scheduled, name[1])
	}

	reported := regexp.MustCompile(`(?m)^    workflows: \[(.+)\]$`).FindStringSubmatch(readText(t, workflows+"schedule-failed.yml"))
	if reported == nil {
		t.Fatal("schedule-failed.yml names no workflows")
	}

	got := strings.Split(reported[1], ", ")
	slices.Sort(got)
	slices.Sort(scheduled)

	if !slices.Equal(got, scheduled) {
		t.Fatalf("reported %q, scheduled %q", got, scheduled)
	}
}
