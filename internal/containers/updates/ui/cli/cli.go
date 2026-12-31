// Package cli offers the updates of the watch on the command line.
package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions updates.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "updates", Help: "check Garmin for firmware/data updates and app updates", Run: (*Commands).check},
		{Name: "updates install", Args: "PART", Help: "download and queue a part number from updates", Run: (*Commands).install},
		{Name: "updates rm", Args: "PART", Help: "delete an update file the watch kept after an unplug", Run: (*Commands).removeFile},
		{Name: "software", Help: "installed software components (device.fit)", Run: (*Commands).software},
	}
}

// check keeps the results of one check when the other fails, and fails then.
func (c *Commands) check(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	_, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		sw, swErr := c.Actions.CheckSoftware.Run(ctx, sess)
		apps, appErr := c.Actions.CheckApps.Run(ctx, sess)

		return nil, errors.Join(c.reportUpdates(sw, swErr, apps, appErr), ctx.Err())
	})

	return err
}

func (c *Commands) reportUpdates(sw []updates.SoftwareUpdate, swErr error, apps []updates.AppUpdate, appErr error) error {
	checkErrors, checkErr := updateCheckErrors(swErr, appErr, apps)
	if c.JSON {
		out := map[string]any{"software": sw, "apps": apps}
		if len(checkErrors) > 0 {
			out["errors"] = checkErrors
		}

		return errors.Join(clix.PrintJSON(c.Out, out), checkErr)
	}

	c.Out.Println("Watch software (Garmin update service):")

	switch {
	case swErr != nil:
		c.Out.Println("  error:", swErr)
	case len(sw) == 0:
		c.Out.Println("  no software updates found")
	}

	for _, u := range sw {
		kind := u.DataType
		if u.IsPrimaryFirmware {
			kind = "firmware"
		}

		state := "available"
		if u.IsProductInstalled {
			state = "installed"
		}

		c.Out.Printf("  %-14s %-34s %-8s %-9s %s  %.1f MB -> %s/%s\n", u.PartNumber, u.ProductName, u.Version, kind, state, float64(u.SizeBytes)/1e6, u.InstallPath, u.FileName)
	}

	c.Out.Println("Connect IQ apps:")

	if appErr != nil {
		c.Out.Println("  error:", appErr)
	}

	for _, a := range apps {
		st := "up to date"

		switch {
		case a.UpdateAvailable:
			st = fmt.Sprintf("update available: v%d (%s) at %s", a.LatestVersion, a.LatestName, a.StoreURL)
		case a.Error != "":
			st = a.Error
		}

		c.Out.Printf("  %-20s v%-4d %s\n", a.App.Name, a.InstalledVersion, st)
	}

	return checkErr
}

func (c *Commands) install(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	res, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*updates.InstallResult, error) {
		return c.Actions.InstallSoftware.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() { c.Out.Printf("wrote %s (%d bytes)\n%s\n", res.Path, res.Bytes, res.Note) })
}

func (c *Commands) removeFile(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	r, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*updates.RemovedUpdateFile, error) {
		return c.Actions.RemoveUpdateFile.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	return c.Print(r, func() { c.Out.Printf("removed %s (%d bytes)\n", r.Path, r.Bytes) })
}

func (c *Commands) software(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	parts, err := c.Manager.Use(ctx, c.Actions.Inventory.Run)
	if err != nil {
		return err
	}

	return c.Print(parts, func() {
		for _, p := range parts {
			c.Out.Printf("%s\t%.2f\n", p.PartNumber, p.Version)
		}
	})
}

func updateCheckErrors(swErr, appErr error, apps []updates.AppUpdate) (map[string]string, error) {
	for _, app := range apps {
		if app.Error != "" {
			appErr = errors.Join(appErr, fmt.Errorf("app %s: %s", app.App.ID, app.Error))
		}
	}

	out := make(map[string]string)

	var checks []error

	if swErr != nil {
		out["software"] = swErr.Error()
		checks = append(checks, fmt.Errorf("software updates: %w", swErr))
	}

	if appErr != nil {
		out["apps"] = appErr.Error()
		checks = append(checks, fmt.Errorf("app updates: %w", appErr))
	}

	return out, errors.Join(checks...)
}
