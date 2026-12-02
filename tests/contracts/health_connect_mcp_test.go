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
		"connect_activities":      "88a75cfb71f259fe42da369eb67712b4d75dd0dea160d3c77d797a38cf1ea8c0",
		"connect_activity":        "08db0199f72c648b362b2612d6719e431fb6f5305b8c5082689fa5beb90c30e4",
		"connect_activity_update": "7026cacfa1e84b72023ffe373ccb00a06c2efc8f9b1a66d10c60907c2e2f097e",
		"connect_activity_sets":   "5793693b43123c5927c7c5c80dc586ffdcf73761be0b7b9f04c08805874c3e73",
		"connect_activity_delete": "cfb30d3f0a30fbcc6b3e3a4a632d7fd02bf901b357e1181ef0539e3d6c2f1ead",
		"connect_import":          "af1ca8d9fda1f9b78b4d686a2a2cc2415424ada5c648f72c278fc6edfa9703f3",
		"health_log_hydration":    "b872befeea3e0667c69e61ddda13448276072a72ae47b10d5a6a444237ecc2f1",
		deleteWeightTool:          "c2e372e684e0407e831694e871a59f18c708619d4d46175e751ce5151c681759",
		"health_goals":            "5654ee30ffa9ed5660cb821c218931d695c6db442d33dcd9798991233dea9b9a",
		"health_challenges":       "85ff00674ac1b54ef73d3ac7e797d1364d756d8925e6b93cce836a3e18fb3d9a",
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
		{name: "list", tool: "connect_activities", args: `{"limit":1,"type":"strength_training"}`, hash: "b1055295e292d22153b479427824c84fc111b87bc01aca9d0018b82c81e787ef"},
		{name: "list bad day", tool: "connect_activities", args: `{"from":"yesterday"}`, hash: "c413409b31ff6d7050c5d3dc7864f08ea6f7b462477c743cea0599d7a831bdd8"},
		{name: "detail", tool: "connect_activity", args: connectActivityArgs, hash: "76184634c5e312bec3ccc278da14aa775c49e3057883c6b27da5515244b179f6"},
		{name: "detail empty", tool: "connect_activity", args: connectActivityArgs, mode: "empty", hash: "c955769edc3b9156ea8f9e416d063f7adb7341e5a829c619ac11536deced9660"},
		{name: "update", tool: "connect_activity_update", args: `{"id":1001,"name":"Renamed","rpe":6,"feel":"normal"}`, hash: "76184634c5e312bec3ccc278da14aa775c49e3057883c6b27da5515244b179f6"},
		{name: "update nothing", tool: "connect_activity_update", args: connectActivityArgs, hash: "62ec37d22d4458a444dafdb30c53274cd20821a6a52ab79050b9b01ce399d439"},
		{name: "sets", tool: "connect_activity_sets", args: `{"id":1001,"sets":[{"category":"SQUAT","exercise":"BARBELL_BACK_SQUAT","reps":5,"weightKg":80},{"type":"REST","durationSec":120}]}`, hash: "76184634c5e312bec3ccc278da14aa775c49e3057883c6b27da5515244b179f6"},
		{name: "delete preview", tool: "connect_activity_delete", args: connectActivityArgs, hash: "fa88d95eaa00ffa3aa28ec57f72b686caed6bf661b75ab6de4c66ae6380d0d4f"},
		{name: "delete", tool: "connect_activity_delete", args: `{"id":1001,"confirm":true}`, hash: "9858abb5513724af9cabf6d8423adea4c6d3a9b7dd4a1a6a1d20b1b5445183d0"},
		{name: "import", tool: "connect_import", args: `{"name":"ride.gpx","data":"` + gpx + `"}`, hash: "9a1d9fab642a284156906ddcd6e1bcfa94a551f637335693d6021c2ce7ec3168"},
		{name: "import wrong type", tool: "connect_import", args: `{"name":"ride.fit","data":"` + gpx + `"}`, hash: "0c782fa7bc06129c7f90a27b2d8ef04b30e00232e7eb6f159161218165bb07ce"},
		{name: "hydration", tool: "health_log_hydration", args: `{"ml":250,"date":"2000-01-02"}`, hash: "465ee3942c4b588fcd835a843362e145c3d4b093db4519d4f7038527cbacecd9"},
		{name: "hydration no profile", tool: "health_log_hydration", args: `{"ml":250}`, mode: "missing profile", hash: "668dca0c399e2585fcc4d9be79f3136e54584ccdec2ce957b99ac56a1c40590e"},
		{name: "weight preview", tool: deleteWeightTool, args: `{"date":"2000-01-02"}`, hash: "972511e37d1336bd8db33b5a49a8b9e3d8b656cefeadfd1d3ec632976458a5de"},
		{name: "weight unknown id", tool: deleteWeightTool, args: `{"date":"2000-01-02","id":9}`, hash: "f59dced14c8d59af5659efef83daebc2193a535c3fa301051973f4eb40168261"},
		{name: "weight delete", tool: deleteWeightTool, args: `{"date":"2000-01-02","confirm":true}`, hash: "8c6ebc79d04bdea62a07c0bf5dd8fbc137d50c2e0272b41336b3c991cb0b3b23"},
		{name: "goals", tool: "health_goals", args: `{}`, hash: "bea832ae2333cfabd7dda4c78fd1a3841760b8ab34d90e56fd8797ca9cd62226"},
		{name: "challenges", tool: "health_challenges", args: `{}`, hash: "641671886771fa14de57a4a158759f2a74244d41197455e19b3ba9767c221649"},
		{name: "gear", tool: "gear_list", args: `{}`, hash: "89955fdf93e1f4292199d79d6924faa65e8fcf995e44c83044b976061c861764"},
		{name: "gear link", tool: "gear_link", args: `{"gear":"g1","activity":1001}`, hash: "3d8c04551d8175e4fee967dcbfec57dc4dd4b81322105315c1e2ffdf0a3e7cfa"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, test.mode, test.tool, test.args), test.hash)
		})
	}
}
