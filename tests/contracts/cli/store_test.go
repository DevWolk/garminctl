package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const infoCommand = "info"

func TestStoreCLIContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		args []string
		json bool
		fail string
		hash string
	}{
		{name: "list text", args: []string{"list"}, hash: "4c6d0cd3339da318a4967e0296a81189dea76e2d931898a9e7bda2aa723c2dfc"},
		{name: "list JSON", args: []string{"list"}, json: true, hash: "7dec2916ab8c67ee264e0d64ef4705fa2c50a3a1eadcd7d373f8e89c34582f76"},
		{name: "search text", args: []string{"search", "world", "face", "-page", "2"}, hash: "3098018aa21501eb8c611b22f0f34c5f19ff54bff545c8c57aca9347eb1f8da9"},
		{name: "filtered search JSON", args: []string{"search", "face", "-type", "watchface", "-page", "2"}, json: true, hash: "690396bd4466a9dcd23000b6666458d642c747775a1510df3da4e44933b0bd91"},
		{name: "info text", args: []string{infoCommand, testdump.StoreAppID}, hash: "a912632ba504c057bd78c536621a7e633a551a0e6ebe91be307354e0322ae990"},
		{name: "info JSON", args: []string{infoCommand, testdump.StoreAppID}, json: true, hash: "eb64850fa5f75f8bf4a93e19cae62449a31dab718b88c7dae53fdbac5dfcd086"},
		{name: "reviews unavailable", args: []string{infoCommand, testdump.StoreAppID}, json: true, fail: "/apps/" + testdump.StoreAppID + "/reviews", hash: "f4cf1423c9cd7c822df2bb997dc86a224d8c6bd0c271a6edcea9272f96a9fed1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := &testdump.StoreRequests{FailPath: test.fail}
			host := testHost(t)
			host.Transport = fixture
			root := testdump.Root(t)

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(append(argv, "store"), test.args...)

			var out, diagnostics bytes.Buffer

			if err := run(host, argv, &out, &diagnostics); err != nil || diagnostics.Len() != 0 {
				t.Fatalf("error=%v diagnostics=%s", err, &diagnostics)
			}

			if test.args[0] != infoCommand {
				offset := 0
				if test.args[0] == "search" {
					offset = 48
				}

				fixture.CheckPage(t, 24, offset)
			}

			testdump.CheckDigest(t, out.Bytes(), test.hash)
		})
	}
}

// The answers say why they are not matched with the watch.
func TestStoreCLIWithoutAWatch(t *testing.T) {
	t.Parallel()

	host := testHost(t)
	host.Transport = new(testdump.StoreRequests)

	missing := filepath.Join(t.TempDir(), "no-watch")
	line := "matching with the watch failed: " + missingFolder(missing)

	for command, want := range map[string]string{
		"store list":                              line,
		"store info " + testdump.StoreAppID:       line,
		"store search face -type watchface":       line,
		"-json store info " + testdump.StoreAppID: `"watchError": `,
		"-json store list":                        `"watchError": `,
	} {
		var out bytes.Buffer

		if err := run(host, append([]string{rootFlag, missing}, strings.Fields(command)...), &out, io.Discard); err != nil || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %v, output %s", command, err, &out)
		}
	}
}
