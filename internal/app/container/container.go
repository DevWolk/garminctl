// Package container joins the features of one process: it lists their providers
// and binds the process owners and the ports one feature takes from another.
// What it hands out are plain values; only the providers and internal/app see
// the graph.
package container

import (
	"io"
	"slices"
	"sync"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/application"
	applicationprovider "github.com/DevWolk/garminctl/internal/containers/application/provider"
	appsprovider "github.com/DevWolk/garminctl/internal/containers/apps/provider"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	connectprovider "github.com/DevWolk/garminctl/internal/containers/connect/provider"
	"github.com/DevWolk/garminctl/internal/containers/health"
	healthprovider "github.com/DevWolk/garminctl/internal/containers/health/provider"
	musicprovider "github.com/DevWolk/garminctl/internal/containers/music/provider"
	navigationprovider "github.com/DevWolk/garminctl/internal/containers/navigation/provider"
	"github.com/DevWolk/garminctl/internal/containers/settings"
	settingsprovider "github.com/DevWolk/garminctl/internal/containers/settings/provider"
	storeprovider "github.com/DevWolk/garminctl/internal/containers/store/provider"
	updatesprovider "github.com/DevWolk/garminctl/internal/containers/updates/provider"
	upkeepprovider "github.com/DevWolk/garminctl/internal/containers/upkeep/provider"
	watchprovider "github.com/DevWolk/garminctl/internal/containers/watch/provider"
	workoutsprovider "github.com/DevWolk/garminctl/internal/containers/workouts/provider"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// features lists every feature that works with a watch or the account. A new
// feature is one line here; its adapters are offered in this order.
var features = []di.Module{
	settingsprovider.Module,
	watchprovider.Module,
	appsprovider.Module,
	storeprovider.Module,
	updatesprovider.Module,
	upkeepprovider.Module,
	musicprovider.Module,
	navigationprovider.Module,
	workoutsprovider.Module,
	healthprovider.Module,
	connectprovider.Module,
}

// Host is what the process supplies beside its runtime.
type Host struct {
	// Account opens the one Garmin Connect client of the process; it is called once.
	Account func() *gc.Client
	// Snapshots keeps the watch settings saved before a change.
	Snapshots *settings.SnapshotStore
	// ForgetCopies deletes the copies of the saved session at sign-out.
	ForgetCopies connect.ForgetCopies
}

// Command is what one command line supplies beside its Host.
type Command struct {
	// Output takes what the command prints.
	Output clix.Output
	// Application supplies the ports of the application commands.
	Application func() application.Ports
}

// NewServer builds every feature over the process owners in runtime. The
// application feature is left out, so nothing a server offers can reach an
// installation. shell registers what the shell itself asks of the features.
//
// The graph owns nothing: runtime opens and closes the watch and its jobs.
func NewServer(runtime *process.Runtime, host Host, shell ...di.Module) (*di.Container, error) {
	account := host.Account() // a server opens it at the start
	host.Account = func() *gc.Client { return account }

	modules := append(shared(runtime, host), func(r *di.Registry) {
		nowhere := clix.NewPrinter(io.Discard) // a server prints no command output

		di.Value(r, clix.Output{Out: nowhere, ErrOut: nowhere, JSON: false})
		di.Value(r, health.DecodeFirst(false))
	})

	return di.New(append(modules, shell...)...)
}

// NewCommand registers every feature for one command line, which builds only
// what its command asks for: one that needs no account does not open it.
func NewCommand(runtime *process.Runtime, host Host, command Command) (*di.Container, error) {
	return di.Lazy(commandModules(runtime, host, command)...)
}

func commandModules(runtime *process.Runtime, host Host, command Command) []di.Module {
	return append(shared(runtime, host), applicationprovider.Module, func(r *di.Registry) {
		di.Value(r, command.Output)
		di.Value(r, health.DecodeFirst(true)) // the process ends with its answer
		di.Provide(r, func(*di.Resolver) (application.Ports, error) { return command.Application(), nil })
	})
}

// shared are the features with the owners and ports both kinds of process have.
func shared(runtime *process.Runtime, host Host) []di.Module {
	return append(slices.Clone(features), ports, func(r *di.Registry) {
		di.Value(r, runtime)
		di.Value(r, connect.OpenAccount(sync.OnceValue(host.Account)))
		di.Value(r, host.Snapshots)
		di.Value(r, host.ForgetCopies)
	})
}
