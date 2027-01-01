package container

import (
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/di"
)

// port resolves one service of a graph.
func port[T any](t *testing.T, services *di.Container) T {
	t.Helper()

	value, err := di.Get[T](services)
	if err != nil {
		t.Fatal(err)
	}

	return value
}

// The graph checks that a port is bound, not to what: a folder of another
// feature would pass.
func TestServerBindsEachPortToItsOwnValue(t *testing.T) {
	t.Parallel()

	runtime := newTestRuntime(t)

	host := newTestHost(t)

	services, err := NewServer(runtime, host)
	if err != nil {
		t.Fatal(err)
	}

	folders := map[string]string{
		"":         string(port[upkeep.CacheDir](t, services)),
		"backups":  string(port[watch.BackupRoot](t, services)),
		"exports":  string(port[activities.ExportDir](t, services)),
		"settings": port[*settings.SnapshotStore](t, services).Dir,
	}
	for name, got := range folders {
		if want := filepath.Join(host.Cache, name); got != want {
			t.Errorf("folder=%s, want %s", got, want)
		}
	}

	if port[activities.DecodeFirst](t, services) {
		t.Error("a server would hold an answer until every file is decoded")
	}
}
