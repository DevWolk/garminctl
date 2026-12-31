package contracts

import (
	"encoding/base64"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	deleteWeightTool    = "health_delete_weight"
	connectActivityArgs = `{"id":1001}`
)

func TestHealthConnectMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{
		"connect_activities":      "8785f451ac834fb47bd2e21347061cde5a3e15177444a8c6b8f00d58cbe0e1c7",
		"connect_activity":        "79dcd3009938123d57e2df16a0d1c3c00ad009d038295a651f2d0b17e724a867",
		"connect_activity_update": "426c3d8c2dec54ca1558622bf64c3bff5bd4e6a419efe7408dc9cc0e65862c07",
		"connect_activity_sets":   "fdc05e15d97da20b51a488b6975a436928717a791717c023eea0f1cd9fee0c37",
		"connect_activity_delete": "55ce7a95e3a69b5a6dfd80fc8fa87fb6f34c6274b7ebaa2866cb10bac737c636",
		"connect_import":          "af1ca8d9fda1f9b78b4d686a2a2cc2415424ada5c648f72c278fc6edfa9703f3",
		"health_log_hydration":    "890c35b8357e8aef364eb62326932ca6b3cba8386a4cbf508f7f5202fbcefcf2",
		deleteWeightTool:          "c2e372e684e0407e831694e871a59f18c708619d4d46175e751ce5151c681759",
		"health_goals":            "5654ee30ffa9ed5660cb821c218931d695c6db442d33dcd9798991233dea9b9a",
		"health_challenges":       "71339254f868c65002047bd3a1b7a482842cefe1213c4b9dea1baa7d2f30cbf9",
		"gear_list":               "75e36b8dbc42b1aafa9c48ef419e33667886e17c3b0cb428abecfdd174c630b0",
		"gear_link":               "39c04768c86b6472f6503e34b26ddb3de8cde6fe299a2de157151362e18a9ffb",
	})
}

func TestHealthConnectMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	gpx := base64.StdEncoding.EncodeToString([]byte(`<?xml version="1.0"?><gpx version="1.1"><trk><name>t</name></trk></gpx>`))

	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, mode string
		hash                   string
	}{
		{name: "list", tool: "connect_activities", args: `{"limit":1,"type":"strength_training"}`, hash: "506f9f4f1c0389e3ced9e947f64f72c07ce07fbdc77733d79d683eb7afa609f2"},
		{name: "list bad day", tool: "connect_activities", args: `{"from":"yesterday"}`, hash: "c413409b31ff6d7050c5d3dc7864f08ea6f7b462477c743cea0599d7a831bdd8"},
		{name: "detail", tool: "connect_activity", args: connectActivityArgs, hash: "dd373140d5ec0c7f68e557cb81dada19ffb0cbdb1299ce90e8b15a499f1f291f"},
		{name: "detail empty", tool: "connect_activity", args: connectActivityArgs, mode: "empty", hash: "c955769edc3b9156ea8f9e416d063f7adb7341e5a829c619ac11536deced9660"},
		{name: "update", tool: "connect_activity_update", args: `{"id":1001,"name":"Renamed","rpe":6,"feel":"normal"}`, hash: "dd373140d5ec0c7f68e557cb81dada19ffb0cbdb1299ce90e8b15a499f1f291f"},
		{name: "update nothing", tool: "connect_activity_update", args: connectActivityArgs, hash: "62ec37d22d4458a444dafdb30c53274cd20821a6a52ab79050b9b01ce399d439"},
		{name: "sets", tool: "connect_activity_sets", args: `{"id":1001,"sets":[{"category":"SQUAT","exercise":"BARBELL_BACK_SQUAT","reps":5,"weightKg":80},{"type":"REST","durationSec":120}]}`, hash: "dd373140d5ec0c7f68e557cb81dada19ffb0cbdb1299ce90e8b15a499f1f291f"},
		{name: "delete preview", tool: "connect_activity_delete", args: connectActivityArgs, hash: "62b1d37b4d8db80c08e1a5202d13cc11fd4b13ed808d76ee7cf47637050d17b0"},
		{name: "delete", tool: "connect_activity_delete", args: `{"id":1001,"confirm":true}`, hash: "6f17b73abd159e6c17f5e36875c893896422a32364750c018f71fffbd6a40c2f"},
		{name: "import", tool: "connect_import", args: `{"name":"ride.gpx","data":"` + gpx + `"}`, hash: "9a1d9fab642a284156906ddcd6e1bcfa94a551f637335693d6021c2ce7ec3168"},
		{name: "import wrong type", tool: "connect_import", args: `{"name":"ride.fit","data":"` + gpx + `"}`, hash: "0c782fa7bc06129c7f90a27b2d8ef04b30e00232e7eb6f159161218165bb07ce"},
		{name: "hydration", tool: "health_log_hydration", args: `{"ml":250,"date":"2000-01-02"}`, hash: "465ee3942c4b588fcd835a843362e145c3d4b093db4519d4f7038527cbacecd9"},
		{name: "hydration no profile", tool: "health_log_hydration", args: `{"ml":250}`, mode: "missing profile", hash: "668dca0c399e2585fcc4d9be79f3136e54584ccdec2ce957b99ac56a1c40590e"},
		{name: "weight preview", tool: deleteWeightTool, args: `{"date":"2000-01-02"}`, hash: "972511e37d1336bd8db33b5a49a8b9e3d8b656cefeadfd1d3ec632976458a5de"},
		{name: "weight unknown id", tool: deleteWeightTool, args: `{"date":"2000-01-02","id":9}`, hash: "f59dced14c8d59af5659efef83daebc2193a535c3fa301051973f4eb40168261"},
		{name: "weight delete", tool: deleteWeightTool, args: `{"date":"2000-01-02","confirm":true}`, hash: "8c6ebc79d04bdea62a07c0bf5dd8fbc137d50c2e0272b41336b3c991cb0b3b23"},
		{name: "goals", tool: "health_goals", args: `{}`, hash: "bea832ae2333cfabd7dda4c78fd1a3841760b8ab34d90e56fd8797ca9cd62226"},
		{name: "challenges", tool: "health_challenges", args: `{}`, hash: "415f69567ada7c91c494a39f300688226900fe933bae940ffa4a17ef049316cb"},
		{name: "gear", tool: "gear_list", args: `{}`, hash: "89955fdf93e1f4292199d79d6924faa65e8fcf995e44c83044b976061c861764"},
		{name: "gear link", tool: "gear_link", args: `{"gear":"g1","activity":1001}`, hash: "3d8c04551d8175e4fee967dcbfec57dc4dd4b81322105315c1e2ffdf0a3e7cfa"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, accountContractClient(t, test.mode), test.tool, test.args), test.hash)
		})
	}
}
