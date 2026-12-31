# Agent notes

See CLAUDE.md for the working rules and `docs/architecture.md` for the design
and its reasons.

`internal` has three directories: `app` wires the process and the commands,
`containers/<feature>` holds one feature each with its `ui/` adapters, and
`ship/<package>` holds shared infrastructure, transport helpers and the `web`,
`mcpserver` and `desktop` shells. Some ship code has one consumer on purpose
(`updatetransport`, `hostinfo`, hostfile's snapshots, `notify`, `devicehost`):
it holds native handles, host processes or host files that features must not
import. `tests/architecture` enforces the rules in `docs/architecture.md`.

Module map:

- `cmd/garminctl`: `main.go` holds the build version (`-X main.version`) and
  dispatches the private `_application-stage` worker before ordinary commands.
  `_application-verify` uses the same bounded protocol with a local-only asset
  source; neither command accepts extra arguments or a request-supplied key.
  `main.updatePublicKey` is compiled-only base64 RSA-3072 SPKI DER; empty
  builds refuse staging. Make/GoReleaser embed `build/update-public-key.b64`,
  the existing certificate's public key. Release signing reuses the existing
  Windows PFX secrets; PR package signing stays disabled. The staging/verifying worker runs only in a marked private cache
  operation, without watch ownership, a native window or installer execution.
  `_application-install` is a separate private cached executor. Bounded Ready/
  Commit IPC binds the real parent, build, compiled key and copied package.
  Before Commit, cancellation kills/joins only that helper and removes its
  operation. Before Ready it checks the host: Linux tools and a root-owned
  installed CLI, on Windows an installed CLI that is not in use; a refusal is
  shown while the application still runs. After one attempt it waits for parent
  exit, verifies bytes again, runs Setup or the privileged package step and
  checks CLI version before restart. `_application-package` is that step: the
  helper starts the installed CLI with it through `pkexec`; as root it copies
  the package to its own directory, verifies digest, compiled-key signature and
  the version inside the package, then runs the package manager on the copy.
  Its private CLI scope handles SIGPIPE so a lost reply returns EPIPE without
  terminating an accepted executor; ordinary command signal policy is unchanged.
  An acknowledged handoff does not prove installation/startup. The helper then
  watches the restarted window until it reports Ready, shows an error instead of
  the application, or closes; `StartupNotice` in the window writes those reports
  into the operation. An open window that has not reported by the helper's own
  deadline is recorded as unknown, not failed. Native Apply is
  composed over the same owned backend; installer/GUI execution and rollback
  acceptance remain open.
  Normal dispatch
  calls `cli.Run` in `internal/app/cli`, which parses global flags (output goes
  to the `cli` writers so tests can run commands over a dump) and dispatches through
  `plainCommand` (no watch: devices, desktop, serve, mcp, autostart, cloud login) and
  `sessionCommands` (settings, apps, store, updates/software, cloud, bounded music and watch commands) and `jobCommands`
  (`cloud sync` and the activities and backup jobs).
  `sessionJob` routes music add/rm through the same job/epoch guard with direct
  per-file Session leases. Both watch paths use the same runtime/Manager lifecycle;
  bounded commands receive a scoped Session, while jobs start after releasing
  the initial lease and use their existing coordinator or per-file leases.
  `commands.go` is the table of feature commands; `session` and `job` build the
  feature's `ui/cli` command from the graph when it runs, and
  `watchFreeCommands` lists those that leave the watch alone. `session_commands.go`
  holds the leases and jobs around them, `serve.go` and `autostart.go` the
  program's own commands.
- `cmd/garmin-desktop`, `internal/ship/desktop`: pinned Wails v3 native window (build tag
  `desktop`), owned/reused loopback backend, private-origin proxy, native Save
  dialog and lifecycle/edit protection. A failed page navigation disarms the edit
  guard; held confirmed work postpones close. A private windowHost isolates bridge calls;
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
- `internal/containers/application` owns SemVer/channel selection, saved history,
  independent desktop/CLI/backend inventory and DownloadReleaseAction. Stable is
  the default and drafts are excluded; the core imports no Wails or watch owner.
  Download re-observes confirmed installation and matching desktop/CLI builds,
  then rechecks exact-tag/channel metadata before package IO. App maps its ports
  to the existing resolver, cached CLI stager and protected PackageCache.
  `ui/native` binds Info/History/Check and StartDownload/DownloadStatus/
  CancelDownload, SavedPackages and StartInstallation/InstallationStatus/
  CancelInstallation plus SavedRollbacks/StartRollback/ConfirmRollback and UnusableSaved. App assembles these lazily from compiled version/key and trusted
  backend identity. Registration does no IO and creates no watch runtime.
  App's ApplicationBackend binds an internal maintenance capability to the same
  owned runtime only after the native host reserves its listener. Reused or stale
  backend capabilities fail; the Wails Service exposes no maintenance method.
  Cancellation returns the existing Gate ticket; stopping cannot be reversed.
  Application's PreflightTask borrows that ticket, re-observes installation,
  and verifies both selected and current-version retained packages offline.
  App supplies PackageCache.Open through a narrow port with the compiled key.
  PreparedUpdate owns independent copies until Close; errors close partial
  copies and return admission. Preflight is internal to native installation;
  HTTP/MCP receive no installation or maintenance capability.
  BackupDataTask selects opaque account/MFA, upload-ledger and existing watch
  recovery files. App binds it to the same owned runtime and hostfile's protected
  atomic snapshots under the config directory's application-backups. Close cancels
  and joins an active copy before releasing verified packages; a competing copy
  refuses without cancelling the first. Snapshot errors resume the live backend.
  Browser profiles and retained package/history stores remain in place. Native
  installation consumes this snapshot; no standalone backup/restore method exists.
  RestoreDataTask is internal: it reviews an explicit older data snapshot
  against a current safety copy and borrowed verified package pair. Its one-use
  plan requires exact consent and resolved edits. App binds it to successful
  stop/join of the same owned backend and excludes concurrent restores.
  Hostfile rechecks retained/live bytes, stages selected files privately, then
  replaces/removes only reviewed selected state. Partial results keep both
  backups and never replay/undo automatically. No public restore method or
  compatibility verdict exists. Native rollback uses an explicit data review.
  RollbackSubAction is the shared sequence of those tasks behind ListRollbacks,
  PrepareRollback and Rollback, for an explicit older package and data snapshot. PreparedRollback owns its package
  copies and maintenance; ordinary update admission still refuses downgrades.
  Exact data consent and installer confirmation precede payload preparation,
  owned stop, restore and at most one Commit. Partial/uncertain outcomes retain
  both backups, never resume stopped writers or replay. Native selection/review
  and confirmation share the existing installation operation/Scope. Review holds
  maintenance until exact consent or joined cancellation; reload observes only.
  The confirming RPC releases its own lease before waking the worker. Confirmed
  work is detached from window cancellation and the review deadline, runs under
  its own deadline and holds the window open (`CloseHolder`); a close request
  waits for its end. The restore result separates untouched from partial data. Compatible
  keep-current-data rollback requires matching explicit StateFormats provenance
  in the older backup and fresh safety copy. App uses gc/connect reader checks
  and hostfile's read-only live/hash inspection before and after owned stop.
  Unknown/legacy formats refuse without falling back to restoration; the two
  modes have different review identities. Persisted account/watch files are not
  migrated. Native/OS acceptance remains open; no standalone public restore API
  is added.
  InstallHandoffTask consumes a preparation with its own retained snapshot,
  requires explicit consent and resolved edits, and rechecks inventory before
  payload preparation and owned-backend stop. Its platform ports prepare an
  independently owned payload, join the backend, then attempt Commit once.
  Returned state distinguishes uncommitted, stop requested, commit attempted
  and accepted; errors never imply safe replay. App supplies the private OS
  helper; ui/native owns one window-scoped download or installation at a time.
  SavedPackages lists bounded eligible metadata without maintenance or byte
  verification; Apply verifies both packages again. Explicit UI consent precedes
  preflight/backup/handoff. Cancel remains active until cleanup joins. Accepted
  or uncertain Commit releases its Scope before ExitForUpdate, avoiding shutdown
  waiting on itself. A stop request is not proof of successful shutdown; the
  UI exposes that distinction and prevents replay. Reload resumes status only.
  One download holds the existing window Scope until worker/cache cleanup ends.
  A download of another version first retains the running version's published
  package, the one preflight verifies, under the `recovery` phase. Saved last,
  it could make retention remove a selection that was only verified again. The
  selection is saved even when that fails; the error then names both versions.
  Cancel uses an operation ID; canceling stays active until join, and stale
  requests/callbacks cannot affect the next operation. Window close cancels and
  joins preparation before closing an owned backend; reused backend remains.
  The Application tab needs no watch. Opening it or changing channel never
  refreshes the release feed or starts a download. Notes are text, progress counts
  bytes and reload only resumes status polling. Browser access shows backend
  metadata and Releases. `ui/cli` supplies GUI-independent `application recovery
  list|export ID` with app's compiled-key PackageCache binding. List is unverified
  metadata; Export re-verifies offline and publishes a separate protected copy
  under application-recovery. It creates no backend/watch owner, starts no
  installer and restores no data. An older package does not prove compatibility;
  native rollback restores only explicitly reviewed data; compatible rollback
  and native repair acceptance remain open.
  `recovery snapshots|inspect ID` reads the configured application-backups root
  through hostfile.SnapshotReader. List is metadata-only; inspect verifies local
  manifest/layout/hash consistency and Application's allowed state paths, without
  a build key, backend or watch. Output omits file contents; no restore or schema
  compatibility is inferred. Snapshot inspection may tighten backup permissions.
  Both lists skip entries this build cannot read and name them through Catalog;
  `recovery remove-package|remove-snapshot ID` deletes one. hostfile's
  SnapshotReader.Prune keeps Application's RetainedBackups newest snapshots
  after a forward update's backup (a rollback preparation removes none), and
  Forget deletes the account/MFA copies from every backup on Connect sign-out,
  rewriting readable manifests so the backups stay valid.
  Missing compiled key disables preparation and export while keeping
  metadata reads and removal available. Native Apply uses a blocking progress dialog and
  existing unsaved-edit confirmation. No public HTTP/MCP installer or rollback UI.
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
  delete, mkdir, objectid, listid, mtpread, mtpwrite, mtpnodata, quit;
  payloads are base64. `wpd/raw.go` holds the raw PTP operations (hidden
  folders: list, read, write, delete; storage info). `HiddenReader` is a
  separate optional interface beside `HiddenFS`.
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
  leaves `application` out; the native window builds its Actions itself.
- `internal/app` assembles runtime/account owners for entry points and supplies
  them to HTTP/MCP shells. `internal/app/process` owns one process's watch
  Manager, sync and activity jobs, Connect message claims and app schema cache;
  shells receive it through their own Runtime interfaces. One MCP registrar
  list serves HTTP and stdio; protocol contracts use the production composition
  with fixture transports.
  `internal/ship/clix` owns CLI printing, errors and
  parsing; the entry point and the feature CLI adapters call it directly.
- `internal/ship/httpx` owns local HTTP guards, request limits, JSON/error output
  and shared status mapping, watch lease responses, mutating admission and the
  route registrar contract; the web shell calls it directly. Wails-specific
  private-origin validation stays in desktop. `tests/contracts` pins the set of
  registered route patterns.
- `internal/ship/mcpx` owns Streamable HTTP tracking/protocol close, generic
  watch lease handlers (`WithWatch`; `WithAccount` for Connect-only tools that
  enter the gate without a lease), tool registration and annotation helpers. `mcpx.Server`
  collects each feature's tools, prompts and resources under a `Policy`
  (`-tools` profiles, `-read-only`; a tool is read-only when its annotation
  says so) before the protocol server exists, and installs the 80 KB result
  guard for read-only tools; `Narrow` gives the hint. Files come in as base64
  through `DecodeFile` (32 MB).
  `internal/ship/mcpserver` supplies protocol instructions and registered-tool
  construction; app binds feature bodies to the shared runtime.
- `internal/ship/watchsession` owns cached/raw filesystem access, optional
  capabilities, scoped diagnostics, watch paths and metadata reads.
  `Session.WriteFile` and `DeleteFile` refuse the files the watch maintains
  (`Protected`: Settings.fit, GarminDevice.xml, Device.fit, Apps/OUT.BIN), and
  `DeleteFile` refuses folders. Every device call goes through `notice`, which
  remembers a lost watch; a new call must do the same. Its Manager
  owns leases/epochs/probe/retirement/close. A lease is private to the package:
  everything else borrows the watch through `use.go`, and a lease that ends with
  a lost watch ends the connection. The process runtime builds the one Manager;
  adapters use it directly and construct no second owner.
- `internal/containers/settings` owns settings models, read/apply/schema Actions,
  private resolver/read tasks, FIT patch encoding (`BuildChangeFile`) and
  immutable settings Knowledge (`knowledge/device_settings.json`). Actions use
  watchsession directly and import no transport package. SnapshotStore keeps
  raw settings snapshots and the applied-plan record under `<cache>/settings`;
  Diff keys FIT values by message, index, field and element numbers, and
  Verify checks recorded plans against Settings.fit after unplug.
  `ui/cli` owns CLI settings flags/output and uses the entry point's leased
  Session. `ui/http` registers the settings, schema, apply, snapshot, diff and verify routes through the shared
  Manager. `ui/mcp` registers the six typed settings tools and the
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
  Session/cache; `WriteAppFile` is the delivery step connect shares. `ui/cli` owns ten app commands and calls Actions
  over scoped Sessions. The process runtime's
  AppSchemaCacheFor supplies the current connection's cache under the caller's
  lease without acquiring/opening again. `ui/http` registers ten app
  routes and `ui/mcp` registers eight typed app tools with that same Manager and
  Actions. App supplies both registrars and watch's count from apps.
- `internal/containers/watch` owns device listing, Summary/FIT Decode, file and
  hidden-folder Actions over Session and the two backup Actions over a
  caller-supplied file source.
  Summary receives an AppCount capability from its caller; registry parsing
  stays with its existing owner. `ui/cli` owns the output of devices, file
  commands, summary/decode and the scoped diagnostics. App supplies the
  registry-count adapter without device ownership. Backup CLI flags/output live in
  `ui/cli`; the existing CLI job wrapper owns admission/epoch binding, with each
  source call leasing Session separately and host writes outside that lease.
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
  list/create/send output over the entry point's scoped Session, and rm and
  exercises, which need none; ui/http owns five routes and ui/mcp 18
  typed tools and the `build_workout` prompt; only `workout_create` and
  `workout_send` need the watch, the Connect-only tools enter the gate through
  `mcpx.WithAccount` without a lease. App supplies a Connect-backed filtered queue port without a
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
  the watch themselves. Import uses
  the client's Upload through a type assertion. AccountAccess borrows protocol,
  caller-owned Connect identity/metadata, cache path and the profile id. The
  process runtime builds the one ActivityCoordinator; no second
  decoder or watch owner is created. ui/cli owns health/activity output; `DefaultDays`
  is where the daily summaries end and the history begins; activities keeps its initial connect/release dispatch.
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
  playlist formatting and host reads with supplied per-file lease callbacks.
  CLI routing retains initial connect, job admission and epoch binding; add
  progress stays inside its lease and rm progress follows release. ui/http owns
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
  installed-version decoration and the process device-type cache. A scoped
  InstalledApps callback supplies the apps registry; nil/error leaves records
  undecorated. Three ui adapters
  use the same Actions; app supplies Registry over the existing leased Session.
  HTTP borrows only a current watch, while CLI/MCP require its XML.
- `internal/ship/hostinfo` owns regular executable discovery, a bounded CLI
  version child and read-only dpkg/rpm/Windows InstallDir queries. It imports
  no Application policy or Wails runtime; native inventory uses app source adapters.
- `internal/ship/updatetransport` owns bounded, cancellable GitHub release
  metadata reads for the compiled repository. It retains raw channel flags;
  Application owns selection policy. Requests use no cookies or redirects,
  and metadata pagination never follows response URLs. Release history is
  read in 20-record pages (a record carries its whole asset list), up to 1000
  records, so no page approaches its 2 MiB bound. GitHub remains a
  metadata-only client. The package imports no feature or native runtime.
  Its pure MatchAssets function selects exactly one package and .sig sibling
  for the publishing filenames and supported OS/arch/install kind. It returns
  indexes into the caller's asset snapshot and checks declared sizes; it does
  not fetch, authenticate or install bytes. Release/channel policy stays in
  Application. Resolve checks the selected tag, lists assets by its numeric
  release ID and returns copies of the matched package/signature references.
  It bounds all pages, rejects duplicate IDs and requires canonical repository
  asset URLs; inline assets and response URLs never choose an endpoint.
  Resolved metadata is not authenticated or installable. Provider adapts one
  owned selection to the pinned headless Wails pkg/updater, fetching the exact
  raw sibling signature and streaming only the owned package URL. It requires
  exact actual size, bounds reads/time and strips credentials on HTTPS-only
  redirects. Composition supplies the compiled RSA-3072 key to Provider.
  Download succeeds only after exact-size streaming and mandatory SHA-256/RSA
  verification through Go crypto/rsa. Wails supplies staging; its digest-only
  configuration is never sufficient authentication. Worker IPC and retained
  catalogs use version 2 and reject legacy Ed25519 formats. HistoryCache stores
  versioned display metadata for the compiled source in application-history,
  bounded to 20 MiB/1000 records with private atomic file replacement. Missing,
  corrupt, foreign-source or unsupported snapshots fail explicitly. HistoryCache
  creates no installer or watch owner; package retention/recovery storage is
  separate. Stager runs a private cached CLI with bounded
  versioned IPC, operation/build/key identity and joined cancellation/cleanup.
  Worker retains the original signed stream and .sig before Wails archive
  extraction, then parent verifies the retained digest after child exit.
  StagedPackage owns its operation until Close. App supplies trusted CLI/version/
  compiled-key/cache composition to native preparation, retaining verified bytes
  before closing temporary operations. Installation authority remains separate.
  PackageCache retains package/signature pairs under application-packages,
  apart from application-staging operations. Put verifies copied bytes before
  whole-directory publication. List returns unverified metadata; Open uses a
  fresh cached CLI and the current compiled key to verify offline, returning
  an independently owned StagedPackage copy. The local asset transport never
  falls back to HTTP. Manifests have bounded reads and safe hex IDs; normal
  errors clean only owned pending/operation directories. Catalog skips and names
  entries it cannot read (another key or schema, a damaged directory); Remove
  deletes one by ID and NewPackageCatalog lists/removes without a key. Put
  replaces an entry of the same identity. Prune keeps the most recently saved
  packages plus the running build's and one entry per release target, and
  removes pending/stage directories unchanged for a day; app calls it after a
  download with Application's RetainedPackages. No installation is performed
  by this service.
  Installer owns a separate application-installing operation and private helper.
  It copies verified bytes before Ready and accepts one Commit. The helper uses
  pidfd on Linux or a Windows process handle to wait for its actual parent, then
  verifies RSA again. Setup keeps the observed InstallDir; DEB/RPM use one
  `pkexec` prompt for the installed CLI's package step, which gives the fixed
  package-manager argv only a root-owned verified copy; no shell, no direct
  writes to managed executables. A linked home or cache directory is accepted. Committed OS transactions are not killed on monitoring
  timeout. Operation logs and a bounded result remain for diagnosis;
  LastInstallResult reads the newest result for the Application tab and
  `garminctl application status`. Prepare removes operations unchanged
  for a day except the one holding that newest result. No replay is added. App binds this port to the existing owned backend stop/join; reused
  backends are refused. Native GUI/installation/restart acceptance is separate.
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
the `integration`-tagged package-tool tests, headless UI tests) must pass; the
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
