# File formats and transport

This reference is for contributors. It describes the codecs and transfer rules
in `internal/ship/fit`, `internal/ship/ciq`, `internal/ship/device`,
`internal/ship/deviceinfo` and the feature containers under
`internal/containers`. Fixture tests cover the included samples; device
contents and firmware behavior can differ.

For the overall design, read [how garminctl works](architecture.md). For when a
change takes effect on the watch, see the
[CLI guide](cli.md#when-changes-take-effect).

## Device paths and transport

Paths are relative to device storage. [`GarminDevice.xml`](../internal/ship/deviceinfo/xml.go)
describes data types, folders and transfer directions; use those capabilities
rather than assuming that every device has the same files.

| Purpose | Path used by the service | Handling |
| --- | --- | --- |
| Capabilities and software inventory | `GARMIN/GarminDevice.xml`, `GARMIN/Device.fit` | Read device metadata and software messages. |
| Device settings | `GARMIN/Settings/Settings.fit` | Read; write changes through `NewFiles`. |
| Pending FIT input | `GARMIN/NewFiles/<uuid>.FIT` | Settings changes, workouts and downloaded FIT messages. |
| Sport profiles | `GARMIN/Sports/*.fit` | FIT files. |
| App settings | `GARMIN/Apps/SETTINGS/<file>.SET` | Read and rewrite the settings dictionary. |
| App registry | `GARMIN/Apps/OUT.BIN`, `GARMIN/Apps/IN.BIN` | Read current entries; stage visibility, order and favourites in `IN.BIN`. |
| App binaries | `GARMIN/APPS/MEDIA/<file>.PRG` | Use hidden-object operations when needed. |
| Activities and local audio | `GARMIN/Activity`, `Music`, `Audiobooks`, `Podcasts` | Activity FIT files and user-managed audio. |

[`watch/pending.go`](../internal/containers/watch/pending.go) describes what waits in
`NewFiles` by the type in `file_id`. A settings-change file is compared with
`Settings.fit` and with what the files listed before it leave; in which order the watch
takes them in is not known. Garmin Connect writes product 65534, and so does garminctl
for settings changes, workouts and saved places. Three things tell garminctl's files
apart:

- a settings change is in its record, which keeps the last 20;
- a workout has no `file_creator` message (49);
- saved places have the name of the GPX file with `.fit`, while a sync names its files
  `<uuid>.FIT`.

A course has manufacturer 255, and a GPX file says nothing, so for these no maker is
named.

The [WPD bridge](../internal/ship/device/wpd/client.go) exchanges JSON lines with a
PowerShell/C# helper on Windows, including Windows PowerShell through WSL.
Binary payloads are base64. A failed reply marks a missing path with `notFound`;
the client never derives absence from the error text. Automatic selection requires manufacturer `Garmin`
or USB vendor `091e` in the device ID; an explicit ID must match exactly.
While another program moves a file to or from the watch, Windows refuses requests
before the watch sees them, and the client repeats them for up to 20 seconds. A helper
that ends before it is ready is started once more. A watch lists a file that it has
thrown away, such as music it cannot play, until it is unplugged; deleting it fails.

The [native Linux transport](../internal/ship/device/mtp/usb_linux.go) uses libusb
with CGO, selects vendor `091e`, and claims an MTP interface. It does not detach
kernel drivers or reset USB. Its protocol tests use a simulated wire and do not
establish physical USB compatibility. [`DirFS`](../internal/ship/device/dirfs.go)
provides offline access through `os.Root`, with case-insensitive path matching
and rejection of paths escaping the root.

Every file of native Linux, and on Windows the hidden files and the storage report, go
through one [PTP package](../internal/ship/device/ptp/ptp.go), to which a transport
supplies only the way to send an operation. The package combines standard
`GetObjectHandles` (`0x1007`) with Garmin `GetObjectIds` (`0x9002`) for listings with
hidden entries; the watch may refuse one of the two. It finds a file by its name
(case-insensitive) in that listing and reads it with `GetObject`; a folder or a missing
name is "not found". It writes with `SendObjectInfo` (`0x100C`) followed by
`SendObject` (`0x100D`), with object and thumbnail formats `0x3000`, then asks the new
object for its size and deletes it when the size is wrong. It does not compare the
downloaded bytes with the uploaded bytes. The other files on Windows go through WPD.

Replacements delete the existing object first; once the delete is sent, the replacement
finishes even if the caller cancels, bounded by a timeout that grows with the file size.
Native MTP applies its timeout to each USB transfer and reads files of at most 512 MiB.

The native transport serializes complete operations, including two-command writes.
The [protocol](../internal/ship/device/mtp/protocol.go) invalidates the session after
transfer or framing failures; a protocol response error alone does not.
Keep command/data framing,
transaction IDs and zero-length packet handling intact.

## FIT codec

[`internal/ship/fit`](../internal/ship/fit/) retains record order, local definitions,
field bytes, developer fields and compressed timestamp headers. Definitions
select their byte order. The profile names documented fields; raw unknown fields
remain available without adding a profile entry. A float that is infinite or not a
number decodes to no value, because JSON has no form for it; its bytes stay.

`Decode` accepts 12- or 14-byte headers. It checks nonzero header CRCs in
14-byte headers and file CRCs when present, returning decoded data alongside
CRC errors. `Encode` writes a 14-byte header and recalculates both CRCs, so it
normalizes those details. [Round-trip tests](../internal/ship/fit/fit_test.go) require
byte-identical output for the included fixtures.

`Builder` uses local slot 0 and emits a definition whenever the message number
or field layout changes. Absent values use FIT invalid values. Field edits keep
the existing width; scalar writes affect the first array element. Names and values of
undocumented settings live in [device_settings.json](../internal/containers/settings/knowledge/device_settings.json).
Explicit integer edits reject values outside the base type's signed/unsigned
range while allowing its FIT invalid pattern. Failed edits leave `Raw` unchanged,
including a failure late in an array; a shorter array edit retains the tail.
These mutation checks do not reinterpret untouched unknown field bytes.

## Activity profiles

`GARMIN/Sports` holds one FIT file of type 3 per activity. Its undocumented
message 14 is a data screen; the watch keeps empty slots for screens that do not
exist.

| Field | Meaning |
| --- | --- |
| 1 | 1 when the screen is on. |
| 3 | Number of fields shown. Entries of field 7 past it are left over from another layout. |
| 7 | Data fields as `uint16` numbers. |
| 8 | Layout. |
| 9 | Position; missing on some watches, which keep the order of the file. |
| 10 | Kind: up to 20 a page whose fields the user picks, above that a built-in page such as 25, the map. Missing in an empty slot. |
| 12 | 1 when the screen is hidden. |
| 254 | Slot number. |

The names of fields and kinds are in
[device_settings.json](../internal/containers/settings/knowledge/device_settings.json)
under `14.7` and `14.10`. garminctl reads these files and does not write them.

## Settings-change files

[`ApplyAction`](../internal/containers/settings/actions.go) writes
`GARMIN/NewFiles/<uuid>.FIT` without rewriting `Settings.fit`. End the USB
session and check the setting on the watch; a directory dump only records the
pending file.

`buildChangeFile` uses big-endian FIT profile 21.217 and writes:

- `file_id` (message 0): type 41, manufacturer 1, product 65534, creation
  timestamp, device serial number and file number 1.
- `file_creator` (message 49): hardware version 0 and the device software version.
- One message 217 for each resolved change, using the fields below.

| Field | Type | Meaning |
| --- | --- | --- |
| 0 | `uint16` | Target message number. |
| 1 | `uint16` | Message index, included with indexed changes. |
| 2 | `uint8` | Target field number. |
| 3 | `uint8` | Array element index, included with indexed changes. |
| 4 | `uint32` | Unscaled value; negative integers use two's complement. |
| 11 | `uint32` | Only from Garmin Connect, in place of the index of an alarm: the time the alarm was created, which the watch keeps in field 222.5. |
| 253 | `uint32` | FIT timestamp. |

Garmin Connect also writes the fields 6, 8 and 9. Their meaning is not known, and
garminctl does not read them.

Resolution applies profile scaling. It finds an undocumented message or field by the
name in `device_settings.json` or by its number; its value is one of the meanings
listed there, a number or `true`/`false`. Data screens (message 14) are refused,
because they belong to an activity profile. String values cannot use this change format;
integers must fit the signed-32-bit through unsigned-32-bit range and the
target field's base type, taken from `Settings.fit` when the field is there and
from the profile otherwise.
Message/array indices must fit their unsigned 16-/8-bit slots. Nonfinite numbers
and fractional raw integers are rejected; scaled integer fields round half away
from zero before the range checks.
Both settings and workout builders propagate FIT construction errors before
staging a file. Their `file_id` serial field deliberately stores the low 32 bits
of the device's uint64 UnitID, preserving the existing protocol representation.

## Connect IQ settings

[`internal/ship/ciq`](../internal/ship/ciq/ciq.go) implements big-endian serialization:

1. Optional string block: `0xABCDABCD`, `uint32` byte length, then strings
   with a `uint16` length counting UTF-8 bytes and the NUL terminator.
2. Data block: `0xDA7ADA7A`, `uint32` byte length, then one typed value.

| Type code | Value | Payload |
| --- | --- | --- |
| `0x00` | Null | None. |
| `0x01`, `0x02` | Integer, float | `int32`, `float32`. |
| `0x03` | String | `uint32` offset into the string block. |
| `0x05` | Array | `uint32` count, then values. |
| `0x09` | Boolean | One byte. |
| `0x0B` | Dictionary | `uint32` count, then key/value pairs. |
| `0x0E`, `0x0F` | Long, double | `int64`, `float64`. |

Dictionaries preserve insertion order; encoding interns strings in order of
first appearance. The [fixture tests](../internal/ship/ciq/ciq_test.go) require
byte-identical round trips. Converting a dictionary to a JSON object loses order, and
a float or double that is infinite or not a number becomes `null`; the file keeps it.

[`ApplySettingsAction`](../internal/containers/apps/settings.go) edits existing
keys, preserves stored value types, saves a private copy of the `.SET` file,
rewrites it and reads it back. A failed copy prevents the device write. When a
[settings schema](../internal/containers/apps/schema.go) is available, it resolves
option labels and checks read-only fields, numeric bounds and text length.
Without a schema, it coerces values to the existing types.

[`internal/ship/ciqstore`](../internal/ship/ciqstore/ciqstore.go) fetches the settings page
at `apps.garmin.com/en-US/appSettings2/<app>/versions/<version>/devices/<part>/edit?singlePage=true`.
It parses labels, dropdown values and input constraints. Schema lookup asks for the
form of the installed version and, when the store has none, for the one of the latest
version. A form that was read once stays in the cache folder. A missing schema does not
imply a missing `.SET` file.

## App registry and binaries

[`parseAppsConfig`](../internal/containers/apps/registry.go) reads protobuf nesting
`root.3 -> config.2 -> repeated list.3`. Each app contains:

| Field | Encoding | Meaning |
| --- | --- | --- |
| 1 | Bytes | 16-byte app ID. |
| 2 | Varint | Registry type: 1 app, 2 glance, 3 watchface, 4 datafield, 5 widget, 6 audio, 7 music, 8 activity. |
| 3 | String | Name. |
| 4 | Varint | Hidden flag; nonzero means hidden. |
| 5 | Varint | Internal version. |
| 6 | String | File name for a Connect IQ app. |
| 7 | Varint | Size. |
| 8 | Varint | Native app ID. |
| 9 | Varint | Favourite flag; a watch set it to 1 for a favourite asked for in the request layout. |

The list message also carries varint fields 1 and 2 before the entries;
garminctl keeps them unchanged.

[`VisibilityAction`](../internal/containers/apps/registry_write.go) uses pending
`IN.BIN` as its base when present, otherwise `OUT.BIN`; a read error other than
absence stops it. It changes exactly one entry: a name, file name or ID may be
prefixed with the entry's kind (`glance:<id>`), since the entries of one app
share name and IDs, and a ref matching several entries is refused. It then:

1. refuses to write if re-encoding the unchanged registry would alter any
   byte;
2. changes field 4 of the matched entry;
3. writes and reads back a private backup of `OUT.BIN` and the pending
   `IN.BIN`; a failed backup prevents the device write;
4. writes `IN.BIN`.

Finish the USB session before checking visibility on the watch.

[`ArrangeAction`](../internal/containers/apps/registry_arrange.go) writes an
order and favourite marks to `IN.BIN` in one of two layouts. A watch may
follow either; both are kept:

- `registry`, the default: the pending `IN.BIN`, or else `OUT.BIN`, with the
  entries of one kind written into their slots in the new order and field 9
  changed in the entries named; every other byte is kept. Order, visibility
  and favourites therefore add up in one file. A watch applied the order to
  the activity and glance lists; whether it takes field 9 from this layout is
  not confirmed.
- `request`: `root.3 -> 5 -> repeated 1`, each entry `{1 id, 2 type,
  3 disabled, 4 favourite}`, listing every entry with the kind's in the new
  order. `disabled` is the entry's hidden flag; `favourite` is written only
  for the entries named. A watch kept the order and set field 9 of the named
  entry in `OUT.BIN` to 1; it shows no favourite mark in its lists.

It makes the same backup as `VisibilityAction`. The request layout refuses a pending
`IN.BIN`, and both actions refuse a pending request-layout one. `RestoreRegistryAction`
copies the same files and replaces whatever waits. `PendingRegistryAction` compares
either layout with `OUT.BIN` and lists the changed flags and the kinds whose order
changes.

[`InstallPRGAction`](../internal/containers/apps/binary.go) writes a randomly named
`.PRG` through `WriteAppFile`. A binary built with the Connect IQ SDK starts with
`D0 00 D0 00`; one that the store delivered is encrypted and starts with any bytes.
So the action refuses only a file that is recognisably of another kind, such as an
archive or text, and does not parse a PRG. Read back, a file in the app folder has its
size and other bytes than were written, so an installed binary cannot be compared.
A visible app folder uses ordinary writes; otherwise the service requires
`device.HiddenFS`. Installation does not add an `IN.BIN` entry.

## Workout FIT

[`WorkoutSpec.FIT`](../internal/containers/workouts/fit_write.go) writes type-5 FIT with
`workout` (26) and `workout_step` (27) messages, with `memo_glob` (145) for
step names and `exercise_title` (264) for exercises. The encoding uses:

- Sport: the gym sports use the `sport`/`sub_sport` pairs Garmin Connect
  writes: strength `training`/`strength_training`, cardio
  `training`/`cardio_training`, yoga `training`/`yoga`, Pilates
  `fitness_equipment`/`pilates`, HIIT `hiit`/`generic`, mobility
  `mobility`/`generic`.
- Step name: stored as the step's `notes` (8), followed by a `memo_glob` (145)
  message with the same text addressed to that field, as Garmin Connect
  writes it; the watch shows notes with the step and the next-step preview.
  Both fields are sized to the step's own text, which validation limits to
  254 bytes without control characters. `wkt_step_name` (0) keeps the first
  15 bytes. A step without a name has neither `notes` nor `memo_glob`.
- Exercise: a step that names an exercise carries `exercise_category` (10) and
  `exercise_name` (11), and the file ends with one `exercise_title` per
  distinct exercise, with its English title. The watch titles the step with
  the exercise and, on a model with muscle maps, shows the muscles it works.
  Workouts without exercises do not carry these fields.
- Duration: time 0 in milliseconds, distance 1 in centimetres, calories 4,
  open 5, repeat 6, reps 29 with the count as `duration_value`. A repeat
  stores the first step index as `duration_value` and the repetition count as
  `target_value`. Repeat groups nest up to three deep; an inner group's
  marker comes before its parent's, each pointing at the first step of its
  own body.
- Weight: a step with a weight carries `exercise_weight` (12, kilograms × 100
  in a uint16, so at most 650 kg) and `weight_display_unit` (13, kilogram 1).
  Workouts without weights do not carry these fields. Reps and weights are
  accepted only in the gym sports.
- Target: speed 0 in millimetres/second, heart rate 1, open 2, cadence 3,
  power 4. Heart-rate zones use `target_value`; custom ranges use 0 there,
  with heart rate encoded as bpm + 100 and power as watts + 1000.
- Intensity: main 0, rest 1, warmup 2, cooldown 3, recovery 4, interval 5,
  other 6.
- Pool swim: a swimming workout with a pool length has `sub_sport`
  lap swimming (17), `pool_length` (14, metres × 100) and
  `pool_length_unit` (15, metric 0 or statute 1). A 25 yd pool is stored
  as 22.86 m. A swim pace is given per 100 m and stored as speed, rounded
  to the nearest mm/s like every speed target. As in Garmin Connect's files,
  the workout carries `capabilities` (5) TCX, and each step carries
  `secondary_target_type` (19) and `secondary_target_value` (20): a step
  without another target gets the swim stroke target (11), whose value is the
  FIT `swim_stroke`. A pace step has the stroke in `target_value`, beside its
  speeds; a step with a heart rate target does not say its stroke. The value is
  255 for any stroke and 0 when the step names none. The secondary target is the
  stroke target with the value 0, a rest step stays open in both. `equipment` is
  field 9. Field 30, which the FIT profile lacks, is the drill: kick 0, pull 1,
  drill 2. A send-off is a rest step with `duration_type` 28
  (`repetition_time`) in milliseconds. Interval and `other` steps are written
  as active (0), and a repeat step has no intensity.
- A watch drops a swim workout from `NewFiles` when it has no pool swim
  workouts; one did so with Garmin Connect's own file.

The exercises a step may name, with their titles and muscles, are
[`knowledge/exercises.json`](../internal/containers/workouts/knowledge/exercises.json):
Garmin Connect's strength, yoga, Pilates and mobility lists, limited to the
exercises the FIT profile can encode. `go run ./tools/exercisecatalog`
refreshes it from Connect.

Garmin Connect's workout JSON uses the same steps: reps are end condition 10
(`reps`) and a weight is `weightValue` in grams with `weightUnit` kilogram
(unit 8). A pool swim has `poolLength` in the pool's unit with
`poolLengthUnit` meter (unit 1) or yard (unit 230). Its steps have
`strokeType`, `drillType` and `equipmentType`, whose numbers differ from FIT's;
a send-off is end condition 9 (`fixed.repetition`) in seconds. Garmin Connect
lists all of them at `/workout-service/workout/types`. Connect's own editor
keeps a swim pace as the secondary target; garminctl reads it from there and
writes it as the first one. Connect has no workout sport type for walking or hiking; those
workouts can only be written to the watch as FIT.

Workout validation checks duration, distance and target units before converting
them to unsigned FIT slots; existing fractional-unit truncation is retained.
It also checks repeat counts, flattened step counts and the Connect duration
estimate. Duration text must match complete decimal/unit groups or colon
components, so unmatched signs/text cannot be silently discarded. Invalid input
returns an error before a workout is staged or sent to Connect.

## Activity export

[`export.go`](../internal/containers/activities/export.go) reads every record of
an activity file and writes one of three formats. Times are UTC; fractional
seconds appear only when a record has them.

| Format | Contents |
| --- | --- |
| GPX 1.1 | One track, one segment. Only records with a position become points, with elevation and time. An activity without positions is refused. |
| TCX v2 | One activity with its laps. A record belongs to the lap that started last at or before it; the first lap also takes earlier records. An activity without lap messages becomes one lap from its summary. Sport is `Running`, `Biking` or `Other`. Trackpoints carry position, altitude, distance, heart rate and cadence when present. |
| CSV | One row per record: `time,elapsed_s,lat,lon,altitude_m,distance_m,speed_ms,heart_rate,cadence`. Missing positions, heart rate and cadence are empty. |

## GPX, courses and saved locations

[`navigation`](../internal/containers/navigation/actions.go) finds its folders
in `GarminDevice.xml`: GPX input from the `GPSData` data type with extension
`GPX` and direction `InputToUnit` or `InputOutput`, courses from `FIT_TYPE_6`
and saved locations from `FIT_TYPE_8`, in either direction. A FIT file in
those folders counts only when its `file_id` type is 6 (course) or 8
(locations); input folders also hold settings and Connect files. A GPX file is
written unchanged. The watch reads the folder when unplugged but can ignore
the file and leave it there.

[`course.go`](../internal/containers/navigation/course.go) writes a course as
Garmin's FIT documentation orders it: `file_id` (type 6, manufacturer 255,
"development", a serial number from the GPX file), `course` with the name, one `lap`, a timer start `event`,
`record` messages, `course_point` messages and a timer stop. A record carries
the position in semicircles, the distance from the start in centimetres, the
altitude when the GPX has one, and a timestamp. Timestamps only matter
relative to the start, so they run at an even 3 m/s from the time of writing.

Course files carry the name in message 31 field 5. Saved-locations files hold
one message 29 per location: field 0 is the name, fields 1 and 2 the position
in semicircles, field 4 the elevation as in a record and field 254 the number.
In a file sent to the watch, field 0 of message 189 says what happens to the
locations it has: 0 keeps them, 1 replaces them, 2 deletes them.
[`places.go`](../internal/containers/navigation/places.go) always writes 0.

The origin comes from `file_id`: manufacturer 1 with product 65534 is Garmin
Connect, product 20119 a file made from GPX, any other Garmin product the watch
itself. garminctl's own saved places have product 65534 too; while they wait,
their name tells them apart, because the sync names its files by UUID.

## Watch upkeep

[`upkeep`](../internal/containers/upkeep) reads and frees watch files:

| Area | Format and rules |
| --- | --- |
| Error log | `Garmin/Debug/err_log.txt` and `err_log.bak`: a JSON list of objects. garminctl reads `error_cause`, `system_version` (string or number) and `ms_since_epoch` (milliseconds since 1970; smaller than 10^12 means no wall-clock time). `proprietary_info` holds the unit ID and backtrace and is not read. |
| Memory dumps | `ram.zip`, `ram_bak<N>.zip` and `ramdump*.zip` under `Garmin/Debug/dump`, and `ramdump*.log` in `Garmin/Debug`. Their order comes from the listing's modification time; a missing, duplicate or implausible time (before 2015 or a day ahead) makes the order unknown. |
| Storage by kind | Data type names in `GarminDevice.xml`: diagnostic types (`ErrorShutdownReports`, `ULFLogs`, `ULFConfig`, `BLELogs`, `KPI`, `RAMDump`, `IQErrorReports`, `FIT_TYPE_52`) are logs, `ephemeris*` and `update*` updates, `IQ*` apps, `MEDIA_*` music, `FIT_TYPE_4` activities, `FIT_TYPE_6` and `FIT_TYPE_8` courses, `map*` maps. `Garmin` itself and `NewFiles` folders are not counted; each file counts once. |
| `CPE.BIN` | Satellite predictions from `https://api.gcs.garmin.com/ephemeris/cpe/sony?coverage=WEEKS_1`: whole 2048-byte blocks, 27 to 36 of them, starting `2a 12 a0 02`, bytes 4 to 7 the data length (little-endian). The watch renames a file it refuses to `CPE_BAD.bin`. |
| `GPE.bin`, `GPES.bin` | Gzip as served by `.../ephemeris/cpe/rxnetworks/bytes?coverage=DAYS_7` (unpacked 64 KiB to 1 MiB) and `HOURS_12` (4 to 64 KiB). The unpacked data starts `01 00`, bytes 2 to 5 are the creation time (seconds since 1970, big-endian) and bytes 6 to 15 are `12 00 00 00 00 00 00 00 80 00`. The watch may hold the file unpacked. Every file of that name is removed before the new one is written. |

Satellite requests send `Accept: application/octet-stream` and no account; the
response must be `application/octet-stream`. Downloads and the server's limits
are kept in `garminctl/satellite` in the cache directory: a copy is reused
while its `Cache-Control` max-age lasts, and after HTTP 429 nothing is sent
until `Retry-After` (one hour when absent) has passed. Files in
`GARMIN/RemoteSW` are often hidden from the ordinary listing, so they are
listed, read and written through the hidden-file operations; a copied
`GARMIN` folder uses ordinary file access.

Connect queues `check_back` files for its TrueUp alignment of several devices:
FIT type 39 with message 197. garminctl acknowledges them without writing them
to the watch.

## Network transfers and local state

The implementation makes these network requests:

| Area | Implementation and behavior |
| --- | --- |
| Authentication | [`internal/ship/gc`](../internal/ship/gc/client.go) uses mobile SSO with MFA, OAuth1 preauthorization and OAuth2 bearer exchange. Token responses supply expiry times. |
| Software updates | [`updates/tasks.go`](../internal/containers/updates/tasks.go) POSTs `{"GarminDeviceXml": "..."}` to `https://omt.garmin.com/api/device-software/v1/updates`. Downloads check supplied size and MD5 before writing the manifest's installation path. |
| Satellite data | [`upkeep/satellite.go`](../internal/containers/upkeep/satellite.go) GETs `https://api.gcs.garmin.com/ephemeris/cpe/...` with a client that carries no account. |
| Store | [`ciqstore/store.go`](../internal/ship/ciqstore/store.go) requests public app metadata, search, device types and reviews under `apps.garmin.com/api/appsLibraryExternalServices/api/asw`. `startPageIndex` is a record offset. Store type IDs differ from registry type IDs. |
| Cloud sync | [`settings.go`](../internal/containers/connect/settings.go) reads and updates device settings, [`messages.go`](../internal/containers/connect/messages.go) downloads device messages, and [`upload.go`](../internal/containers/connect/upload.go) uploads supported data types using `uploadTargets`. |
| Health and workouts | [`daily.go`](../internal/containers/health/daily.go), [`history.go`](../internal/containers/health/history.go), [`workouts/actions.go`](../internal/containers/workouts/actions.go), [`calendar.go`](../internal/containers/workouts/calendar.go) and [`plans.go`](../internal/containers/workouts/plans.go) define the Connect endpoints and payloads. The calendar month path counts months from 0. Starting a training plan is a GET that changes the calendar; garminctl sends it once and never retries it. |
| Connect data | [`connect_activities.go`](../internal/containers/activities/connect_activities.go), [`gear.go`](../internal/containers/activities/gear.go) and [`connect_wellness.go`](../internal/containers/health/connect_wellness.go) read and edit Connect activities, gear, wellness, goals and challenges. An activity edit sends only the changed fields; perceived effort is stored as 10 to 100 and feel as 0, 25, 50, 75 or 100. Strength set weights are grams, with -1 for none. Goals need `Sec-Fetch-Site: same-origin`; imports post to `/upload-service/upload/{fit,gpx,tcx}` with `NK: NT`, and 409 means a duplicate. Hydration and gear requests carry the account's profile id, which is never shown. Weather location and account fields are dropped. |
| Rate limits | [`gc.Client.Do`](../internal/ship/gc/request.go) retries HTTP 429 up to twice, waiting for `Retry-After` (seconds or a date) or 2 s, then 4 s, and at most one minute. An imported activity, a hydration log and the start of a training plan are sent once. |
| Audio providers | [`music/tasks.go`](../internal/containers/music/tasks.go) reports provider names and cache sizes from device XML separately from local audio files. |

Cloud downloads route `FIT` to `NewFiles`, `BRAIN`/`PRG` to the app folder,
and other types to an input-capable XML path. Messages are acknowledged only
after a successful write; unknown destinations remain queued. Uploads retain
device files and record accepted or duplicate files in a per-device ledger.
App update checks compare store metadata; the store browser does not queue
app installations.

[`paths.Cache`](../internal/ship/paths/paths.go) uses the OS cache directory, falling
back to the temporary directory, under `garminctl/`. It holds settings schemas,
registry backups and per-device caches. The default Connect token store uses
`os.UserConfigDir()/garminctl/garmin-connect.json`. An unavailable config
directory is reported as a store error; it does not fall back to the working
directory.
