# Agent notes

See CLAUDE.md for the working rules and `docs/architecture.md` for the design
and its reasons.

`internal` has three directories: `app` wires the process and the commands,
`containers/<feature>` holds one feature each with its `ui/` adapters, and
`ship/<package>` holds shared infrastructure, transport helpers and the `web`,
`mcpserver` and `desktop` shells. Some ship code has one consumer on purpose
(`notify`, `devicehost`): it holds host processes that features must not import. `tests/architecture` enforces the rules in `docs/architecture.md`.

Module map:

- `cmd/garminctl`: `main.go` holds the build version (`-X main.version`) and the
  key that proves a release (`-X main.updatePublicKey`, from
  `build/update-public-key.b64`: the public RSA-3072 key of the Windows
  certificate, base64 SPKI DER). Only `.goreleaser.yml` sets the key: without it, as
  in the DEB/RPM and in every Make build, `self-update` refuses. It
  calls `cli.Run` in `internal/app/cli`, which parses the global flags (output goes
  to the `cli` writers so tests can run commands over a dump) and hands the rest to
  `clix.Dispatch`. `commands.go` joins the tables of the features' `ui/cli`
  packages with the program's own commands (`serve.go`, `autostart.go`,
  `desktop.go`); help and dispatch come from that one list. A feature is built
  from the graph when one of its commands runs. A command reads its line first
  and then borrows the watch from the Manager itself: `Use` for one bounded
  operation, `Job` for one lease per file.
- `cmd/garmin-desktop`, `internal/ship/desktop`: pinned Wails v3 native window (build tag
  `desktop`), owned/reused loopback backend, private-origin proxy, native Save
  dialog and lifecycle/edit protection. A failed page navigation disarms the edit
  guard. A private windowHost isolates bridge calls;
  native initialization precedes backend startup and shutdown joins owned work.
  The outer Assets middleware validates private origins before Wails dispatch;
  `/wails/runtime` accepts POST, while runtime modules remain available over GET.
  Native HTML receives a fresh proxy nonce through httpx's rendering contract;
  web marks only its embedded template and desktop appends its own bridge node.
  Strict CSP blocks untrusted inline handlers and parser-inserted srcdoc scripts.
  The proxy preserves native body streams with no advertised length before
  forwarding them to the backend's bounded request readers.
  Linux uses the gtk3 compatibility tag with WebKitGTK 4.1; native package/UI
  acceptance is tracked separately from headless tests. `internal/ship/devicehost` selects DirFS,
  WPD on Windows/WSL, or native Linux MTP.
- `internal/containers/application` is `garminctl self-update` for the Linux
  archive: `UpdateAction` asks GitHub for the newest release, reads its archive and
  `.sig` into memory, verifies the signature and takes the program from the folder
  named like the archive; `replaceProgram` puts it in the place of the running
  file and keeps the old one as `.previous`. CLI adapter only. The desktop window
  and the browser show versions and the link to Releases.
- `internal/ship/device/mtp`: native libusb transport on Linux with CGO; serial MTP
  transactions and filesystem operations, including Garmin's `0x9002` hidden
  listing. Non-CGO CLI builds retain WPD/DirFS support. Linux packages include
  the libusb-enabled CLI; the portable WSL CLI stays free of shared-library
  dependencies. Hardware verification of the native Linux path is pending.
- `internal/ship/device`: `Device` interface (List/Stat/Read/Write/Delete/Mkdir).
  `Read` hands its buffer to the caller. `ErrNotFound` means absence only:
  `DirFS` returns other lookup failures as they are, and the WPD client takes
  absence from the bridge's `notFound` flag, never from error text.
  `DirFS` serves a directory through an `os.Root`, so watch paths cannot
  escape it. `wpd/wpd.ps1` is the PowerShell+C# bridge, `wpd/client.go` its
  JSON-lines client. Protocol ops: devices, open, list, stat, read, write,
  delete, mkdir, objectid, mtpread, mtpwrite, mtpnodata; payloads are base64.
  A lost watch ends the bridge; the Manager starts the next one. `wpd/raw.go` sends
  PTP operations for the hidden files. `HiddenReader` is a separate optional
  interface beside `HiddenFS`.
- `internal/ship/device/ptp`: files by handle over any transport that can send one
  PTP operation: listing with hidden entries, find, read, write, delete, storage
  info. The only place with PTP numbers and datasets.
- `internal/ship/fit`: `Decode`/`Encode` keep raw records; `Profile.Describe`
  names fields; `Builder` writes new files Garmin-style (local slot 0).
- `internal/ship/deviceinfo`: pure GarminDevice.xml models, parsing and software
  version formatting. watchsession and the connect, health, music and workouts
  containers import it directly.
- `internal/ship/di` wraps samber/do and is its only importer. `New` builds the
  whole graph and reports every fault, `Lazy` builds what `Get` asks for;
  `Provide` registers one instance of a type, `Contribute` a member of a group
  (routes, tools). `Need` works only inside a build function.
- `internal/app/container` lists the providers of all features and binds the
  process owners and cross-feature ports (`ports.go`). Each feature has a
  `provider` package: `Feature` registers actions, routes and tools, `CLI` the
  command, which a server leaves out. Cores and adapters take plain
  dependencies and never see `di`. Register named types only, and never a
  Session, a lease or anything bound to one: register the function that makes
  it. The graph closes nothing. To add a feature, write its `Feature` and `CLI`,
  add one line to `container.go` and its name to `ToolProfiles`. The server
  leaves `application` out.
- `internal/app` assembles runtime/account owners for entry points and supplies
  them to HTTP/MCP shells. `internal/app/process` owns one process's watch
  Manager, sync and activity jobs, Connect message claims and app schema cache;
  shells receive it through their own Runtime interfaces. One MCP registrar
  list serves HTTP and stdio; protocol contracts use the production composition
  with fixture transports.
  `internal/ship/clix` owns the command table (`Command`, `Dispatch`), the
  reading of one line (`Line`: flags anywhere, `-h`, counted arguments), printing
  and errors; the entry point and the feature CLI adapters call it directly.
- `internal/ship/httpx` owns local HTTP guards, request limits, JSON/error output
  and shared status mapping, answers with a lent watch (`WithWatch`) or from the
  account alone (`WithAccount`), mutating admission and the
  route registrar contract; the web shell calls it directly. Wails-specific
  private-origin validation stays in desktop. `tests/contracts` pins the set of
  registered route patterns.
- `internal/ship/mcpx` owns Streamable HTTP tracking/protocol close, generic
  watch lease handlers (`WithWatch`; `WithAccount` for tools that enter the gate
  without a lease: Connect-only ones, and ones whose action or handler borrows the
  watch for a part of the work), tool registration and annotation helpers. `mcpx.Server`
  collects each feature's tools, prompts and resources under a `Policy`
  (`-tools` profiles, `-read-only`; a tool is read-only when its annotation
  says so) before the protocol server exists, and installs the 80 KB result
  guard for read-only tools; `Narrow` gives the hint. Files come in as base64
  through `DecodeFile` (32 MB).
  `internal/ship/mcpserver` supplies protocol instructions and registered-tool
  construction; app binds feature bodies to the shared runtime.
- `internal/ship/hostfile`: `WriteFile` is the way to write a private file of
  garminctl (the account, ledgers, copies, caches): only for its owner, synced, and
  replaced as a whole.
- `internal/ship/watchsession` owns cached/raw filesystem access, optional
  capabilities, watch paths and metadata reads.
  `Session.WriteFile` and `DeleteFile` refuse the files the watch maintains
  (`Protected`: Settings.fit, GarminDevice.xml, Device.fit, Apps/OUT.BIN), and
  `DeleteFile` refuses folders. Every device call goes through `notice`, which
  remembers a lost watch; a new call must do the same. Its Manager
  owns leases/epochs/probe/retirement/close: only the holder of the slot opens and
  closes a transport, anyone may retire the connection. A lease is private to the package:
  everything else borrows the watch through `use.go`, and a lease that ends with
  a lost watch ends the connection. The process runtime builds the one Manager;
  adapters use it directly and construct no second owner.
- `internal/containers/settings` owns settings models, read/apply/schema Actions,
  private resolver/read tasks, FIT patch encoding (`BuildChangeFile`) and
  immutable settings Knowledge (`knowledge/device_settings.json`). Actions use
  watchsession directly and import no transport package. SnapshotStore keeps
  raw settings snapshots and the applied-plan record under `<cache>/settings`;
  Diff keys FIT values by message, index, field and element numbers and borrows the
  watch itself, only when it compares with it; and
  Verify checks recorded plans against Settings.fit after unplug.
  `ui/cli` owns CLI settings flags/output. `ui/http` registers the settings, schema, apply, snapshot, diff and verify routes through the shared
  Manager. `ui/mcp` registers the seven typed settings tools and the
  `change_watch_setting` prompt through mcpx.
  App supplies route/tool registrars to HTTP and stdio shells with the same
  runtime owners.
- `internal/containers/apps` owns App/AppChange, registry (OUT.BIN protobuf)
  parsing/rewriting, verified private registry backups and
  ReadRegistry/Visibility/Pending/Restore/Cancel/Arrange Actions over the
  caller's Session. Arrange and Visibility add up in one registry-layout
  IN.BIN; Arrange also writes the request layout, which combines with nothing.
  `apps.New` gives the Actions the function that finds a Session's schema
  cache. SET/item/hint DTOs and immutable CIQ Knowledge also belong to apps.
  SET/schema Actions, app lookup and SchemaCache logic are apps-owned. SessionSchemas
  retains one cache, for the newest connection that asked; the current
  Session's first lookup replaces it, other lookups never do, and Close drops
  it. PRG staging and removal Actions are apps-owned and use the same
  Session/cache; `WriteAppFile` is the delivery step connect shares. `ui/cli` owns the app commands. The process runtime's
  AppSchemaCacheFor supplies the current connection's cache under the caller's
  lease without acquiring/opening again. `ui/http` registers ten app
  routes and `ui/mcp` registers eight typed app tools with that same Manager and
  Actions. App supplies both registrars and watch's count from apps.
- `internal/containers/watch` owns device listing, Summary/FIT Decode, file and
  hidden-folder Actions over Session and the two backup Actions, which borrow the
  watch once per file and are called without a lease.
  Summary receives an AppCount capability from its caller; registry parsing
  stays with its existing owner. `ui/cli` owns the output of devices, file
  commands, summary/decode and the diagnostics. App supplies the
  registry-count adapter without device ownership.
  `ui/http` owns file/list/decode/download handlers. App injects their registrar
  and a Session-based Summary reader into web's connection-state aggregation.
  Watcher/auto/disconnect remain shell-owned; the shell's refresh route calls
  app's Refresh, which drops the Session's file cache and its app schema cache.
  `ui/mcp` owns the five watch tools, including object result schemas, the
  paged 400-message decode, confirm-gated delete and `watch_backup` into a
  cache folder it chooses; app supplies the same registrar for HTTP and stdio.
- `internal/containers/workouts` owns WorkoutSpec/StepSpec/CloudWorkout, pure
  FIT/Connect encoding (repeat groups nest up to three deep; reps and weights
  in gym sports; walking and hiking are FIT-only because Connect has no such
  workout sport), local/list/create/send/delete/get/update Actions, the
  Connect calendar and schedule Actions (`calendar.go`) and training plan
  Actions (`plans.go`), one use case each. Also here: the
  embedded exercise catalog (`knowledge/exercises.json`, regenerated by
  `tools/exercisecatalog`) that step exercises resolve against. Account and
  workout-only Delivery ports are supplied by callers. Connect owns PulledFile;
  workouts retains an alias. `record.go` turns Connect's JSON back into a
  WorkoutSpec for `workout_get` and names what a spec cannot say. ui/cli owns
  five commands, of which only `create -send`, `create -local` and `send` need the
  watch; ui/http owns five routes and ui/mcp 18
  typed tools and the `build_workout` prompt; only `workout_send` needs the watch.
  `workout_create` saves without one and names a failed delivery in `sendError`,
  while HTTP and CLI save nothing that was to go to a watch that is not there.
  App supplies a Connect-backed filtered queue port without a
  nested lease. HTTP note and MCP sendError policies remain adapter-specific.
- `internal/containers/health` owns activity models/FIT decoding/cache, the shared
  ActivityCoordinator over Manager, and daily/history/day/extras/weight Actions.
  `connect_activities.go` holds Connect activity list/detail/edit/sets/delete/
  import; `connect_wellness.go` the day's SpO2/respiration/steps/water,
  hydration log, weight entry delete, goals, challenges and gear.
  `analysis.go` holds the pure analysis (compare, similar, volume, hrTSS load,
  drift, climbs, strength); `history_source.go` the history that merges the
  activity cache (which keeps summaries of deleted files) with Connect;
  `analyst.go` the analysis Actions over the shared `historyTask`, which borrow
  the watch themselves, for one file at a time and never while Garmin answers.
  Import uses the client's Upload through a type assertion. `OpenAccount` gives every
  operation an AccountAccess of its own (protocol, Connect identity, cache path and
  the profile id) and needs no watch: only the activity Actions take a Session. The
  process runtime builds the one ActivityCoordinator; no second
  decoder or watch owner is created. ui/cli owns health/activity output; `DefaultDays`
  is where the daily summaries end and the history begins.
  ui/http owns 21 routes and ui/mcp 27 typed tools and five analysis prompts
  over the shared decoder, plus the `garminctl://health/today` resource.
- `internal/containers/connect` owns the account, status, cloud settings, queue
  and sync Actions. Cloud joins the account with one Session or one job's
  connection and holds no use case: PullTask routes, delivers and acknowledges
  queued messages (TrueUp `check_back` files are acknowledged unwritten),
  UploadTask sends recorded files and keeps the ledger, and SyncSubAction runs
  both as the one job of the SyncCoordinator. OpenAccount opens the account file
  with its first use. Bounded Actions borrow Session; job Actions use the
  same Manager and epoch with per-group leases. Named PRG delivery uses apps;
  app supplies canonical schema invalidation and health/workout consumer ports.
  ui/cli owns account/raw/status/settings/messages/sync formatting. ui/http owns
  nine routes and ui/mcp six typed tools (`cloud_messages` drops the device id);
  app injects the same account and
  coordinator into HTTP/MCP/auto. HTTP keeps 202/409; compatible MCP waiters join
  the runtime job.
- `internal/ship/gc`: Garmin Connect protocol session (SSO/MFA, OAuth1 to OAuth2,
  protected token state, bearer helpers). `Do` retries HTTP 429 with
  `Retry-After`; `WithoutRetry` and `WithHeader` set per-request policy through
  the context. CloudProfile/SocialProfile/ProfileID own the profile protocol
  and label mapping. Caller-scoped identity cache/error policy
  and queue/upload workflows belong to containers/connect.
- `internal/containers/navigation` owns GPX checks, the conversion of a GPX
  track or route into a FIT course file (`course.go`) and of its waypoints into
  a saved-locations file (`places.go`), and the GPX, course and saved-locations
  listing over Session. Folders come from the device XML
  data types (`GPSData`, `FIT_TYPE_6`, `FIT_TYPE_8`); it decodes FIT without
  the profile and never lists positions.
- `internal/containers/upkeep` owns crash reports (err_log JSON without
  `proprietary_info`), storage by GarminDevice.xml data-type kind, memory-dump
  removal (newest kept, copied to the cache first) and satellite data
  (`CPE.BIN`, `GPE.bin`, `GPES.bin` in `GARMIN/RemoteSW`) over Session. Hidden
  calls fall back to ordinary file access when the connection has none. The
  satellite client never carries the Connect account; app supplies its config
  and cache folder. Update-file removal belongs to `updates`
  (`RemoveUpdateFileAction`).
- `internal/containers/music` owns library/track/playlist/provider DTOs, four
  stateless Actions, ID3 codecs and media path/name helpers over Session.
  It reads provider metadata from device XML, with no apps registry dependency.
  Music and health each keep an identical private title-case helper; music
  does not import health. ui/cli owns list/
  playlist formatting and host reads; add and rm are Manager jobs with one lease
  per file. ui/http owns
  four guarded routes and ui/mcp four typed tools, supplied by app to both shells.
- `internal/containers/updates` owns watch software manifest/staging/inventory
  and app-version comparison Actions, DTOs and private HTTP helpers. Config
  supplies the endpoint (`DefaultURL`, Garmin's OMT update service) and client;
  a scoped registry reader supplies apps. Successful staging reports its
  invalidation generation to the shared app schema cache. ui/cli owns
  check/install/inventory output and partial-error exit rules; ui/http
  registers five guarded routes and ui/mcp four typed tools. App injects
  `updates.HTTPClient` (tests may replace it), the Session-scoped registry and
  the canonical cache Reset callback.
- `internal/containers/store` owns catalog View/App/Detail, Browse/Detail Actions,
  installed-version decoration and the process device-type cache. `ownedTask`
  borrows the watch for one read of its model and its apps before the store is
  asked; without a watch the records are undecorated and `WatchError` says why.
  App supplies Registry over the borrowed Session. HTTP asks only an open watch,
  CLI and MCP open one.
- `internal/ship/ciqstore/store.go`: public store website API (`Browse`,
  `Detail`, `Reviews`, `DeviceTypeID`); the store container merges it
  with the installed apps.
- `internal/ship/ciqstore`: `Fetch`/`Load`/`Parse` of the apps.garmin.com
  settings page; `Setting.OptionValue` resolves labels to values; `AppInfo`
  reads the public store record (latest version).
- `internal/ship/web`: `net/http` API + embedded `ui/` (vanilla JS). `handler`
  wraps the mux in `localOnly` (Host/Origin/Sec-Fetch-Site checks; the API
  has no login) and request logging. The UI keeps the open tab and item in
  the URL path, so `handler` serves `index.html` for every first segment
  that `index.html` declares as a `data-tab`. `auto.go` is the USB watcher
  and the background sync job; `server_test.go` drives the API over a dump.
- `internal/ship/mcpserver`: MCP instructions and stdio/HTTP shells receive all
  feature tool registrars and the policy from app; each instruction is sent
  only when the tools it names are on. Stdio borrows the narrow Context/Close
  runtime contract; HTTP borrows its parent context. The shell imports no
  feature package or account client. Lease/error handling belongs to mcpx and
  the feature adapters. Every tool has
  annotations (title, read-only/destructive, open-world) and a typed output;
  MCP requires object output schemas, so the feature `ui/mcp` packages wrap
  lists (`filesResult` and friends in containers/watch) and flatten recursive
  inputs (`workoutIn` in containers/workouts: a fixed three-level nesting of
  repeat groups).
  Contract tests in `tests/contracts` run the stdio composition through
  `app.ServeMCPTransport` over an in-memory transport and the HTTP composition
  through `app.ServeListener`. They retain
  result/schema/annotation digests and compare all 87 tool definitions between
  transports; `mcp_policy_test.go` covers profiles, read-only, prompts and
  resources. Guard classification tests live beside mcpx; the shell checks
  protocol shutdown and joined runtime cleanup errors. `internal/ship/mcpx/http.go`
  exposes the same tools over local Streamable HTTP with bounded
  session/tool-call metadata for the web UI's AI & MCP tab.

Quality gate: `make check` (module metadata, golangci-lint with govet and
govulncheck for Linux and Windows code, actionlint and shellcheck, race tests,
headless UI tests) must pass; the
Go tools are pinned in `tools.mod`. `.github/workflows/gate.yml` runs the same
steps; `tests/architecture/gate_test.go` compares the two lists. Make targets in
`.make/` use `docker/docker-compose.yml` and a host-UID toolchain container. `make package` builds native installers in `dist/`.
`make install` rebuilds the CLI and desktop binaries and rolls the CLI out on
this machine (`scripts/install.sh`: restarts whichever server runs, WSL or
the Windows autostart copy, keeping stopped servers stopped); `make update`
pulls the current branch first. The web and HTTP MCP servers share one
`process.Runtime` and account client from `app.ServeListener`: one
`watchsession.Manager` (one lazily opened watch), the sync and activity jobs
and the app schema cache. `internal/ship/paths` names the cache directory; tests
over a dump use `internal/ship/testdump`, which owns the shared XML and
app-registry fixtures. Unit tests stay beside their package; application
contract suites live in `tests/contracts` (HTTP and MCP) and
`tests/contracts/cli`, and the architecture gate in `tests/architecture`.
`tests/native` holds the acceptance harness for installed packages and the
native window with the Python tests of that harness and of the packaging
scripts; `tests/ui` holds the Node tests of the embedded UI scripts. `scripts`
keeps what builds, signs, installs or runs: packaging, signing, `install.sh`
and the Windows test runner.
`tools/expresswatch` monitors upstream release notes
(state in `docs/express-release.json`, workflow `express-watch.yml`). gocyclo is capped at 15 and nothing is
excused from it; a `//nolint` names its linter and states the reason.
