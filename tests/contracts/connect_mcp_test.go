package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const connectLanguageChangeJSON = `{"changes":{"language":2}}`

const (
	connectStatusTool     = "cloud_status"
	connectSetTool        = "cloud_set_settings"
	connectSyncTool       = "cloud_sync"
	connectSyncStatusTool = "cloud_sync_status"
)

func TestConnectMCPToolContracts(t *testing.T) {
	t.Parallel()

	checkToolContracts(t, map[string]string{connectStatusTool: "7eabc2f39bd12b1e3eba3d3604eab2cd226f3e1ae79f412560065b1f404ad5fd", connectSyncTool: "453230edef9d0e0714479d86ee9b611a2eceb1584f01de30e68cf8bffe10dd2c", "cloud_settings": "b53ad63201e0a7fd7e349b51421e2f38228f984aac0ab5ccc7b8b5f8d03714ce", connectSetTool: "0120308b0e0393dc5f7b5a821b7a1064c22baf5bd993fd653f5882eb1e45dcdb", "cloud_messages": "3cb115bf3eebfd8bd33c1d086b721964a35203bf53f4e6019a9cf98b7ad26317", connectSyncStatusTool: "e2d0c379019cd4751b8f9ee5852f8ef6b1f2eebc473bf6e795d8c47ac4cff28f"})
}

func TestConnectMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, tool, args, mode string
		normalize              bool
		hash                   string
	}{
		{name: "account status", tool: connectStatusTool, args: `{}`, hash: "cb7e85dc6496bd1bc36df3fa5be6a7999b54b184b70f8364d0f732b50479a5a1"},
		{name: "cloud settings read", tool: "cloud_settings", args: `{}`, hash: "13ba5ae5297ad6ef6937fd232763b3c9246f3cadf67b8c34318f2463df0a7534"},
		{name: "cloud settings failure", tool: "cloud_settings", args: `{}`, mode: "settings read failure", hash: "1c33bc9c57fd13f2cb55ba08992a71002a03fc96cbbf4b05ced07e6762e6282d"},
		{name: "cloud settings apply", tool: connectSetTool, args: connectLanguageChangeJSON, normalize: true, hash: "ffc3fba7df3dd882f55b1806b2199984eb5b49999542bb565de9238c1a95543e"},
		{name: "cloud settings partial", tool: connectSetTool, args: connectLanguageChangeJSON, mode: "download failure", hash: "b3629493d87c33a517a7a0bef08da3e3530fb0078225f293c3c14573612aef12"},
		{name: "cloud changes empty", tool: connectSetTool, args: `{"changes":{}}`, hash: "944d1aef574f21cd5be8c86cce1d180128e357b13fae78f9de676d4cc54ba70b"},
		{name: "cloud changes forbidden", tool: connectSetTool, args: `{"changes":{"deviceId":9}}`, hash: "c34da262f929e1ae14da0a7f67d94d6fccb2afc3623a9d364539528e71c774a0"},
		{name: "full sync", tool: connectSyncTool, args: `{}`, normalize: true, hash: "27f8452c340e448acc97865285dfc23e5d96e9bbe7be492ba0b854159a8d817e"},
		{name: "no directions", tool: connectSyncTool, args: `{"upload":false,"download":false}`, hash: "13d40621f6479d2351dc83d15e87a3eac71cab338e2e7c684c4cbb8c3267ac3c"},
		{name: "ack error retained", tool: connectSyncTool, args: `{"upload":false}`, mode: ackFailureMode, normalize: true, hash: "a3f3231f4a3a09cee2df41dd86619f842aaa077a948dacbdf878b44c4628d9e1"},
		{name: "upload duplicate", tool: connectSyncTool, args: `{"download":false}`, mode: "duplicate upload", hash: "ad6e3143e6938695b291a7e8f91d1f4982f353e88e27133fcbe5b881173846e0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			host := signedInHost(t, testdump.ConnectClient(t, test.mode))
			root := testdump.ConnectRoot(t)
			client := newMCPContractClientWithOpener(t, host, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: json.RawMessage(test.args)})
			if err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}

			if test.normalize {
				data = testdump.NormalizePendingPath(t, data)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

// lostWatch is a connection whose watch was unplugged.
type lostWatch struct{ device.Device }

func (lostWatch) Read(context.Context, string) ([]byte, error) { return nil, device.ErrDisconnected }

// The status describes a watch it cannot read and fails for none of that.
func TestConnectStatusNeedsNoWatch(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		open       func(device.Device) (device.Device, error) // the first time; later the watch is there
		registered []bool                                     // in the answers one after the other
		opens      int
	}{
		{name: "no watch", open: func(device.Device) (device.Device, error) { return nil, errors.New("synthetic missing watch") }, registered: []bool{false, true}, opens: 2},
		{name: "lost watch", open: func(dev device.Device) (device.Device, error) { return lostWatch{dev}, nil }, registered: []bool{false, true}, opens: 2},
		{name: "watch", open: func(dev device.Device) (device.Device, error) { return dev, nil }, registered: []bool{true, true}, opens: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			host := signedInHost(t, testdump.ConnectClient(t, ""))

			root, opens := testdump.ConnectRoot(t), 0
			client := newMCPContractClientWithOpener(t, host, func(context.Context) (device.Device, error) {
				opens++

				dev, err := device.NewDirFS(root)
				if err != nil || opens > 1 {
					return dev, err
				}

				watch, err := test.open(dev)
				if err != nil {
					return nil, errors.Join(err, dev.Close()) // an open folder cannot be deleted on Windows
				}

				return watch, nil
			})

			for i, registered := range test.registered {
				result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: connectStatusTool, Arguments: json.RawMessage(`{}`)})
				if err != nil {
					t.Fatal(err)
				}

				status, _ := result.StructuredContent.(map[string]any)
				if result.IsError || status["loggedIn"] != true || (status["deviceRegistered"] == true) != registered {
					t.Fatalf("answer %d = %+v", i+1, status)
				}
			}

			if opens != test.opens {
				t.Fatalf("the watch was opened %d times", opens)
			}
		})
	}
}

// A sync goes on after the call that started it, so an assistant asks what became of it.
func TestTheQueueAndTheLastSyncAreToldOverMCP(t *testing.T) {
	t.Parallel()

	root := testdump.ConnectRoot(t)
	client := newMCPContractClientWithOpener(t, signedInHost(t, testdump.ConnectClient(t, "")), func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

	ask := func(tool string) map[string]any {
		t.Helper()

		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(`{}`)})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}

		answer, _ := result.StructuredContent.(map[string]any)

		return answer
	}

	queue, err := json.Marshal(ask("cloud_messages"))
	if want := `{"messages":[{"fileType":"FIT","messageId":42,"messageStatus":"new","messageType":"settings-change","name":"Fixture settings"}]}`; err != nil || string(queue) != want {
		t.Errorf("queue = %s, want %s (%v)", queue, want, err)
	}

	if got, want := ask(connectSyncStatusTool), map[string]any{"running": false, "log": []any{}}; !reflect.DeepEqual(got, want) {
		t.Errorf("before a sync = %v, want %v", got, want)
	}

	before := time.Now().Truncate(time.Second)
	synced := ask(connectSyncTool)
	after := ask(connectSyncStatusTool)

	pulled, _ := synced["pulled"].([]any)[0].(map[string]any)

	want := map[string]any{
		"running": false, "result": synced, "startedAt": after["startedAt"], "endedAt": after["endedAt"],
		"log": []any{"GARMIN/Activity/fixture.fit: uploaded (Synthetic activity accepted)", fmt.Sprintf("Fixture settings (settings-change) -> %s", pulled["path"])},
	}
	if !reflect.DeepEqual(after, want) {
		t.Errorf("after a sync = %v\nwant %v", after, want)
	}

	started, startErr := time.Parse(time.RFC3339, fmt.Sprint(after["startedAt"]))
	ended, endErr := time.Parse(time.RFC3339, fmt.Sprint(after["endedAt"]))

	if startErr != nil || endErr != nil || started.Before(before) || ended.Before(started) || ended.After(time.Now()) {
		t.Errorf("the sync ran from %v to %v", after["startedAt"], after["endedAt"])
	}
}

func TestTheErrorOfTheLastSyncIsToldOverMCP(t *testing.T) {
	t.Parallel()

	root := testdump.ConnectRoot(t)
	client := newMCPContractClientWithOpener(t, signedInHost(t, testdump.ConnectClient(t, "")), func(context.Context) (device.Device, error) {
		dev, err := device.NewDirFS(root)
		return lostWatch{dev}, err
	})

	synced, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: connectSyncTool, Arguments: json.RawMessage(`{}`)})
	if err != nil || !synced.IsError {
		t.Fatalf("a sync that loses the watch: %+v, %v", synced, err)
	}

	after, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: connectSyncStatusTool, Arguments: json.RawMessage(`{}`)})
	if err != nil || after.IsError {
		t.Fatalf("status: %+v, %v", after, err)
	}

	failed, _ := synced.Content[0].(*mcp.TextContent)
	if status, _ := after.StructuredContent.(map[string]any); status["error"] != failed.Text {
		t.Errorf("status = %v, want the error %q", status, failed.Text)
	}
}
