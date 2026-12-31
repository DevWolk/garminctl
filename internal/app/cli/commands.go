package cli

import (
	"context"
	"slices"

	activitiescli "github.com/DevWolk/garminctl/internal/containers/activities/ui/cli"
	applicationcli "github.com/DevWolk/garminctl/internal/containers/application/ui/cli"
	appscli "github.com/DevWolk/garminctl/internal/containers/apps/ui/cli"
	connectcli "github.com/DevWolk/garminctl/internal/containers/connect/ui/cli"
	healthcli "github.com/DevWolk/garminctl/internal/containers/health/ui/cli"
	musiccli "github.com/DevWolk/garminctl/internal/containers/music/ui/cli"
	navigationcli "github.com/DevWolk/garminctl/internal/containers/navigation/ui/cli"
	settingscli "github.com/DevWolk/garminctl/internal/containers/settings/ui/cli"
	storecli "github.com/DevWolk/garminctl/internal/containers/store/ui/cli"
	updatescli "github.com/DevWolk/garminctl/internal/containers/updates/ui/cli"
	upkeepcli "github.com/DevWolk/garminctl/internal/containers/upkeep/ui/cli"
	watchcli "github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	workoutscli "github.com/DevWolk/garminctl/internal/containers/workouts/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
)

// commands are all commands in the order of the help.
func commands() []clix.Command[*cli] {
	return slices.Concat(
		feature(watchcli.Table()),
		feature(settingscli.Table()),
		feature(appscli.Table()),
		feature(updatescli.Table()),
		feature(connectcli.Table()),
		feature(activitiescli.Table()),
		feature(healthcli.Table()),
		feature(workoutscli.Table()),
		feature(musiccli.Table()),
		feature(navigationcli.Table()),
		feature(upkeepcli.Table()),
		feature(storecli.Table()),
		feature(applicationcli.Table()),
		[]clix.Command[*cli]{
			{Name: "desktop", Help: "open the installed native app", Run: (*cli).desktop},
			{Name: "autostart", Args: "[on|off|status]", Help: "manage the background server at Windows sign-in", Run: (*cli).autostart},
			{Name: "serve", Args: "[-addr ADDRESS] [-autosync=false] [-tools PROFILES] [-read-only]", Help: "run the web UI, HTTP API and HTTP MCP server", Run: (*cli).serve},
			{Name: "mcp", Args: "[-tools PROFILES] [-read-only]", Help: "run the MCP server on stdio", Run: (*cli).mcp},
			{Name: "version", Help: "print the version this binary was built from", Run: (*cli).version},
		},
	)
}

// feature binds the commands of a feature to a command line, which builds the
// feature when one of them runs.
func feature[T any](table []clix.Command[T]) []clix.Command[*cli] {
	bound := make([]clix.Command[*cli], 0, len(table))

	for _, command := range table {
		run := func(c *cli, ctx context.Context, line *clix.Line) error {
			return c.withFeatures(ctx, func(ctx context.Context, services *di.Container) error {
				on, err := di.Get[T](services)
				if err != nil {
					return err
				}

				return command.Run(on, ctx, line)
			})
		}
		bound = append(bound, clix.Command[*cli]{Name: command.Name, Args: command.Args, Help: command.Help, Run: run})
	}

	return bound
}
