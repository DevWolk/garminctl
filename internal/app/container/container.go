// Package container joins the features of one process: it registers their
// providers and the ports one feature takes from another. What it hands out are
// plain values; only the providers and internal/app see the injector.
package container

import (
	"github.com/samber/do/v2"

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
	settingsprovider "github.com/DevWolk/garminctl/internal/containers/settings/provider"
	storeprovider "github.com/DevWolk/garminctl/internal/containers/store/provider"
	updatesprovider "github.com/DevWolk/garminctl/internal/containers/updates/provider"
	upkeepprovider "github.com/DevWolk/garminctl/internal/containers/upkeep/provider"
	watchprovider "github.com/DevWolk/garminctl/internal/containers/watch/provider"
	workoutsprovider "github.com/DevWolk/garminctl/internal/containers/workouts/provider"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// Host is what the process supplies beside its runtime.
type Host struct {
	// Account opens the one Garmin Connect client of the process. A command that
	// needs no account never calls it.
	Account func() *gc.Client
	// ForgetCopies deletes the copies of the saved session at sign-out.
	ForgetCopies connect.ForgetCopies
	// DecodeFirst is set by a process that ends with its answer.
	DecodeFirst health.DecodeFirst
	// Output takes what the CLI adapters write; a server leaves it empty.
	Output clix.Output
	// Application supplies the ports of the application feature. A server leaves
	// it nil, so nothing it serves can reach an installation.
	Application func() application.Ports
}

// New registers every feature over the process owners in runtime. A service is
// built when it is first asked for, and once.
//
// The container owns nothing: runtime opens and closes the watch and its jobs,
// so the injector is never shut down.
func New(runtime *process.Runtime, host Host) do.Injector {
	injector := do.New(
		appsprovider.Package,
		connectprovider.Package,
		healthprovider.Package,
		musicprovider.Package,
		navigationprovider.Package,
		settingsprovider.Package,
		storeprovider.Package,
		updatesprovider.Package,
		upkeepprovider.Package,
		watchprovider.Package,
		workoutsprovider.Package,
		ports,
		do.Eager(runtime),
		do.Lazy(func(do.Injector) (*gc.Client, error) { return host.Account(), nil }),
		do.Eager(host.ForgetCopies),
		do.Eager(host.DecodeFirst),
		do.Eager(host.Output),
	)

	if host.Application != nil {
		applicationprovider.Package(injector)
		do.Provide(injector, func(do.Injector) (application.Ports, error) { return host.Application(), nil })
	}

	return injector
}
