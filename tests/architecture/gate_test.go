package architecture

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// make check is the gate on a developer's machine, gate.yml the same gate on
// GitHub. A step that only one of them runs is a step that nobody misses.
func TestGitHubRunsEveryStepOfMakeCheck(t *testing.T) {
	t.Parallel()

	read := func(name string) string {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}

		return strings.ReplaceAll(string(data), "\r\n", "\n") // a checkout on Windows
	}

	check := regexp.MustCompile(`(?m)^check: (.+?) ##`).FindStringSubmatch(read("../../.make/quality.mk"))
	if check == nil {
		t.Fatal(".make/quality.mk has no target check with a list of steps")
	}

	gate := read("../../.github/workflows/gate.yml")
	if skipped := regexp.MustCompile(`(?m)^ +(- )?(if|continue-on-error):.*`).FindString(gate); skipped != "" {
		t.Errorf("gate.yml has a step that may not run or not count: %s", skipped)
	}

	for _, workflow := range []string{"main.yml", "pull-request.yml"} {
		if !strings.Contains(read("../../.github/workflows/"+workflow), "uses: ./.github/workflows/gate.yml\n") {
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
