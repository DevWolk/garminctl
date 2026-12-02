package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	healthCommandName   = "health"
	activityCommandName = "activity"
	activityFixture     = "fixture.fit"
	fixtureDay          = "2000-01-02"
)

func TestHealthCLIContracts(t *testing.T) { //nolint:paralleltest // isolates account/cache paths, local zone and HTTP transport
	previous := time.Local
	time.Local = time.UTC

	t.Cleanup(func() { time.Local = previous })

	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, cmd, mode string
		args            []string
		json            bool
		code            int
		hash            string
	}{
		{name: "activity text", cmd: activityCommandName, args: []string{activityFixture}, hash: "6a51a5dd7dc2ddf3899e6179286bc8595e706ac03838834baa454927f2770aa0"},
		{name: "activity JSON", cmd: activityCommandName, args: []string{activityFixture}, json: true, hash: "11da03ba20775f9c90ebffa1bce99cae33497ba46c1de3a2a67713497e58d365"},
		{name: "activity export tcx", cmd: activityCommandName, args: []string{"-export", "tcx", activityFixture}, hash: "c9fdf05c9c96e99b4b4d0595bc16b56b6f03117c702e3b8663e74ee201877661"},
		{name: "activity export unknown format", cmd: activityCommandName, args: []string{"-export", "kml", activityFixture}, code: 1, hash: "dac16ad601ed60f4accbcde8b0baa989bc5c52f330a9cfa53e1842ccc3669771"},
		{name: "activity output without export", cmd: activityCommandName, args: []string{"-o", "out.gpx", activityFixture}, code: 2, hash: "f9e48d85a7c17980843499ac711e824f24498952fa0a8d6c49d20359e24ae6be"},
		{name: "activities text", cmd: "activities", args: []string{"-wait", "-n", "1"}, hash: "1596c53f2602555711bd02b6e807cf7ff5a4447e09a7aa221748695a5abea270"},
		{name: "activities JSON", cmd: "activities", args: []string{"-wait", "-n", "1"}, json: true, hash: "c4dce382de2d86ba1cd3870a205f3f784625bf799d4fcbc6421c23ab3bfc58e3"},
		{name: "daily table", cmd: healthCommandName, args: []string{"-days", "2"}, hash: "43db70e947109931bcc6d546686302f5661b65737a74c73fd33820805f8c75d4"},
		{name: "daily JSON", cmd: healthCommandName, args: []string{"-days", "2"}, json: true, hash: "58caeb07e494e5c656b75f79facc091909fe186003ce9b6be04237fd3b9f1fb6"},
		{name: "long daily JSON", cmd: healthCommandName, args: []string{"-days", "15"}, json: true, hash: "ed604593895880ff5f9214ecff6e3a1f31f12f8eabe462db799b597ffec0f138"},
		{name: "history table", cmd: healthCommandName, args: []string{"history", "3"}, hash: "27f8d4c4a21a31353341302405f2e639a572c36db3fb361dd62860bfbe7f8238"},
		{name: "intraday text", cmd: healthCommandName, args: []string{"day", fixtureDay}, hash: "6d5a02108fb1075fd9f883111a96b2987d59a708395e75e5aceb9aaa99eda127"},
		{name: "extras text", cmd: healthCommandName, args: []string{"extras"}, hash: "72000dc02d42d71c5629d69d067c3dd8b18bcc70fa3be77b106fef40a8122706"},
		{name: "partial extras JSON", cmd: healthCommandName, args: []string{"extras"}, mode: "partial extras", json: true, hash: "b5f05ddbd500cf1efac86275d77227fb3d364cf6b09978f3f08bfb837730d16e"},
		{name: "weight text", cmd: healthCommandName, args: []string{"weight", "70.5"}, hash: "aaef5ae8d5d679921303b965d048e23fe3965a9c7965afd9b492de2bb0507c4a"},
		{name: "weight JSON flag", cmd: healthCommandName, args: []string{"weight", "70.5"}, json: true, hash: "aaef5ae8d5d679921303b965d048e23fe3965a9c7965afd9b492de2bb0507c4a"},
		{name: "invalid weight value", cmd: healthCommandName, args: []string{"weight", "wrong"}, code: 1, hash: "ef708fecc446ea124d47ed43e5520acd2e565f4f5a8500d0a73e94b285e04a4b"},
		{name: "invalid history days", cmd: healthCommandName, args: []string{"history", "0"}, code: 2, hash: "b06281670f17461b87a6f54663455e8a39d932ea29b738afdff6ef2cf48a9c0e"},
		{name: "connect activities text", cmd: healthCommandName, args: []string{"activities", "-n", "2"}, hash: "f9a30f27d97f9e8ddbf1b470996bf5b0fa1b460a64571e05c9da62ec8d812b01"},
		{name: "connect activity text", cmd: healthCommandName, args: []string{"activity", "1001"}, hash: "95f4f2f883b874ef31ed908f85e5da1b3e839e7c30c61634a08f414f1512a37b"},
		{name: "connect activity bad id", cmd: healthCommandName, args: []string{"activity", "x"}, code: 2, hash: "afe7aa8f847e6bf8cbef8e936c01d7d5aef43f841520042d0cf62e1dd5719d4f"},
		{name: "connect edit text", cmd: healthCommandName, args: []string{"edit", "-feel", "strong", "1001"}, hash: "95f4f2f883b874ef31ed908f85e5da1b3e839e7c30c61634a08f414f1512a37b"},
		{name: "water text", cmd: healthCommandName, args: []string{"water", "250", fixtureDay}, hash: "7f1c67df770df2c89de261b16d7c2b36c117706a438873f16aec14b0ee1e6f58"},
		{name: "weigh-ins text", cmd: healthCommandName, args: []string{"weigh-ins", fixtureDay}, hash: "6064faffcef0e3c68c068ed69313adc7814c93de8b6fab3e014ccd26bc58f3de"},
		{name: "rm-weight text", cmd: healthCommandName, args: []string{"rm-weight", fixtureDay, "5001"}, hash: "14960ee840e884c9aa9a596c6b58bb319ceaefb137d307da328932b3eabcfadc"},
		{name: "goals text", cmd: healthCommandName, args: []string{"goals"}, hash: "80c12e7dba0aa8839f5b344c32f1904d9b78b6f013f696df120e9610ca36ac16"},
		{name: "challenges text", cmd: healthCommandName, args: []string{"challenges"}, hash: "fc965da33c270a907c8935966c2eab3a58ba9813ec632a92085f70c74f5d7db9"},
		{name: "gear text", cmd: healthCommandName, args: []string{"gear"}, hash: "75a4f179846d5be68cdd8631f441bc4102a10ad0282b4c3cfa9896a83b99a17a"},
		{name: "gear-link text", cmd: healthCommandName, args: []string{"gear-link", "-unlink", "g1", "1001"}, hash: "dfd6807d6bc6edb4998d95aec8db94a277f17508bd31096ba1b20875ae97c5d8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.HealthEnvironment(t)
			testdump.HealthCLIEnvironment(t, test.mode)
			root := testdump.HealthRoot(t)

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(append(argv, test.cmd), test.args...)

			var output, diagnostics bytes.Buffer

			err := run(argv, &output, &diagnostics)
			if exitCode(err) != test.code || diagnostics.Len() != 0 {
				t.Fatalf("code=%d error=%v diagnostics=%s", exitCode(err), err, &diagnostics)
			}

			data := output.Bytes()
			if err != nil {
				data = append(data, []byte("error: "+err.Error())...)
			}

			testdump.CheckDigest(t, testdump.NormalizeHealthDates(data), test.hash)
		})
	}
}
