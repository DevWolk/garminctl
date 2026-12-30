// Package cli runs garminctl command lines: it parses global flags, opens the
// watch through the app runtime and dispatches to the feature CLI adapters.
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
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

//nolint:dupword // command names repeat at the start of consecutive usage lines
const usage = `garminctl - manage a Garmin watch over USB

Usage: garminctl [global flags] <command> [args]

Global flags:
  -root DIR                       use a mounted watch folder or dump (or set GARMINCTL_ROOT)
  -device ID                      device ID (default: first Garmin device)
  -json                           machine-readable output where applicable

Commands:
  devices                         list connected devices
  info                            show the connected watch
  ls [PATH]                       list a directory on the watch
  cat [-o FILE] PATH              read a file (prints text or writes to FILE)
  put FILE PATH                   write a local file to the watch
  rm PATH                         delete a file on the watch
  mkdir PATH                      create a folder on the watch
  hidden [-write-test] PATH       list hidden files through the Windows MTP bridge
  mtp OPCODE [PARAM...]           read a raw PTP operation through the Windows MTP bridge
  decode PATH                     decode any FIT file on the watch
  settings [-all] [-find TEXT]    show watch settings; -all adds fields without a name or a value
  settings screens [TEXT]         list the data screens of each activity
  settings set [-dry-run] M.F=V   change settings, e.g. deviceSettings.backlightMode=manual
  settings verify                 check that the watch took the changes after unplugging
  settings snapshot | snapshots   save the settings files on the computer, or list the saved ones
  settings diff [FROM [TO]]       compare snapshots, or the newest snapshot with the watch
  apps                            list apps, watch faces, glances and activities
  app-settings APP                show a Connect IQ app's settings (name or file id)
  app-settings set APP K=V [...]  change Connect IQ app settings (V may be an option label)
  app-schema APP [KEY]            show labels and dropdown options of an app's settings
  app-rm APP                      remove a Connect IQ app (finished when the watch is unplugged)
  app-hide REF | app-show REF     hide or show an activity, glance or app on unplug (REF: name, file or id; kind:id for one entry)
  app-pending                     show pending app-list changes
  app-order [-layout registry|request] KIND REF...
                                  put entries of one kind first, in this order, on unplug (experimental)
  app-favourite [-off] [-layout registry|request] KIND REF...
                                  mark entries as favourites on unplug (experimental)
  app-restore FILE                restore a saved app list on unplug
  autostart on|off|status         manage the background server at Windows sign-in
  updates                         check Garmin for firmware/data updates and app updates
  updates install PART            download and queue a part number from updates
  updates rm PART                 delete an update file the watch kept after an unplug
  software                        installed software components (device.fit)
  cloud login [-email X]          sign in and enter a verification code when prompted
                                  or use GARMIN_EMAIL and GARMIN_PASSWORD for credentials
  cloud mfa CODE                  finish a pending sign-in from cloud login
  cloud status | logout           show account status or sign out
  cloud sync [-no-upload] [-no-download]
                                  upload recorded files and download queued items
  cloud messages                  what Garmin Connect has queued for the watch
  cloud settings                  device settings kept by Garmin Connect
  cloud settings set K=V ...      save settings in Connect and fetch queued changes
  cloud get|post|get1|post1 URL [BODY]
                                  call Connect APIs; get1/post1 use OAuth1
  activities [-n N] [-wait]       list activities; -wait finishes decoding all files
  analyze history [-from D] [-to D] [-sport S] [-n N] [-connect]
                                  activities on the watch, kept after deletion, and from Connect
  analyze compare FILE1 FILE2...  compare 2 to 5 activities (connect:ID for Connect ones)
  analyze similar [-n N] FILE     activities of the same sport, distance and duration
  analyze volume [-period week|month|range] [-from D] [-to D] [-count N]
                                  training volume per period with the change from the one before
  analyze load [-days N] [-rest BPM] [-max BPM] [-threshold BPM]
                                  fitness, fatigue and form from heart-rate training stress
  analyze effort FILE             cardiac drift and climbs of a watch activity
  analyze strength [-exercise NAME] [-connect]
                                  sets, estimated one-rep max and next weight per exercise
  activity FILE                   one activity with laps and a downsampled track
  activity -export gpx|tcx|csv [-o OUT] FILE
                                  write the whole track as GPX, TCX or CSV
  health [-days N]                daily health from Garmin Connect
  health day YYYY-MM-DD           intraday heart rate, stress, body battery, SpO2, respiration, steps, sleep and water
  health history [DAYS]           health history for up to a year
  health extras                   fitness metrics, records, badges and weight history
  health weight KG                log a weigh-in in Garmin Connect
  health weigh-ins DAY            a day's weight entries with their ids
  health rm-weight DAY ID         delete a weight entry from Garmin Connect
  health water ML [DAY]           add water to a day's intake (negative takes it away)
  health activities [-n N ...]    activities stored in Garmin Connect (-from, -to, -type, -search, -start)
  health activity ID              one Connect activity with effort, laps, zones, weather and sets
  health edit ID [-name ...]      change name, description, type, effort (-rpe) or feel of an activity
  health sets ID SETS.json        replace the strength sets of a Connect activity
  health rm-activity ID           delete an activity from Garmin Connect
  health import FILE              import a FIT, GPX or TCX file into Garmin Connect
  health goals [STATUS]           Connect goals: active, future or past
  health challenges               badge, ad hoc and virtual challenges
  health gear                     gear with distance and activity totals
  health gear-link [-unlink] GEAR ACTIVITY  add gear to an activity, or remove it
  workouts                        workouts stored in Garmin Connect
  workouts create FILE.json [-send] [-local]
                                  save in Connect; -send attempts USB delivery, -local saves only to the watch
  workouts send ID                send an existing Connect workout to the watch
  workouts rm ID                  delete a workout from Garmin Connect
  workouts exercises [-catalog LIST] [-muscle MUSCLE] [WORDS]
                                  exercise ids for workout steps, with their muscles
  music ls | music add [-folder Music] FILE... | music rm PATH | music playlist NAME TRACK...
  gpx ls                          GPX files waiting for the watch, courses and saved locations
  gpx send FILE                   copy a GPX file to the watch; a watch may ignore it
  gpx course FILE                 turn a GPX track or route into a course file on the watch
  gpx places FILE                 turn a GPX file's waypoints into a saved-locations file on the watch
  gpx rm PATH SIZE                delete a file gpx ls listed, if its size still matches
  upkeep crashes                  the watch's error log and the files in Garmin/Debug
  upkeep storage                  space by kind of file, capacity and memory dumps
  upkeep free-space [-dry-run]    copy old memory dumps to the computer, then remove them
  upkeep satellite [update]       satellite data the watch holds; update downloads fresh data
  store search WORDS [-type T] [-sort S]
                                  search the Connect IQ store for this watch
  store list [-type watchface] [-sort mostPopular]
                                  browse by type
  store info APP_ID               details and reviews of one store app
  backup DIR [-skip Music,Podcasts,Audiobooks]
                                  copy the watch's storage to a folder
  desktop                         open the installed native app
  application status              show the result of the last update installed from the app
  application recovery list       list retained application packages (metadata only)
  application recovery export ID  verify and export a package for manual recovery
  application recovery remove-package ID
                                  delete one saved application package
  application recovery snapshots  list local application backup metadata
  application recovery inspect ID verify a backup's files without restoring data
  application recovery remove-snapshot ID
                                  delete one application data backup
  serve [-addr 127.0.0.1:8787] [-autosync=false]
                                  run the web UI, HTTP API and HTTP MCP server
  mcp                             run the MCP server on stdio
  version                         print the version this binary was built from

Exit status: 0 ok, 1 failure, 2 usage error, 130 interrupted.
`

const (
	applicationCommand = "application"
	cloudCommand       = "cloud"
	devicesCommand     = "devices"
	musicCommand       = "music"

	workoutsCommand = "workouts"
)

type cli struct {
	runtime  *process.Runtime
	services *di.Container // the features over runtime
	epoch    watchsession.ConnectionEpoch
	root     string
	devID    string
	asJSON   bool
	out      *clix.Printer // program output
	errOut   *clix.Printer // prompts and diagnostics
	// buildVersion names the build for the version command and the servers.
	buildVersion    string
	updatePublicKey string
}

// jobCommand runs after the initial watch lease has been released.
type jobCommand func(ctx context.Context, args []string) error

// plainCommand runs without the watch.
type plainCommand func(ctx context.Context, args []string) error

// Run executes one command line, writing program output to stdout and
// prompts and diagnostics to stderr. version names the build.
func Run(version string, args []string, stdout, stderr io.Writer) error {
	return RunWithUpdateKey(version, "", args, stdout, stderr)
}

// RunWithUpdateKey adds only the build-time public pin for application recovery.
// Command arguments and environment variables cannot choose the trust root.
func RunWithUpdateKey(version, compiledKey string, args []string, stdout, stderr io.Writer) error {
	c := &cli{out: clix.NewPrinter(stdout), errOut: clix.NewPrinter(stderr), buildVersion: version, updatePublicKey: compiledKey}

	return errors.Join(c.run(args), c.out.Err())
}

func (c *cli) run(args []string) error {
	fs := c.flagSet("garminctl")
	fs.Usage = func() { c.errOut.Print(usage) }

	fs.StringVar(&c.root, "root", os.Getenv("GARMINCTL_ROOT"), "watch folder or dump instead of MTP (default: GARMINCTL_ROOT)")
	fs.StringVar(&c.devID, "device", "", "device ID")
	fs.BoolVar(&c.asJSON, "json", false, "JSON output")

	if err := clix.ParseFlags(fs, args); err != nil {
		return err
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return clix.UsageErrorf("command required")
	}

	ctx, stop := untilInterrupted()
	defer stop()

	cmd, rest := rest[0], rest[1:]

	if fn, ok := c.plainCommands()[cmd]; ok {
		return fn(ctx, rest)
	}

	if c.withoutWatch(cmd, rest) == nil && c.jobCommands()[cmd] == nil && c.sessionCommands()[cmd] == nil {
		fs.Usage()
		return clix.UsageErrorf("unknown command %q", cmd)
	}

	return c.runFeature(ctx, cmd, rest)
}

// untilInterrupted returns a context that the first Ctrl-C ends. A file that is
// being written to the watch is still finished after that; a second Ctrl-C does
// not wait for it.
func untilInterrupted() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)

	return ctx, stop
}

// bind registers the features over runtime. One is built when its command runs,
// and nothing opens the watch before.
func (c *cli) bind(runtime *process.Runtime) (err error) {
	c.runtime = runtime
	c.services, err = app.NewCommandContainer(runtime, clix.Output{Out: c.out, ErrOut: c.errOut, JSON: c.asJSON}, c.buildVersion, c.updatePublicKey)

	return err
}

// runFeature runs a feature's command over a runtime that ends with it.
func (c *cli) runFeature(ctx context.Context, cmd string, args []string) (err error) {
	host := devicehost.New(c.root, c.devID)
	runtime := app.NewRuntime(ctx, host.Open)

	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()

		err = errors.Join(err, runtime.Close(closeCtx), host.Close())
	}()

	if err := c.bind(runtime); err != nil {
		return err
	}

	if command := c.withoutWatch(cmd, args); command != nil {
		return command(ctx, args)
	}

	if job := c.sessionJob(cmd, args); job != nil {
		return c.runSessionJob(runtime.Context(), job, args)
	}

	// cloud sync is a device job; the other cloud commands borrow a session.
	if command := c.sessionCommands()[cmd]; command != nil && (cmd != cloudCommand || !deviceJob(cmd, args)) {
		return c.runSession(runtime.Context(), command, args)
	}

	lease, err := runtime.Manager().Acquire(runtime.Context())
	if err != nil {
		return err
	}

	c.epoch = lease.Epoch()
	if err := lease.Release(); err != nil {
		return err
	}

	return c.runDeviceJob(runtime.Context(), cmd, c.jobCommands()[cmd], args)
}

// plainCommands are the commands of the program itself. A server they start has
// a runtime of its own.
func (c *cli) plainCommands() map[string]plainCommand {
	return map[string]plainCommand{
		"version":   c.version,
		"serve":     c.serve,
		"desktop":   c.desktop,
		"autostart": c.autostart,
		"mcp":       c.mcp,
	}
}

func (c *cli) version(_ context.Context, _ []string) error {
	c.out.Println("garminctl", c.buildVersion)
	return nil
}

// flagSet creates a subcommand flag set whose messages go to stderr.
func (c *cli) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.errOut)

	return fs
}

func deviceJob(cmd string, args []string) bool {
	if cmd == "activities" || cmd == "analyze" || cmd == "backup" {
		return true
	}

	if len(args) == 0 {
		return false
	}

	return (cmd == cloudCommand && args[0] == "sync") || (cmd == musicCommand && (args[0] == "add" || args[0] == "rm"))
}

func (c *cli) runDeviceJob(ctx context.Context, cmd string, fn jobCommand, args []string) error {
	if cmd == "activities" || cmd == "analyze" || cmd == cloudCommand {
		return fn(ctx, args)
	}

	return c.runBoundJob(ctx, func(ctx context.Context) error { return fn(ctx, args) })
}

// runBoundJob retains admission and connection identity between operation leases.
func (c *cli) runBoundJob(ctx context.Context, body func(context.Context) error) error {
	release, err := c.runtime.Manager().Gate().EnterJob(ctx)
	if err != nil {
		return err
	}
	defer release()

	bound, releaseEpoch, err := c.runtime.Manager().BindEpoch(ctx, c.epoch)
	if err != nil {
		return err
	}
	defer releaseEpoch()

	return body(bound)
}
