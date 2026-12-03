package cli

import (
	"context"
	"errors"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// sessionCommand is the dispatch contract for extracted feature adapters.
type sessionCommand func(context.Context, *watchsession.Session, []string) error

func (c *cli) sessionCommands() map[string]sessionCommand {
	return map[string]sessionCommand{
		"settings":      c.settings,
		cloudCommand:    c.cloud,
		"activity":      c.activity,
		"gpx":           c.gpx,
		"health":        c.health,
		"workouts":      c.workouts,
		"store":         c.store,
		"updates":       c.updates,
		"software":      c.software,
		"upkeep":        c.upkeep,
		musicCommand:    c.music,
		"apps":          c.apps,
		"app-hide":      c.appHide,
		"app-show":      c.appShow,
		"app-restore":   c.appRestore,
		"app-pending":   c.appPending,
		"app-order":     c.appOrder,
		"app-favourite": c.appFavourite,
		"app-rm":        c.appRm,
		"app-settings":  c.appSettings,
		"app-schema":    c.appSchema,
		"info":          c.info,
		"ls":            c.ls,
		"cat":           c.cat,
		"put":           c.put,
		"rm":            c.rm,
		"mkdir":         c.mkdir,
		"hidden":        c.hidden,
		"mtp":           c.mtp,
		"decode":        c.decode,
	}
}

// runSession uses the runtime's existing Manager for extracted adapters.
// runDevice owns runtime shutdown for session and job commands.
func (c *cli) runSession(ctx context.Context, command sessionCommand, args []string) error {
	return c.withSessionAt(ctx, 0, func(ctx context.Context, sess *watchsession.Session) error {
		return command(ctx, sess, args)
	})
}

// withSessionAt scopes one bounded group to the existing Manager and epoch.
func (c *cli) withSessionAt(ctx context.Context, epoch watchsession.ConnectionEpoch, body func(context.Context, *watchsession.Session) error) error {
	manager := c.runtime.Manager()

	lease, err := manager.AcquireAt(ctx, epoch)
	if err != nil {
		return err
	}

	err = body(lease.Context(), lease.Session())
	if errors.Is(err, device.ErrDisconnected) {
		err = errors.Join(err, manager.DropAt(lease.Epoch()))
	}

	return errors.Join(err, lease.Release())
}

// withLease runs body under a fresh operation lease on the current connection.
func (c *cli) withLease(ctx context.Context, body func(context.Context, *watchsession.Session) error) error {
	manager := c.runtime.Manager()

	lease, err := manager.Acquire(ctx)
	if err != nil {
		return err
	}

	err = body(lease.Context(), lease.Session())
	if errors.Is(err, device.ErrDisconnected) {
		err = errors.Join(err, manager.DropAt(lease.Epoch()))
	}

	return errors.Join(err, lease.Release())
}

type sessionJobCommand func(context.Context, []string) error

func (c *cli) sessionJob(cmd string, args []string) sessionJobCommand {
	if cmd == musicCommand && deviceJob(cmd, args) {
		return c.musicJob
	}

	return nil
}

// runSessionJob connects once, then releases the initial lease before job/epoch
// admission. Host I/O and per-file operations retain the original batch order.
func (c *cli) runSessionJob(ctx context.Context, command sessionJobCommand, args []string) error {
	lease, err := c.runtime.Manager().Acquire(ctx)
	if err != nil {
		return err
	}

	c.epoch = lease.Epoch()
	if err := lease.Release(); err != nil {
		return err
	}

	return c.runBoundJob(ctx, func(ctx context.Context) error { return command(ctx, args) })
}
