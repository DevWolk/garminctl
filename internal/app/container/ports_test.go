package container

import (
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/paths"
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

	services, err := NewServer(runtime, newTestHost(t))
	if err != nil {
		t.Fatal(err)
	}

	folders := map[string]string{
		"":          port[upkeep.CacheDir](t, services)(),
		"backups":   port[watch.BackupRoot](t, services)(),
		"exports":   port[health.ExportDir](t, services)(),
		"satellite": port[upkeep.SatelliteConfig](t, services).StateDir,
	}
	for name, got := range folders {
		if want := filepath.Join(paths.Cache(), name); got != want {
			t.Errorf("folder=%s, want %s", got, want)
		}
	}

	if port[health.DecodeFirst](t, services) {
		t.Error("a server would hold an answer until every file is decoded")
	}
}
