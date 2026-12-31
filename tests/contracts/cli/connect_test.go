package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const setSubcommand = "set"

func TestConnectCLIContracts(t *testing.T) { //nolint:paralleltest // isolates process account/cache/transport state
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, mode      string
		args            []string
		json, normalize bool
		code            int
		hash            string
	}{
		{name: "account text", args: []string{"status"}, hash: "7196c5072ba90b39c614583c61afdcefd12f1da153eaac8db73e8670a9c39641"},
		{name: "account JSON", args: []string{"status"}, json: true, hash: "64a2bf5495784271c08308aff844368cd0713ca3385bf50b9fe4c2025a49a611"},
		{name: "message text", args: []string{"messages"}, hash: "5109ce395c7dfbf641986acfa1eb879320b00593ba5a9f7deb71474dbeb8f34d"},
		{name: "message JSON", args: []string{"messages"}, json: true, hash: "d09cac24b166c3a0a5495179957bc72df2f71291adb659e4a373ec33fcdcf062"},
		{name: "no queued messages", args: []string{"messages"}, mode: "empty messages", hash: "58c33d58aa479cd61fa084bbb6ad0013bfa76665813d12eebc3cf987a7a9405b"},
		{name: "settings text", args: []string{settingsContractCommand}, hash: "195b7ce657ffeae3b54a339b68b5481908d946cd575d1e2bf734215e35a73bc4"},
		{name: "settings JSON", args: []string{settingsContractCommand}, json: true, hash: "605988bcbdd33a34fd24415944aa18ddfe92b6296834d584be3646f2efe22e75"},
		{name: "settings text apply", args: []string{settingsContractCommand, setSubcommand, "language=2"}, hash: "c0109f16638214290322ab8e8884d2ae205cf973294796cff32991e1165dc761"},
		{name: "settings JSON apply", args: []string{settingsContractCommand, setSubcommand, "language=2"}, json: true, normalize: true, hash: "1b4ec25c2e47e0f78a390600a2df00a4aa3aeb6907b2f303d85ef1f2ed6afec2"},
		{name: "settings partial", args: []string{settingsContractCommand, setSubcommand, "language=2"}, mode: "queue failure", hash: "32c1c2dbf78c6878d222084acc7a2e0bc8b3b45839e1f62da5b93f04ac387b5f"},
		{name: "malformed change", args: []string{settingsContractCommand, setSubcommand, "bad"}, code: 2, hash: "0bad0593d85181fa5dbbdbd2163c0e0904ee58e0b188b2983c3ab1d0aa3c3406"},
		{name: "sync text", args: []string{"sync"}, normalize: true, hash: "376f6eb01da8b3f05c70bf63bbfa18cc167053fc76764a0dd7ececb30c1e0218"},
		{name: "sync JSON", args: []string{"sync"}, json: true, normalize: true, hash: "3936a231b82af731faa149fbe46a308dfd6c0f437ce7e4290e5875f5f3670492"},
		{name: "sync disabled", args: []string{"sync", "-no-upload", "-no-download"}, json: true, hash: "19e03c8e8bf38e91072bac82a807ad66a9dec52654c5bac50f4cee8f7cde2d3d"},
		{name: "raw GET JSON", args: []string{"get", testdump.ConnectRawPath}, hash: "3b1999da618be700c53eb3428f3a7c6b2ab3458ca260cdb66dd24bd120e6163a"},
		{name: "unknown cloud verb", args: []string{"other"}, code: 2, hash: "3d8eda3bcd85f0e95329e5b7ab22ad634b03c35628dd02c6e44f59ae7175ec09"},
		{name: "logout account", args: []string{"logout"}, hash: "872651e5cf8ba1c07b1cf0106d089b4b48a479674646bcfec0ff2e5d33885f06"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.ConnectCLIEnvironment(t, test.mode)
			root := testdump.ConnectRoot(t)

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(append(argv, "cloud"), test.args...)

			var out, diagnostics bytes.Buffer

			err := run(argv, &out, &diagnostics)
			if exitCode(err) != test.code || diagnostics.Len() != 0 {
				t.Fatalf("code=%d error=%v diagnostics=%s", exitCode(err), err, &diagnostics)
			}

			data := out.Bytes()
			if err != nil {
				data = append(data, []byte("error: "+err.Error())...)
			}

			if test.normalize {
				data = testdump.NormalizePendingPath(t, data)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

// The account answers without the watch, and without a guess about it.
func TestCloudStatusCLINamesWhatIsUnknown(t *testing.T) { //nolint:paralleltest // isolates process account/cache/transport state
	const (
		account = "signed in as Fixture Person <workout@example.invalid>\n"
		unknown = "watch registration unknown: "
	)

	missing := filepath.Join(t.TempDir(), "no-watch")

	for _, tt := range []struct{ name, mode, root, want string }{ //nolint:paralleltest // isolates process account/cache/transport state
		{name: "no watch", root: missing, want: account + unknown + missingFolder(missing)},
		{name: "Garmin does not say", mode: "registration failure", root: testdump.ConnectRoot(t), want: account + unknown + "Garmin answered HTTP 503"},
		{name: "registered", root: testdump.ConnectRoot(t), want: account + "watch registered on the account as \"Fixture watch\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testdump.ConnectCLIEnvironment(t, tt.mode)

			var out bytes.Buffer
			if err := run([]string{rootFlag, tt.root, "cloud", "status"}, &out, io.Discard); err != nil || !strings.HasPrefix(out.String(), tt.want) {
				t.Errorf("%q, %v, want %q", &out, err, tt.want)
			}
		})
	}
}
