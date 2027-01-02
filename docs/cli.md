# CLI

`garminctl` runs one command at a time. Most commands open the watch, do their
work and exit; `serve` and `mcp` keep running until you stop them.

```sh
garminctl devices          # which watches does this computer see?
garminctl info             # model, software, storage, pending changes
garminctl settings         # watch settings
garminctl -h               # every command
```

## Install

The [desktop packages](desktop.md#install) include the CLI. To install only
the CLI:

1. Download the archive for your system from
   [GitHub Releases](https://github.com/DevWolk/garminctl/releases/latest).
   There are Windows and Linux archives for amd64 and arm64. `checksums.txt`
   holds their SHA-256 sums.
2. Unpack it.
3. Put `garminctl.exe` or `garminctl` from the unpacked folder on your `PATH`.

These portable builds reach the watch on Windows and WSL, and read
[directory copies](#global-options) everywhere. They cannot use USB directly on
Linux; see [USB access](desktop.md#usb-access).

Windows Setup installs the CLI but does not put it on `PATH`; see
[run the CLI on Windows](desktop.md#run-the-cli-on-windows).

With Go, install from source:

```sh
go install github.com/DevWolk/garminctl/cmd/garminctl@latest
```

A source build with native Linux USB needs CGO, `pkg-config` and the libusb
development headers (`libusb-1.0-0-dev` on Ubuntu).

To replace an installed CLI with a newer one, see
[updating garminctl](updating.md).

## Global options

```sh
garminctl [global flags] COMMAND [args]
garminctl COMMAND -h               # the arguments and flags of one command
```

| Flag | Default | Use |
| --- | --- | --- |
| `-device ID` | Chosen automatically | Use the watch with this ID from `garminctl devices`. |
| `-root DIR` | `GARMINCTL_ROOT`, otherwise USB | Read a directory instead of USB: a mounted watch or a copy that contains `GARMIN/`. |
| `-json` | Off | Print JSON, where the command supports it. |

Global flags come before the command: `garminctl -root ./watch-dump info`. The
flags of a command may stand before or after its arguments; `--` ends them, for
a name that starts with `-`.

The command line is read before anything else happens. An unknown flag, a
missing or an extra argument ends the command with exit status 2, without
opening the watch or asking Garmin.

**Which watch is used.** On Windows and WSL, garminctl lists Windows portable
devices and picks the first Garmin. On native Linux it lists Garmin USB devices;
with several connected, `-device ID` is required. An ID belongs to the
transport that listed it. `-root` takes precedence over USB.

**Offline work.** With `-root DIR`, commands read and write the directory
instead of a watch. A change that the watch would apply after unplugging, such
as a settings change, is only written there as a pending file. Storage size and
the `hidden` and `mtp` commands are unavailable, and `devices` still lists USB
devices.

**Connections.** A standalone command opens its own connection. The web UI and
HTTP MCP share their server's connection instead; see [MCP](mcp.md).

**Exit status.** `0` success, `1` failure, `130` interrupted, and `2` for a mistake in
the command line: a flag, the number of arguments or a value that is not accepted. A
value that only the watch or Garmin Connect can judge is refused after they were asked.

## When changes take effect

| Change | Takes effect |
| --- | --- |
| `settings set` | After you unplug the watch. |
| `app-hide`, `app-show`, `app-restore`, `app-order`, `app-favourite` | After you unplug the watch. |
| `app-rm` | Completes after you unplug the watch. |
| `app-settings set` | Immediately. |
| `updates install` | The watch installs the update after you unplug it. |
| `upkeep satellite update` | The watch reads the new data after you unplug it. |
| `workouts create -local`, `workouts send`, `cloud sync` downloads | After you unplug the watch. |
| `gpx send` | After you unplug the watch, if it takes the file in. A file `gpx ls` still lists was not taken in. |
| `gpx course`, `gpx places` | After you unplug the watch, if it takes the file in. |
| `put`, `rm`, `mkdir`, `music add`, `music rm`, `music playlist`, `gpx rm`, `updates rm`, `upkeep free-space` | The file is written or deleted immediately. |

How garminctl writes each change:

- **Watch settings** go to a change file in `GARMIN/NewFiles`. garminctl never
  rewrites `GARMIN/Settings/Settings.fit`.
- **`app-hide` and `app-show`** write `GARMIN/Apps/IN.BIN`, but only after
  writing and reading back a private copy of `OUT.BIN` and any pending `IN.BIN`
  in the [cache directory](desktop.md#safety-copies-of-watch-files). If the
  copy fails, or a pending `IN.BIN` cannot be read for a reason other than its
  absence, the command returns an error without changing `IN.BIN`.
- **`app-order` and `app-favourite`** make the same copy. They, `app-hide` and
  `app-show` add up in one pending `IN.BIN`, so one unplug applies them all.
  With `-layout request` the arrangement cannot be combined: it refuses a
  pending `IN.BIN`, and later changes wait for the unplug or `app-pending cancel`.
- **`app-restore`** makes the same copy, then writes the given file to `IN.BIN`. It
  replaces the app-list changes that were waiting.
- **`app-pending cancel`** deletes `IN.BIN`; the watch keeps its lists as they are.
- **`app-settings set`** rewrites the app's `.SET` file after a private copy of
  the current file. If that copy fails, the file is not changed.

Garmin Connect keeps its own copy of some settings and sends it to the watch
again on a later sync. Fields marked `managedByConnect` therefore also need
changing with [`cloud settings set`](#garmin-connect).

## Files and watch information

```text
version                         Print the build version.
devices                         List the watches this computer sees.
info                            Show the watch, software, storage and what waits in GARMIN/NewFiles.
ls [PATH]                       List a directory; the default is the storage root.
cat [-o FILE] PATH              Print a text file, or save a file with -o.
put FILE PATH                   Write a local file to the watch.
rm PATH                         Delete a watch file; folders are refused.
mkdir PATH                      Create a watch directory.
decode PATH                     Decode a FIT file on the watch.
backup [-skip FOLDERS] DIR      Copy the watch's storage to a directory.
hidden [-write-test] PATH       List a folder with its hidden entries.
mtp OPCODE [PARAM...]           Run a raw read operation; numbers are hexadecimal.
```

```sh
garminctl ls GARMIN/Activity
garminctl cat -o settings.fit GARMIN/Settings/Settings.fit
garminctl -json decode GARMIN/Settings/Settings.fit
garminctl backup ./watch-backup
```

- `info` names every file in `GARMIN/NewFiles`, and whether garminctl or Garmin Connect
  made it when the file shows that. For a settings-change file it names up to ten values
  that will differ, and counts the others: those the watch has already, those it cannot
  compare, because the watch does not have the field yet, and messages it does not read.
  Each file is compared with the watch as the files named before it leave it.
- `backup` skips `Music`, `Podcasts` and `Audiobooks` unless you change
  `-skip`. The copy keeps the watch's folder layout, so `-root DIR` can read it
  later. It is not a complete image of the watch: entries that an ordinary
  listing does not show are not copied, a file that cannot be read is reported
  and skipped, and file times are not kept.
- `hidden` and `mtp` are diagnostic commands for a watch on USB. `mtp` needs
  Windows or WSL. `hidden -write-test` first writes, reads and deletes a
  temporary file in the folder. `GARMIN/APPS/MEDIA` gives back other bytes than
  were written; in any other folder that is a fault.

## Settings and apps

```text
settings [-all] [-find TEXT]    Show watch settings; -all adds fields without a name or a value.
settings screens [TEXT]         List the data screens of each activity, or of those TEXT matches.
settings set [-dry-run] M.F=V   Queue watch settings changes; -dry-run only shows them.
settings verify                 Check that the watch took the queued changes.
settings snapshot               Save the watch's settings files on the computer.
settings snapshots              List the saved snapshots; needs no watch.
settings diff [FROM [TO]]       Compare two snapshots, which needs no watch, or a snapshot
                                with the watch.
apps                            List installed apps, watch faces, glances and activities.
app-settings APP                Read a Connect IQ app's settings.
app-settings set APP K=V [...]  Change app settings; option labels are accepted.
app-schema APP [KEY]            Show setting labels, ranges and choices.
app-hide APP | app-show APP     Queue an app-list visibility change.
app-pending [cancel]            Show queued app-list changes, or drop them.
app-restore FILE                Queue a saved app registry.
app-order [-layout registry|request] KIND REF...
                                Queue a new order: the named entries of one kind
                                first, the others after them. Experimental.
app-favourite [-off] [-layout registry|request] KIND REF...
                                Queue favourite marks. Experimental.
app-rm APP                      Remove a Connect IQ app.
updates                         Check for watch software, data and app updates.
updates install PART            Download, verify and write one software or data update.
updates rm PART                 Delete the file of an update the watch did not install.
software                        List installed software components.
```

### Watch settings

A setting is addressed as `message.field=value`. Names come from
`garminctl settings`. Message indexes, numeric fields and array indexes are
accepted too:

```sh
garminctl settings set deviceSettings.backlightMode=manual
garminctl settings set 'hrZone[5].highBpm=180' 'deviceSettings.104[4]=8'
```

The output shows each change with the watch's current value and marks values
the watch already has. `-dry-run` shows the same list without writing
anything.

`-find TEXT` shows only the rows whose message, field, value, its meaning,
units, note or option names contain the text, ignoring case, and searches all
fields.

After you unplug the watch and connect it again, `settings verify` reports for
each recorded change whether the watch took it. A change is `pending` while its
file is still in `GARMIN/NewFiles`, `not applied` when the watch still has the
value from before, `changed since` when it has another one that was set later, for
example on the watch or by a Garmin Connect sync, and `replaced` when a later
change set the same field.

Garmin does not document every setting. garminctl names those whose meaning is
known from other projects or from a watch, and prints what the number means in
brackets, or for a list only the meanings; `guess` marks a name that is not
confirmed. `settings set` takes these names and meanings too, or the numbers beside
the name, for example `2.67` in `phoneNotificationFilter [2.67]`. A list is changed one
value at a time: `settings set 'deviceSettings.controlsMenu[4]=music'`.
`settings verify` then shows whether the watch took the change.

### Data screens

`settings screens` lists the activity profiles in `GARMIN/Sports` with the pages
each activity shows, in the order of the watch, their fields and whether the
page is on. The screens are read only; change them on the watch or in Garmin
Connect.

### Settings snapshots

`settings snapshot` saves `Settings.fit`, the activity profiles in
`GARMIN/Sports`, the app list `OUT.BIN` and the Connect IQ app settings
(`.SET`) as they are on the watch. `settings diff` compares two snapshots by
ID, or by default the newest snapshot with the watch now. It lists the changed
files and, inside FIT files, every added, removed or changed value with its
message, index and field numbers beside the names. Use it after a watch
software update, a Garmin Connect sync or a change made on the watch itself.
Where the snapshots are kept is described in
[where garminctl keeps its data](desktop.md#settings-snapshots-and-applied-changes).

### Apps

Use an app name or file ID from `garminctl apps`. A name, file ID or store ID
that matches more than one app is refused.

The app, glance and activity entries of one app share name and IDs. `app-hide`
and `app-show` therefore also accept `KIND:ID`, with the kind and store ID from
`apps`, for example `glance:<id>`. A reference that matches several entries is
refused, and the error lists their `KIND:ID` references.

`app-order` and `app-favourite` take the kind first (`activity`, `glance`,
`app`) and then entries of that kind. Watches may differ in the
[layout](formats.md#app-registry-and-binaries) they follow and in whether
they show favourites; check the watch's lists after you unplug it, and
`apps` for the favourites it stored. If it stored none, try
`-layout request`.

App settings labels and choices come from the Connect IQ store and are cached
locally. If the cache cannot be written, garminctl logs a warning and uses the
fetched labels; a later run may fetch them again.

New Connect IQ apps arrive through [Garmin Connect's queue](cloud-sync.md#manual-sync)
or by sideloading a `.PRG` file in the [web UI](web-ui.md).

### Watch software updates

`updates install` checks the download's MD5 when Garmin supplies one, then
writes the file to the path Garmin names. `updates` marks an update as
`on the watch` when its file is there already: before an unplug it waits to be
installed; if it is still there after an unplug, the watch did not install it
and `updates rm PART` deletes it. An installed version at that path is never
deleted, nor are files in the main Garmin folder (`GUPDATE.GCD` and
`GUPDATE.GSP` waiting to install), `Garmin/SID`, `Garmin/GPS` and `.sid` files.

`updates` keeps the results that succeeded when another check fails:

- In `-json` mode, the `software` and `apps` fields remain, and failures add an
  `errors` object with `software` and/or `apps` messages. Errors for a single
  app stay on that app's row. Successful output has no `errors`.
- A failed check exits with status 1 in text and JSON modes; an interrupted
  check exits with 130.

## Health and activities

```text
activities [-n N] [-wait]       List activities; N defaults to 30; -wait finishes decoding.
activity FILE                   Show an activity's laps and sampled GPS track.
activity -export gpx|tcx|csv [-o OUT] FILE
                                Write every record of an activity as GPX 1.1, TCX or CSV,
                                to OUT or standard output. GPX needs GPS positions.
health [-days N]                Read daily health from Garmin Connect; N defaults to 14.
health day YYYY-MM-DD           Read one day: heart rate, stress, body battery, sleep, SpO2 and more.
health history [DAYS]           Read daily history; the default is 90 days.
health extras                   Read fitness metrics, records, badges and weight.
health weight KG                Log a weigh-in in Garmin Connect.
health weigh-ins DAY            List a day's weight entries with their ids.
health rm-weight DAY ID         Delete a weight entry.
health water ML [DAY]           Add water to a day's intake; a negative ML takes it away.
health goals [STATUS]           List Connect goals: active (default), future or past.
health challenges               List badge, ad hoc and virtual challenges.
health activities [-n N] [-start N] [-from DAY] [-to DAY] [-type KEY] [-search WORDS]
                                List activities stored in Garmin Connect, newest first.
health activity ID              Show a Connect activity with effort, laps, zones and sets.
health edit [-name TEXT] [-description TEXT] [-type KEY] [-rpe 1-10] [-feel FEEL] ID
                                Change the given fields of a Connect activity.
health sets ID SETS.json        Replace the strength sets of a Connect activity.
health rm-activity ID           Delete an activity from Garmin Connect.
health import FILE              Import a FIT, GPX or TCX file into Garmin Connect.
health gear                     List gear with distance and activity totals.
health gear-link [-unlink] GEAR ACTIVITY
                                Add gear to an activity, or remove it.
analyze history [-from DAY] [-to DAY] [-sport S] [-n N] [-connect]
                                List every activity garminctl has seen, newest first.
analyze compare FILE1 FILE2...  Compare 2 to 5 activities; connect:ID names a Connect one.
analyze similar [-n N] [-connect] FILE
                                List activities like FILE, scored 0 to 1.
analyze volume [-period week|month|range] [-from DAY] [-to DAY] [-count N] [-connect]
                                Sum training per ISO week, month or range, per sport.
analyze load [-days N] [-rest BPM] [-max BPM] [-threshold BPM] [-connect]
                                Show fitness, fatigue and form per day from hrTSS.
analyze effort FILE             Show cardiac drift and climbs of a watch activity.
analyze strength [-exercise NAME] [-connect]
                                Show sets, one-rep max and next weight per exercise.
```

The `analyze` commands work on the activity history: the watch's files and the
summaries garminctl keeps of every file it has read. `-connect` adds the
activities in Garmin Connect and needs sign-in; so does `analyze load` unless
`-rest` gives the resting heart rate. Without the watch they use the kept
summaries and, when you are signed in, Garmin Connect; the line `based on` says
so. Only `analyze effort` needs the watch. [MCP](mcp.md#training-analysis)
describes the load model and the strength suggestion.

Activities are decoded from the watch's files and cached; they need no
sign-in. The `health` commands use Garmin Connect: they need
[sign-in](#garmin-connect), but no watch.

Details of the `health` ranges:

- `health -days N` uses the history data when N is more than 14, as the web
  UI does. History covers up to 366 days; a larger request uses that limit.
- A field is left out when Garmin Connect has no value for it. In the history data zero
  steps, stress, resting heart rate or sleep count as no value too. Text output prints
  `-` for a missing value.
- History rows have no calories, minimum and maximum heart rate, floors, intensity
  minutes and active time, because Garmin's history data does not provide them.
- When a request fails, its fields are missing in the days it was for, and `error` names
  it there. Such days are not cached, so a later call fetches them again.
- A day is cached once a later day has data: the watch has then synced all of it.

## Workouts

```text
workouts                        List Garmin Connect workouts.
workouts create [-send] [-local] FILE.json
workouts send ID                Queue a Connect workout and fetch it to the watch.
workouts rm ID                  Delete a workout from Garmin Connect.
workouts exercises [-catalog yoga|pilates|mobility|strength] [-muscle MUSCLE] [WORDS]
                                Find exercise ids for workout steps.
```

| Command | Result |
| --- | --- |
| `workouts create FILE.json` | Saves the workout in Garmin Connect. |
| `workouts create -send FILE.json` | Saves it in Connect and fetches the queued workout to the watch. Without a watch nothing is saved. |
| `workouts create -local FILE.json` | Writes the workout to `GARMIN/NewFiles` without Connect. |

Connect workouts need [sign-in](#garmin-connect). `workouts create` also prints
the exercises the workout's steps name.

Only `-send`, `-local` and `workouts send` need the watch. `workouts rm` does
not remove a copy already on it.

`workouts exercises` needs neither the watch nor Connect. It lists the
exercises whose id or title holds every word, with the Garmin Connect lists
that hold each one and the primary muscles Connect gives for it. `-muscle`
keeps the exercises with that primary muscle, such as `glutes` or
`"lower back"`. A word of one or two characters must be a whole word. The
list has the exercises the FIT format can encode; a few Garmin Connect
exercises, such as the plain deadlift and bench press, are not among them.

### Workout specification

A workout is a JSON file with a name, a sport and steps. A field that is not in the
table below is refused.

```json
{"name":"Intervals","sport":"running","steps":[
  {"type":"warmup","duration":"10:00"},
  {"repeat":4,"steps":[{"type":"interval","distance":"400m","target":"pace 4:30-4:45"},
                       {"type":"recovery","duration":"1:30"}]},
  {"type":"cooldown","duration":"5:00"}]}
```

| Part | Values |
| --- | --- |
| `sport` | `running`, `cycling`, `swimming`, `walking`, `hiking`, `strength`, `cardio`, `hiit`, `yoga`, `pilates`, `mobility`, `other`. A watch loads a workout only when it has an activity for the sport; one without a mobility activity discards a `mobility` workout. Garmin Connect has no `walking` or `hiking` workouts; create those with `-local`. |
| Step `type` | `warmup`, `cooldown`, `interval`, `recovery`, `rest`, `main`, `other` |
| How a step ends | `duration` (`10:00`, `90s`, `1h30`), `distance` (`400m`, `2km`, `1mi`), `calories`, `reps`, or `lap: true`; a rest in a swim also `sendOff`. A step that names no end waits for the lap button. |
| `target` | `hr 140-160`, `hr zone 3`, `pace 4:30-4:45` (min/km; min/100m in a `swimming` workout, or add `/100m` or `/km`), `speed 10-12` (km/h), `cadence 170-180`, `power 200-250` |
| `poolLength` | `swimming` only: `25m`, `50m`, `25yd`, from 10 to 150. The workout becomes a pool swim. |
| `stroke` | `swimming` only: `any`, `freestyle`, `backstroke`, `breaststroke`, `butterfly`, `drill`, `mixed`, `medley`, `medley by round`, `reverse medley by round`. The watch does not get the stroke of a step with a heart rate target. |
| `drill` | `swimming` only: `kick`, `pull` or `drill`. The step may name its stroke too. |
| `equipment` | `swimming` only: `fins`, `kickboard`, `paddles`, `pull buoy` or `snorkel`. |
| `sendOff` | `rest` step of a swim: the rest ends this long after the step before it began, such as `2:00` for 100 m swims that start every two minutes. Written to the watch with `-local`, a swim with any of these four needs `poolLength`. |
| Repeats | `{"repeat": N, "steps": [...]}` and nothing else; groups nest up to three deep. |
| `weightKg` | The weight of a set, up to 650 kg. |
| Step `name` | A note for the step, at most 254 bytes; the watch shows it with the step and with the next-step preview. |
| `exercise` | A `CATEGORY/NAME` id from `workouts exercises`, such as `POSE/DOWNWARD_FACING_DOG`; case, spaces and hyphens do not matter. The watch titles the step with the exercise and, on a model with muscle maps, shows the muscles it works. Only `strength`, `cardio`, `hiit`, `yoga`, `pilates` and `mobility` workouts take exercises, `reps` and `weightKg`; a repeat group takes none of them. |

## Music

```text
music [ls]                      List tracks, playlists and streaming-app cache sizes.
music add [-folder Music] FILE...
music rm PATH...                Delete tracks.
music playlist NAME TRACK...    Write a playlist.
```

- Formats: mp3, m4a, aac, adts, wav and flac.
- `-folder` is `Music` by default; `Podcasts` and `Audiobooks` are accepted.
- `music add` refuses a file whose target is already on the watch. Remove it
  first to replace it.
- Track paths use the file's ID3 tags when it has them. Playlists are `.m3u`
  files.
- For streaming apps, garminctl shows cache sizes only.

## GPX, courses and saved locations

```text
gpx [ls]                        GPX files waiting for the watch, courses and saved locations.
gpx send FILE                   Copy a GPX file to the watch.
gpx course FILE                 Turn a GPX track or route into a course file on the watch.
gpx places FILE                 Turn a GPX file's waypoints into a saved-locations file on the watch.
gpx rm PATH SIZE                Delete a file gpx ls listed.
```

- `gpx send` writes into the folder the watch declares for GPX input
  (`GPSData` in `GarminDevice.xml`) and refuses a watch that declares none.
  The file is written unchanged after these checks: at most 25 MiB, no
  `DOCTYPE`, coordinates in range, at least 2 points in every track and route.
- A watch can declare GPX input and still ignore the file. `gpx ls` shows it
  as waiting after the unplug; `gpx rm` deletes it. `gpx course` is the other
  way: it writes a FIT course file into the folder the watch declares for
  courses (`FIT_TYPE_6`), creating the folder when it is missing. After the
  unplug the course should be in the watch's course list; a watch may ignore
  the file, and `gpx rm` deletes it then.
- A watch that declares no folder for courses, such as one without course
  navigation, takes none: `gpx ls` shows a ⚠ line and `gpx course` refuses.
- `gpx course` takes a file with exactly one track, or one route when it has
  no track. Named route points and waypoints within 50 m of the path become
  course points, and the road a route follows between its points is kept when
  the file holds it; the output names the waypoints it left out. The course has no
  sport, and its times run at an even 3 m/s.
- `gpx places` turns the waypoints into a saved-locations file with their
  names, positions and elevations, in the folder the watch declares for them
  (`FIT_TYPE_8`). The file asks the watch to keep the locations it has. Names
  are cut to 15 bytes, which is 7 Cyrillic letters; the output lists the names
  it cut. Copy the watch's own file first (`gpx ls` shows its path), because a
  watch may treat the file differently.
- The name keeps ASCII letters, digits and `._-()`, other characters become
  `_`, and it is at most 64 characters. An existing file is never replaced;
  the next free name gets `_2`, `_3` and so on.
- `gpx rm` deletes only a file `gpx ls` lists, and only while its size is still
  SIZE. Deleting the watch's saved-locations file removes every location in
  it; deleting one that is still waiting leaves the saved ones alone.
- Courses are listed from the folders the watch declares for course files
  (`FIT_TYPE_6`), saved locations from `FIT_TYPE_8`. The origin is `connect`,
  `garminctl` (from `gpx places`, while the file waits), `gpx` (made from a GPX
  file by a Garmin program), `watch` or `other`.

## Upkeep

```text
upkeep crashes                  The watch's error log and the files in Garmin/Debug.
upkeep storage                  Space by kind of file, capacity and memory dumps.
upkeep free-space [-dry-run]    Copy old memory dumps to the computer, then delete them.
upkeep satellite [update]       The satellite data file, with the age of a GPE file; update downloads fresh data.
```

- `upkeep crashes` reads `Garmin/Debug/err_log.txt` and `err_log.bak` (up to
  1 MiB each). Entries of the same cause and software version less than a
  minute apart are counted once. Unit IDs, program counters and backtraces are
  left out.
- `upkeep storage` sums the folders `GarminDevice.xml` declares, by kind:
  activities, apps, music, courses, maps, updates and logs. System is the used
  space no kind accounts for, shown when the connection reports capacity.
- `upkeep free-space` keeps the newest memory dump and offers none when the
  watch's file times cannot tell which is newest. Each dump is copied to
  `garminctl/dumps/TIME` in the cache directory and deleted only when the copy
  has the listed size; a dump over 100 MiB stays. `-dry-run` only lists them.
- `upkeep satellite update` refreshes only a file the watch already holds in
  `GARMIN/RemoteSW`, hidden files included: `CPE.BIN`, or `GPE.bin` and
  `GPES.bin`. It refuses `CPE.BIN` when the watch renamed an earlier one to
  `CPE_BAD.bin`. A file with the same bytes is not rewritten.

## Store

```text
store search [-type T] [-sort S] [-page N] WORDS
store list [-type T] [-sort S] [-page N]
store info APP_ID               Show app details and reviews.
```

The store needs neither sign-in nor a watch. With a watch connected the results are
filtered for it and show what is installed; when that fails, a line says why.

| Flag | Values |
| --- | --- |
| `-type` | `watchface`, `watch-app`, `widget`, `datafield`, `audio-content-provider-app`. `store list` defaults to `watchface`. |
| `-sort` | `mostPopular`, `highestRated`, `mostRecent`, `trending`. Without it, the store's own order is used. `store search` ignores it. |
| `-page` | Page number, from `0`. |

## Garmin Connect

```text
cloud login [-email ADDRESS]    Sign in; credentials can also come from environment variables.
cloud mfa CODE                  Finish a sign-in that asked for a verification code.
cloud status | cloud logout     Show the account status, or sign out.
cloud sync [-no-upload] [-no-download]
cloud messages                  Show the files Garmin Connect has queued for the watch.
cloud settings                  Read the watch settings that Connect keeps.
cloud settings set K=V [...]    Change Connect settings and fetch the file Connect generates.
cloud get PATH                  Read from the API with the saved sign-in.
cloud post PATH [BODY]          Send to the API with the saved sign-in.
```

- `cloud sync` runs both directions unless you pass `-no-upload` or
  `-no-download`.
- `status`, `login`, `mfa`, `logout` and the raw requests need no watch. With one,
  `status` also says whether it is registered on the account, otherwise why that is
  unknown.
- Enter the verification code at the `cloud login` prompt, or run
  `cloud mfa CODE` afterwards.

[Garmin Connect and sync](cloud-sync.md) explains sign-in, how long a
verification stays valid, where the sign-in is stored and what sync does.

## Servers

```text
desktop                         Open the installed desktop app; passes on -root and -device.
serve [-addr IP:PORT] [-autosync=false] [-tools LIST] [-read-only]
mcp [-tools LIST] [-read-only]  Run a separate MCP server on stdio.
autostart [on|off|status]       Manage the background server at Windows sign-in; the default is status.
```

`serve` starts the [web UI](web-ui.md), the [HTTP API](http-api.md) and the
[MCP endpoint](mcp.md) `/mcp`, at `127.0.0.1:8787` by default. See
[choose the tools](mcp.md#choose-the-tools) for `-tools` and `-read-only`.

| Flag | Default | Use |
| --- | --- | --- |
| `-addr IP:PORT` | `127.0.0.1:8787` | Listen address. Keep it on loopback: the server has [no login](web-ui.md#security). |
| `-autosync` | `true` | `-autosync=false` turns off USB detection and automatic sync. `-root` turns them off too. |
| `-tools LIST` | every feature | MCP tools of these features only, comma-separated: `activities`, `apps`, `connect`, `health`, `music`, `navigation`, `settings`, `store`, `updates`, `upkeep`, `watch`, `workouts`. Also for `mcp`. |
| `-read-only` | off | Leave out the MCP tools that change the watch or Garmin Connect. The web UI and HTTP API still change them. Also for `mcp`. |

`autostart on` works on Windows and from WSL; see
[automatic USB sync](cloud-sync.md#automatic-usb-sync). The desktop executable
has its own [launch options](desktop.md#launch-options).

## The program

```text
self-update                     Replace this program with the newest release; Linux archive only.
version                         Show the version.
```

See [updating garminctl](updating.md).

Sources: [global flags](../internal/app/cli/cli.go),
[command table](../internal/app/cli/commands.go), each feature's `ui/cli`
package under [`internal/containers`](../internal/containers),
[how a command line is read](../internal/ship/clix/line.go),
[workout schema](../internal/containers/workouts/spec.go).
