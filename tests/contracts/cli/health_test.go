package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	healthCommandName   = "health"
	activityCommandName = "activity"
	activityFixture     = "fixture.fit"
	fixtureDay          = "2000-01-02"
	analyzeCommandName  = "analyze"
	historyArg          = "history"
	activitiesArg       = "activities"
	connectFlag         = "-connect"
)

func TestHealthCLIContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, cmd, mode string
		args            []string
		json            bool
		code            int
		hash            string
	}{
		{name: "activity text", cmd: activityCommandName, args: []string{activityFixture}, hash: "6a51a5dd7dc2ddf3899e6179286bc8595e706ac03838834baa454927f2770aa0"},
		{name: "activity JSON", cmd: activityCommandName, args: []string{activityFixture}, json: true, hash: "d638d106884054d153ca64859677041d6ea98d0f99d370995affe31bcbd296e2"},
		{name: "activity export tcx", cmd: activityCommandName, args: []string{"-export", "tcx", activityFixture}, hash: "7886955d2998ec9b4aac333279d123c97b8bed0725b29d14e4e3284779ba79fd"},
		{name: "activity export unknown format", cmd: activityCommandName, args: []string{"-export", "kml", activityFixture}, code: 2, hash: "dac16ad601ed60f4accbcde8b0baa989bc5c52f330a9cfa53e1842ccc3669771"},
		{name: "activity output without export", cmd: activityCommandName, args: []string{"-o", "out.gpx", activityFixture}, code: 2, hash: "ede4c0a3b936910861454c5025fbe2e04f27a69d71bbd7818f05580e05f26ee8"},
		{name: "activities text", cmd: activitiesArg, args: []string{"-wait", "-n", "1"}, hash: "1596c53f2602555711bd02b6e807cf7ff5a4447e09a7aa221748695a5abea270"},
		{name: "activities JSON", cmd: activitiesArg, args: []string{"-wait", "-n", "1"}, json: true, hash: "ab6def57b1052f136e3cf32fee5cb1acb5d850bfaa22f1332860567681cbc56c"},
		{name: "daily table", cmd: healthCommandName, args: []string{"-days", "2"}, hash: "43db70e947109931bcc6d546686302f5661b65737a74c73fd33820805f8c75d4"},
		{name: "daily JSON", cmd: healthCommandName, args: []string{"-days", "2"}, json: true, hash: "58caeb07e494e5c656b75f79facc091909fe186003ce9b6be04237fd3b9f1fb6"},
		{name: "long daily JSON", cmd: healthCommandName, args: []string{"-days", "15"}, json: true, hash: "7a9525da5fa04385baf1d6918168183d61033bceb2a4a5294a687a2f2a3f7625"},
		{name: "history table", cmd: healthCommandName, args: []string{historyArg, "3"}, hash: "27f8d4c4a21a31353341302405f2e639a572c36db3fb361dd62860bfbe7f8238"},
		{name: "intraday text", cmd: healthCommandName, args: []string{"day", fixtureDay}, hash: "37514915b862db89ca56f5e3797ab24a3dafdca35c4dfb8602cfe5f99740c1a6"},
		{name: "extras text", cmd: healthCommandName, args: []string{"extras"}, hash: "72000dc02d42d71c5629d69d067c3dd8b18bcc70fa3be77b106fef40a8122706"},
		{name: "partial extras JSON", cmd: healthCommandName, args: []string{"extras"}, mode: "partial extras", json: true, hash: "f8aa60cb168d0d186a55bde3f0ffe84c00cbf09707e125aeabf429dc67285469"},
		{name: "weight text", cmd: healthCommandName, args: []string{"weight", "70.5"}, hash: "aaef5ae8d5d679921303b965d048e23fe3965a9c7965afd9b492de2bb0507c4a"},
		{name: "weight JSON flag", cmd: healthCommandName, args: []string{"weight", "70.5"}, json: true, hash: "aaef5ae8d5d679921303b965d048e23fe3965a9c7965afd9b492de2bb0507c4a"},
		{name: "invalid weight value", cmd: healthCommandName, args: []string{"weight", "wrong"}, code: 2, hash: "ff005507ea9dd73bfe1afb0ebe7c297495760bd0c58f63d7da19ed1bbd802139"},
		{name: "invalid history days", cmd: healthCommandName, args: []string{historyArg, "0"}, code: 2, hash: "6a341c51ca6984a5efa56d67abda72ec5eedad471a33e37f608463e5eae84e2e"},
		{name: "history default", cmd: healthCommandName, args: []string{historyArg}, hash: "b4a8d4cf13fdc00ee67d6ed1797d4b4bf8ef0822836e56983e62c8bea180ff4e"},
		{name: "invalid rpe", cmd: healthCommandName, args: []string{"edit", "-rpe", "77", "1001"}, code: 2, hash: "2ee033d258abdce2f66d64b6cc704cee496292667bb5ccb5328632a569b149b6"},
		{name: "invalid weigh-ins day", cmd: healthCommandName, args: []string{"weigh-ins", "wrong"}, code: 2, hash: "7c603bcfb2e82299f0a8b0279679a6decd28420f8ea7ef15d106ee9e5c13d802"},
		{name: "connect activities text", cmd: healthCommandName, args: []string{activitiesArg, "-n", "2"}, hash: "b2de2559cce061f676c9e6d4f1c25c210ae855439dd9e8cb2344a9cb8af36b57"},
		{name: "connect activity text", cmd: healthCommandName, args: []string{"activity", "1001"}, hash: "77478a4c26f21ca35f9235179d25ebdd1a78a0934d9c198ed9bfdcfd7f669f0b"},
		{name: "connect activity bad id", cmd: healthCommandName, args: []string{"activity", "x"}, code: 2, hash: "afe7aa8f847e6bf8cbef8e936c01d7d5aef43f841520042d0cf62e1dd5719d4f"},
		{name: "connect edit text", cmd: healthCommandName, args: []string{"edit", "-feel", "strong", "1001"}, hash: "77478a4c26f21ca35f9235179d25ebdd1a78a0934d9c198ed9bfdcfd7f669f0b"},
		{name: "water text", cmd: healthCommandName, args: []string{"water", "250", fixtureDay}, hash: "f3f29597e64e682acf24ad2156f2835716111a7d19824204d96f485b07b9c454"},
		{name: "weigh-ins text", cmd: healthCommandName, args: []string{"weigh-ins", fixtureDay}, hash: "6064faffcef0e3c68c068ed69313adc7814c93de8b6fab3e014ccd26bc58f3de"},
		{name: "rm-weight text", cmd: healthCommandName, args: []string{"rm-weight", fixtureDay, "5001"}, hash: "14960ee840e884c9aa9a596c6b58bb319ceaefb137d307da328932b3eabcfadc"},
		{name: "goals text", cmd: healthCommandName, args: []string{"goals"}, hash: "80c12e7dba0aa8839f5b344c32f1904d9b78b6f013f696df120e9610ca36ac16"},
		{name: "challenges text", cmd: healthCommandName, args: []string{"challenges"}, hash: "f4611f7b588890dfe1ac0ec7da218ce2430a4cc6b7cdc5c853177d62cc569f08"},
		{name: "gear text", cmd: healthCommandName, args: []string{"gear"}, hash: "75a4f179846d5be68cdd8631f441bc4102a10ad0282b4c3cfa9896a83b99a17a"},
		{name: "gear-link text", cmd: healthCommandName, args: []string{"gear-link", "-unlink", "g1", "1001"}, hash: "dfd6807d6bc6edb4998d95aec8db94a277f17508bd31096ba1b20875ae97c5d8"},
		{name: "analyze history", cmd: analyzeCommandName, args: []string{historyArg, connectFlag}, hash: "9d84da1207b010ac1923094372f2c3cbe0c4ee5b1bbb6ff95c0abf1e31b031dc"},
		{name: "analyze history limited", cmd: analyzeCommandName, args: []string{historyArg, connectFlag, "-n", "1"}, hash: "fd520d2aa0a926eee39364a8674e7303ef53e24c5b7fe48312b215bf0980ff4d"},
		{name: "analyze history JSON", cmd: analyzeCommandName, args: []string{historyArg, "-sport", "running", "-n", "1"}, json: true, hash: "51903175b648f90ce11b0fac923bf8f127d6fe3b8c0f573e9c9fae342aa182a8"},
		{name: "analyze compare", cmd: analyzeCommandName, args: []string{"compare", activityFixture, "connect:1000"}, hash: "7dede1a80f00df6d6b9d8ecff06cf77add18bdb12aba933587df6599eb94a65e"},
		{name: "analyze compare one", cmd: analyzeCommandName, args: []string{"compare", activityFixture}, code: 2, hash: "136266062700dea5c718fcf71fd23e3324f2027206be69258c2cd97da6c9238a"},
		{name: "analyze compare six", cmd: analyzeCommandName, args: []string{"compare", "1", "2", "3", "4", "5", "6"}, code: 2, hash: "7aa1a5c15f9a928add2572fcf053365f598b1c9cd83f9ed2cfd953c564664ced"},
		{name: "analyze volume of an unknown period", cmd: analyzeCommandName, args: []string{"volume", "-period", nothing}, code: 2, hash: "22dbba86c88770e1821e7512d1fb4e03fa68a81afef46df238d7c7a46f118552"},
		{name: "analyze similar", cmd: analyzeCommandName, args: []string{"similar", connectFlag, "connect:1000"}, hash: "249b09646d8cca58f8603fce0c0620b2d37157eee7e4079f9d5ad1b425c284f1"},
		{name: "analyze volume", cmd: analyzeCommandName, args: []string{"volume", "-period", "range", "-from", "2000-01-01", "-to", fixtureDay, connectFlag}, hash: "6a31acf7c12ddac274ba7124a51935e0c01afd2befb3ac01f842a1694f111de3"},
		{name: "analyze load with failed requests", cmd: analyzeCommandName, args: []string{"load"}, mode: "daily error", code: 1, hash: "3a9841ddd2a02f98a6278428c825563aecef37dee830aca092ef1d1bfdcf873b"},
		{name: "analyze effort", cmd: analyzeCommandName, args: []string{"effort", activityFixture}, hash: "7e9d25e143ef7e60471f70766f0e37e363a531d8bb6d73659676d896e186497b"},
		{name: "analyze strength", cmd: analyzeCommandName, args: []string{"strength"}, hash: "6c60a89829eb015cbaa870bb9b338aebbd3c60e1fc86749da4c98bb3ce9a25f3"},
		{name: "analyze unknown", cmd: analyzeCommandName, args: []string{"fitness"}, code: 2, hash: "3ccb3ce9f62dc545a283be1c157cc7d41a44506a9b84622fef5b7bbd42507ada"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			host := signedInHost(t, testdump.HealthClient(t, test.mode))

			root := filepath.Join(t.TempDir(), "no-watch") // nothing of "health" comes from the watch
			if test.cmd != healthCommandName {
				root = testdump.HealthRoot(t)
			}

			argv := []string{rootFlag, root}
			if test.json {
				argv = append(argv, "-json")
			}

			argv = append(append(argv, test.cmd), test.args...)

			var output, diagnostics bytes.Buffer

			err := run(host, argv, &output, &diagnostics)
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

// Among them are activities whose files the watch has deleted since.
func TestActivitiesAreKeptInTheCacheOfTheHost(t *testing.T) {
	t.Parallel()

	host := testHost(t)
	if err := run(host, []string{rootFlag, testdump.HealthRoot(t), activitiesArg, "-wait"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}

	if found, err := filepath.Glob(filepath.Join(host.Cache, "activities-*.json")); err != nil || len(found) != 1 {
		t.Errorf("in the cache: %q, %v", found, err)
	}
}
