package contracts

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const updateChecksumMode = "checksum"

const checkUpdatesTool = "watch_check_updates"

func TestUpdatesMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, tool, mode string
		args             map[string]any
		hash             string
	}{
		{name: "check", tool: checkUpdatesTool, args: map[string]any{}, hash: "b445fc0aabc27810dbb79c7118aa8fc0a8821eac22918e4684ef168772701cbd"},
		{name: "software failure", tool: checkUpdatesTool, mode: "software", args: map[string]any{}, hash: "57664224976a84a0a5d50b0c7da5f724a9fc905a8d445bdd15fd2cf7661099a1"},
		{name: "app failure", tool: checkUpdatesTool, mode: "app", args: map[string]any{}, hash: "3f4d3d9e006c614452264a08ab805eb4e527be4b7a24c19312b299223f80f5d1"},
		{name: "install", tool: "watch_install_update", args: map[string]any{"partNumber": testdump.UpdatePart}, hash: "b43c2176f8957d73d42be2ec3772d9fa19d3647255d664adf2359d7083581048"},
		{name: updateChecksumMode, tool: "watch_install_update", mode: updateChecksumMode, args: map[string]any{"partNumber": testdump.UpdatePart}, hash: "8992d81046c6bf43fbe3648ee2f82731b678973d75cd1701ee6be4d6036e14e9"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			host := contractHost(t)
			host.Transport = testdump.UpdateTransport(test.mode)
			client := newMCPContractClientForRoot(t, host, testdump.UpdateRoot(t))

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: test.args})
			if err != nil {
				t.Fatal(err)
			}

			testdump.CheckJSON(t, result, test.hash)
		})
	}
}

func TestUpdatesMCPToolContracts(t *testing.T) {
	t.Parallel()

	checkToolContracts(t, map[string]string{checkUpdatesTool: "abea88bf168c54f3ee35799d762311906097f517e98fe27fed40de66d833c342", "watch_install_update": "48ab6fd7e9f181ae7dbb3fd00ad4e8436b90ad263225d75a1a2c88cf5a0dc419", "watch_software": "e665b93a0bf53675de1dbfd29dd72e94d2d412422deb46dd445a8558b612f37d"})
}
