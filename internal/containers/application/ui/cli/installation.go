package cli

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// status prints what the installer helper recorded for the last installation
// handed over by the application. It starts nothing and verifies no package.
func (c *Commands) status(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	outcome, err := c.Actions.ReadLastResult.Run(ctx)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, struct {
			LastInstallation *application.InstallationOutcome `json:"lastInstallation"`
		}{outcome})
	}

	if outcome == nil {
		c.Out.Println("No installation started from the application has been recorded.")
	} else {
		c.Out.Println(outcome.Summary())
	}

	return nil
}
