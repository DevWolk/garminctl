package contracts

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const storeFilteredSearchCase = "filtered search"

const storeSearchTool = "store_search"

func TestStoreMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, tool, fail string
		args             map[string]any
		hash             string
	}{
		{name: "store list", tool: storeSearchTool, args: map[string]any{}, hash: "dc18d4a2a65b1ab5dea6bb672b65187fba4165062b45bbd5c648a5bf33a3c7f3"},
		{name: storeFilteredSearchCase, tool: storeSearchTool, args: map[string]any{"query": "face", "type": "watchface", "page": 2}, hash: "348eae6eb1efb0cb7d7ea550340a9fb586795c35ccf3ca714aac37faae3ab43b"},
		{name: "detail", tool: "store_app", args: map[string]any{"id": testdump.StoreAppID}, hash: "608cd80af613966c2888ce42875ee0a91639ef7ceae81f657c097d33d923ed7c"},
		{name: "reviews unavailable", tool: "store_app", args: map[string]any{"id": testdump.StoreAppID}, fail: "/apps/" + testdump.StoreAppID + "/reviews", hash: "06c992cadaaf36b465e9e4aeb99da79447113d85831f948c0ae1bf7b309133f5"},
		{name: "browse unavailable", tool: storeSearchTool, args: map[string]any{}, fail: "/apps", hash: "6cf494fd0dd408531010d070fa218f0f8f2cff98073b3b1c9ba902ef4027a843"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := &testdump.StoreRequests{FailPath: test.fail}
			root := testdump.Root(t)
			host := contractHost(t)
			host.Transport = fixture
			client := newMCPContractClientWithOpener(t, host, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: test.args})
			if err != nil {
				t.Fatal(err)
			}

			if test.name == storeFilteredSearchCase {
				fixture.CheckPage(t, 20, 40)
			}

			testdump.CheckJSON(t, result, test.hash)
		})
	}
}

// Without a watch the assistant gets every app and learns that none was matched.
func TestStoreMCPWithoutAWatch(t *testing.T) {
	t.Parallel()

	host := contractHost(t)
	host.Transport = new(testdump.StoreRequests)
	client := newMCPContractClientWithOpener(t, host, noWatch)

	var (
		view   store.View
		detail store.Detail
	)

	callSettingsTool(t, client, storeSearchTool, map[string]any{}, &view)
	callSettingsTool(t, client, "store_app", map[string]any{"id": testdump.StoreAppID}, &detail)

	if len(view.Apps) != 2 || view.WatchError != errNoWatch.Error() || detail.ID == "" || detail.WatchError != errNoWatch.Error() {
		t.Fatalf("search=%+v app=%+v", view, detail)
	}
}

func TestStoreMCPToolContracts(t *testing.T) {
	t.Parallel()

	checkToolContracts(t, map[string]string{storeSearchTool: "c788019ffa22a7c1e6a1d9ed31a09944e09291ec8074746b4829df4d469e1781", "store_app": "a5388374536007b29883ae54187aaf8e61d1f7ba6db4ec0339a607e495e5f775"})
}
