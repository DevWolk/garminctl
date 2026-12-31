// Package cli runs garminctl command lines: it reads the global flags and hands
// the rest to a command of the program or of a feature.
package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

const program = "garminctl"

const helpHead = `garminctl - manage a Garmin watch over USB

Usage: garminctl [global flags] <command> [args]
       garminctl <command> -h

Global flags:
  -root DIR                       use a mounted watch folder or dump (or set GARMINCTL_ROOT)
  -device ID                      device ID (default: first Garmin device)
  -json                           machine-readable output where applicable

Commands:
`

const helpEnd = `
Exit status: 0 ok, 1 failure, 2 usage error, 130 interrupted.
`

type cli struct {
	root   string
	devID  string
	asJSON bool
	out    *clix.Printer // program output
	errOut *clix.Printer // prompts and diagnostics
	// buildVersion names the build for the version command and the servers.
	buildVersion string
	releaseKey   string
	host         container.Host
}

// Run executes one command line, writing program output to stdout and
// prompts and diagnostics to stderr. version names the build. releaseKey checks
// the signature of a newer release; no argument and no environment variable can
// choose another one. host is app.ThisComputer outside tests.
func Run(host container.Host, version, releaseKey string, args []string, stdout, stderr io.Writer) error {
	c := &cli{out: clix.NewPrinter(stdout), errOut: clix.NewPrinter(stderr), buildVersion: version, releaseKey: releaseKey, host: host}

	return errors.Join(c.run(args), c.out.Err())
}

func (c *cli) run(args []string) error {
	fs := flag.NewFlagSet(program, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the errors and the help below say it all
	fs.StringVar(&c.root, "root", os.Getenv("GARMINCTL_ROOT"), "")
	fs.StringVar(&c.devID, "device", "", "")
	fs.BoolVar(&c.asJSON, "json", false, "")

	err := fs.Parse(args)

	switch {
	case errors.Is(err, flag.ErrHelp):
		c.printHelp()
		return err
	case err != nil:
		return refusal.Invalidf("%v; %s -h lists the flags", err, program)
	case fs.NArg() == 0:
		c.printHelp()
		return refusal.Invalidf("command required")
	}

	ctx, stop := untilInterrupted()
	defer stop()

	return clix.Dispatch(ctx, program, commands(), c, fs.Args(), c.errOut)
}

func (c *cli) printHelp() {
	c.errOut.Print(helpHead)
	clix.PrintHelp(c.errOut, commands())
	c.errOut.Print(helpEnd)
}

// untilInterrupted returns a context that the first Ctrl-C ends. A file that is
// being written to the watch is still finished after that; a second Ctrl-C does
// not wait for it.
func untilInterrupted() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)

	return ctx, stop
}

// withFeatures lends body the features over a runtime that ends with it. A feature
// is built when body asks for it, and nothing opens the watch before a command
// borrows it.
func (c *cli) withFeatures(ctx context.Context, body func(context.Context, *di.Container) error) (err error) {
	watch := devicehost.New(c.root, c.devID)
	runtime := app.NewRuntime(ctx, watch.Open, c.host)

	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()

		err = errors.Join(err, runtime.Close(closeCtx), watch.Close())
	}()

	services, err := app.NewCommandContainer(runtime, c.host, clix.Output{Out: c.out, ErrOut: c.errOut, JSON: c.asJSON}, c.buildVersion, c.releaseKey)
	if err != nil {
		return err
	}

	return body(runtime.Context(), services)
}

func (c *cli) version(_ context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	c.out.Println(program, c.buildVersion)

	return nil
}
