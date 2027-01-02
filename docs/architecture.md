# How garminctl works

This page explains what garminctl is made of and why it is built this way. Read
it before you change the code, or when you want to know what the program does
to your watch. The [glossary](glossary.md) explains the user-facing terms;
[terms used on this page](#terms-used-on-this-page) covers the internal ones.

## Why it exists

garminctl is a personal project with two aims:

1. **Set up a Garmin watch through an AI assistant.** Watch settings, the
   settings of watch faces and apps, and workouts are changed with MCP tools
   instead of by hand.
2. **Practice building a larger program in Go.**

The command line, the web UI and the desktop app use the same code as the MCP
tools.

## Overview

One Go codebase builds two programs. `garminctl` is the CLI, the local server
and the MCP server. `garmin-desktop` is a native window that runs the same
server code. All of them are front ends to the same feature code.

```text
desktop window ──┐
browser ─────────┼── HTTP ──┐                         ┌─ WPD bridge (Windows, WSL)
AI assistant ────┘  + /mcp  ├─ features ─ watch owner ┼─ libusb MTP (Linux)
terminal ─────────── CLI ───┤                         └─ directory (-root DIR)
AI assistant ── stdio MCP ──┘
                               features ─ HTTPS ─ Garmin Connect, Connect IQ store,
                                                  Garmin's update service
```

- garminctl runs on the computer only; it puts no software of its own on the
  watch.
- Most changes are written as files that the watch applies by itself after you
  unplug it.
- Garmin Connect is optional. Without sign-in, everything that needs only the
  watch still works.
- The server listens on this computer only and has no accounts or passwords of
  its own.

## Front ends

| Front end | How it starts | Watch connection |
| --- | --- | --- |
| Desktop app | `garmin-desktop`, or `garminctl desktop` | Starts the local server, or reuses one that is already running for the same watch. |
| Web UI and HTTP API | `garminctl serve` | One connection, shared by every browser tab and HTTP MCP client. |
| MCP over HTTP | `/mcp` on the local server | The server's connection. |
| CLI | `garminctl COMMAND` | Its own connection, closed when the command ends. |
| MCP over stdio | `garminctl mcp` | Its own connection, for as long as the assistant keeps it running. |

The desktop app adds what a browser page cannot do: a Save dialog and a guard for
unsaved edits. See [the desktop app](#the-desktop-app).

**Why several front ends over one implementation.** A feature such as
"change a watch setting" is written once, as an action. The CLI command, the
HTTP route and the MCP tool are thin adapters that call it. Not every feature
has all three: installing an app from a file is in the web UI and MCP, not in the
CLI.

**Why the UI is embedded.** The web UI is plain HTML, CSS and
JavaScript, compiled into the binary with its fonts and map library. Building
it needs no bundler or package manager, and the page loads without internet
access. Only map tiles are fetched online, when you open a map.

## Reaching the watch

Every feature talks to a small `Device` interface: list, stat, read, write,
delete, make a directory. Three transports implement it, and
[`devicehost`](../internal/ship/devicehost/open.go) picks one.

| Transport | Used when | How it works |
| --- | --- | --- |
| WPD bridge | Windows, and Linux inside WSL | garminctl starts Windows PowerShell with a small C# helper that calls the Windows Portable Devices API. They exchange one JSON message per line. While no watch is connected, one helper stays and is asked again. |
| Native MTP | Linux, in a build with CGO | garminctl speaks MTP over libusb. Experimental: not verified on physical hardware. |
| Directory | `-root DIR` | `DIR` holds the watch's `GARMIN/` tree: a mounted watch, a copy made with `garminctl backup`, or test fixtures. |

**What the PowerShell bridge provides.** A watch in MTP mode has no
drive letter; Windows reaches it through Windows Portable Devices.
Windows PowerShell and the .NET compiler it uses are part of Windows, so the
bridge works without installing anything, and the Windows build needs no CGO.
One bridge also serves two builds: from WSL, the Linux binary starts it through
`powershell.exe` and uses the watch that Windows sees.

**What the directory transport provides.** Tests and development need
no watch, and a copy of a watch can be read with the same commands. Paths are
opened through `os.Root`, so a watch path cannot leave the directory. A
directory has no watch behind it: nothing applies pending files, and storage
size, hidden entries and raw MTP operations are unavailable.

The transports, the app folder that ordinary listings do not show, and the
write sequence are described in
[file formats and transport](formats.md#device-paths-and-transport).

## One owner of the watch per process

A watch connection carries one operation at a time. Inside one process, exactly
one object owns the watch: the
[`watchsession.Manager`](../internal/ship/watchsession/manager.go), built by the
[process runtime](../internal/app/process/runtime.go).

- **Leases.** A request borrows the connection for one bounded group of
  operations and returns it: `Manager.Use` lends the watch to a function and
  takes it back when the function ends. Outside its package there is no other
  way to get a lease. Requests wait their turn; none of them holds the watch for
  the lifetime of the process. Work that needs only Garmin Connect borrows
  nothing: it runs without a watch, and the watch stays free while Garmin
  answers. An answer that the watch only adds to, such as the store or the account
  status, reads that from the watch first and gives it back, and so does a check for
  updates. When a caller leaves in the middle of a request,
  the watch still gets two seconds to answer it, because interrupting a request
  ends the connection for everyone. One that takes longer is interrupted, except
  a write that has started.
- **Epochs.** Each connection has a number. When a connection ends, because
  the watch was unplugged or the connection was dropped, the work that started
  on it is cancelled. A later connection has a new number, and old work never
  continues on it. The session notices a lost watch itself, so the connection
  ends even when the work only reports the error as a part that is missing.
- **Jobs.** Sync and activity decoding run for a long time. They take a lease
  for each file, so other requests can use the watch in between. A
  sync that is cancelled keeps what it had done: accepted uploads are recorded,
  and files not yet written stay in Garmin Connect's queue.
- **Garmin Connect's queue.** The jobs of a process take turns at the files that
  Connect has queued for the watch. A sync takes a turn for each file. A job that asks
  for a file, such as sending a workout, keeps its turn until the file is there or has
  not come within a few seconds, so a sync does not take it. When Connect does not
  answer, that is half a minute. In the same turn it brings what waited in the queue
  under the same type.
- **Admission gate.** One [gate](../internal/ship/lifecycle/gate.go) admits
  operations and jobs. An operation waits for the watch or holds it; the server does
  not look whether the watch is still there during one. A job is everything else, such
  as a sync, a request that asks Garmin and every MCP call. Shutdown closes the gate,
  cancels the admitted work, waits up to 2 seconds for it to end and closes the watch
  last, so a small file that is being written is not cut off. The transport has another
  second to end a larger one.

Separate garminctl processes do not coordinate with each other. Each has its
own connection, and all of them read the same saved sign-in.

**Why the HTTP MCP endpoint lives inside the server.** The assistant, the
browser and the desktop window then share one connection and one sign-in
instead of competing as separate processes. A stdio MCP server is a separate
process with its own connection.

**Why the desktop app reuses a running server.** Two processes would otherwise
open the same watch. The app reuses only a garminctl server that reads the same
watch or directory. For other data it starts its own server on a free port, and
it never takes over a port that another program holds.

## How changes reach the watch

Where the watch has an input mechanism, garminctl uses it instead of editing
the watch's own records.

| Change | What garminctl writes | Takes effect | Safety copy |
| --- | --- | --- | --- |
| Watch settings | A settings-change file in `GARMIN/NewFiles`. `Settings.fit` is never rewritten. | After you unplug the watch. | Not needed: the settings file itself is untouched. |
| Hide, show, reorder or favourite an app | `GARMIN/Apps/IN.BIN` | After you unplug the watch. | The current app registry is copied and read back first. |
| Connect IQ app settings | The app's `.SET` file | Immediately. | The current file is copied first. |
| Remove an app | Deletes the app's program, settings and data files. The registry is not edited. | The watch drops the app from its list after you unplug it. | None. |
| Workout written locally | A workout file in `GARMIN/NewFiles` | After you unplug the watch. | None; nothing is overwritten. |
| Watch software | The update file, at the path Garmin's service names | The watch installs it after you unplug. | None; the download's size and checksum are checked first, when Garmin supplies them. |
| Files and music | The file itself | Immediately. | None. |

If a safety copy cannot be written, the change is not made.

**Why the codecs keep what they do not understand.** The Connect IQ
settings file and the app registry are rewritten from their decoded form, so
the codecs must give back every byte they did not change. They keep unknown
fields, raw bytes and record order, and tests require that decoding and
encoding each fixture gives the same bytes. The registry writer also refuses to
write when re-encoding the unchanged registry would alter any byte. The formats
are in [formats.md](formats.md).

## Code layout

```text
cmd/garminctl          CLI entry point
cmd/garmin-desktop     native window entry point
internal/app           starts a process: its runtime, the server or the command
    container/         lists the features and binds what they need
internal/containers/   one directory per feature
    <feature>/         models and actions: the feature's behavior (its core)
    <feature>/ui/cli   command-line adapter
    <feature>/ui/http  HTTP adapter
    <feature>/ui/mcp   MCP adapter
    <feature>/provider registers the feature's actions and adapters
internal/ship/         shared code: transports, codecs, Garmin clients, and the
                       web, MCP and desktop shells
    di/                the service graph that puts a process together
tests/                 architecture tests, contract tests, native acceptance, UI tests
tools/                 icon generation and the Garmin Express release monitor
```

The features are `watch`, `settings`, `apps`, `activities`, `health`,
`workouts`, `navigation`, `music`, `store`, `updates`, `upkeep`, `connect` and
`application`. `activities` holds what the watch and Garmin Connect recorded, its
export, gear and training analysis; `health` holds what Garmin Connect knows of
the body. Some names of `activities` begin with the source: the `health` commands for
activities and gear, the routes under `/api/connect` and the tools `connect_…` belong to
it. `navigation` holds GPX files, courses and saved locations; `upkeep`
holds crash reports, storage and satellite data. `application` is
`garminctl self-update`; it has a CLI adapter only.

### Terms used on this page

| Term | Meaning |
| --- | --- |
| Feature | One directory under `internal/containers`. |
| Core | A feature's own package: models and actions, without any interface code. |
| Action | One operation of a feature, such as "apply settings changes": a type `…Action` with `Run`, and `Preview` where a person confirms first. Adapters call actions. |
| Task | A step that several actions share. Most are plain functions; one that keeps dependencies is a type `…Task`. |
| Sub-action | A sequence of tasks that several actions share: a type `…SubAction`. |
| Port | A named type for what a core needs from outside, such as `updates.InstalledApps`. The core declares it, and the container binds it. |
| Provider | The `provider` package of a feature. Its `Feature` registers the actions, routes and tools in the service graph, its `CLI` the command. |
| Adapter | A `ui/cli`, `ui/http` or `ui/mcp` package that turns one interface's input and output into calls to actions. |
| Shell | The generic host of an interface: [`web`](../internal/ship/web) for HTTP, [`mcpserver`](../internal/ship/mcpserver) for MCP, [`desktop`](../internal/ship/desktop) for the window. `web` also follows the plugging in of the watch: it starts the sync and the update check that `internal/app` hands it, and tells what came of them. |
| Process runtime | The object in [`internal/app/process`](../internal/app/process/runtime.go) that owns the watch owner and the long-running jobs of one process. |
| Watch owner | The `watchsession.Manager`. It lends the watch, one lease at a time. |
| Account client | The Garmin Connect client, [`gc.Client`](../internal/ship/gc/client.go), with the saved sign-in. |
| Composition | The code in `internal/app` that creates these objects and hands the adapters to the shells. |

### One form for every feature

All thirteen features are built the same way:

```text
adapter ──▶ action ──▶ sub-action ──▶ task ──▶ watch session, account, files
             (Run)     (only where a sequence      │
                        of tasks is shared)        └─ or a port, bound by the container
```

- The core has a type `Actions` with one field per operation, and `New`, which
  takes the ports and returns the actions ready to call.
- An adapter receives `Actions`, and the watch owner to borrow the watch from.
  It reads its input, runs an action and writes the result.
- The watch session is never part of an action. The caller borrows the watch and
  passes the session to `Run`. An action that outlasts one lease, such as a sync
  or the analysis of the activity history, borrows the watch itself, step by
  step; its `Run` has no session parameter and is called without a lease. Who has
  the watch and asks for it again with the context of that lease is refused at once. The
  analysis goes on with the summaries kept on the computer when there is no watch.
- An action does not use another action of its feature. What two of them share is a
  task or a sub-action. Of another feature it may get the `Run` of an action through
  a port.

### How a process is put together

[`internal/app/container`](../internal/app/container/container.go) lists the
providers of all features and binds the ports. A feature that needs another one
asks for its own port type; [`ports.go`](../internal/app/container/ports.go)
says which feature supplies it. That file is the place to read how the features
are connected.

What a process needs from the computer stands in `container.Host`: the account, the
cache folder and the transport to the store and the other services without a sign-in.
`app.ThisComputer` fills it for the programs, a test with values of its own.

[`ship/di`](../internal/ship/di/di.go) turns the registrations into a graph:

- A **server** builds everything it offers at the start; it leaves out the `CLI`
  part of the features. A dependency that is missing, registered twice, nil or
  circular stops it with an error that names every service that could not be
  built. Whether the right value is bound is for tests: `ports_test.go` and
  `cache_test.go` check the folders.
- A **command** builds only what it asks for, and the account is opened with its
  first use, so a command that needs none leaves the account file alone. Tests
  build the whole graph of a command line and ask every command for its help,
  which builds its feature, because a missing one compiles.
- The graph holds objects that live as long as the process. A watch session, a
  lease or a cloud of one connection is never in it; the function that makes one
  is.
- The graph closes nothing. The process runtime ends the watch and its jobs, and
  the shells own the order of shutdown.

`ship/di` is a small wrapper over
[samber/do](https://github.com/samber/do), and the only package that imports it.

### Rules

[`tests/architecture`](../tests/architecture) is part of `make check`. It
fails when the code breaks one of these rules:

| Rule | Reason |
| --- | --- |
| A core imports no interface code: not the shells, the adapters or the helpers `httpx`, `mcpx` and `clix`, and not `net/http`'s server types, the MCP SDK or Wails. | The behavior can be tested without an interface and reused by all of them. |
| Among features, an adapter imports only its own. | An interface of one feature does not depend on another feature. |
| An adapter calls the actions of its feature, borrows the watch, uses the helper of its interface and refuses what only it can read. Other calls, such as the wording of a result or a job that outlives one lease, are declared. | A use case cannot hide in one interface; the other interfaces get it too. |
| Every core has a type `Actions`. An action has `Run`, and `Preview` where a person confirms first; its dependencies are hidden, and adapters receive it ready. | One use case each, wired in one place. |
| An action uses no other action of its feature. A sub-action holds what its tasks need, but no other sub-action; a task holds neither a sub-action nor another task. | A use case reads from top to bottom, and shared steps do not grow into a service that does everything. |
| Only `ship/di` imports the container library. Only providers and `internal/app` import `ship/di`, and only `internal/app/container` imports the providers. | Everything else gets plain values and can be built by hand in a test. |
| Nothing bound to a lease or a connection is registered in the graph. | Such an object would outlive the watch connection it belongs to. |
| An HTTP route that is not a `GET` has `httpx.Admit` around its handler. Only `ship/mcpx` builds an MCP server; it admits every call. | Nothing changes the watch or the account while garminctl stops. |
| Features import each other only through four declared edges: `connect`, `store` and `updates` use `apps`; `workouts` uses `connect`. | A new dependency between features is a reviewed decision. |
| The shells import no feature and no account client. They receive routes and tools from `internal/app`. | Features are plugged in at one place. |
| Only the process runtime builds the watch owner and the job coordinators. Only `internal/app` builds the account client. | Inside a process there is one owner of the watch, of its jobs and of the sign-in. |
| The `application` feature has no HTTP or MCP adapter. | The server has no login, and an assistant acts without a person watching each step. Neither can replace the program; a person does that on the command line. |
| A third-party library in a core, a provider or in shared code under `internal/ship` needs a listed allowance. | Dependencies stay few and reviewed. |

The linter `exhaustruct_v5` adds one more: production code that builds an adapter,
a feature's `Actions` or `Ports`, an action or a task sets all fields. The compiler and the graph cannot see one
that was forgotten.

The declared edges are in `architectureFeatureEdges`, the declared calls of
adapters in `architectureAdapterCalls` and the library allowances in
`architectureApprovedLibrary`, all in
[`architecture_test.go`](../tests/architecture/architecture_test.go).

### Where to add things

`music` is a small feature that shows most of the patterns; read it first.

| To add | Do this |
| --- | --- |
| An operation | Write an action in the feature's core, add a field for it to `Actions` and build it in `New`. It receives a watch session from its caller, unless it needs none or borrows the watch itself for a part of its work, and imports no interface code. It refuses a wrong request with [`refusal.Invalidf`](../internal/ship/refusal/refusal.go) or one of its siblings, from which HTTP takes the status and the command line its exit status; a failure of the work stays a plain error. What it needs from another feature is a port: declare the type in the core, take it in `New`, bind it in [`ports.go`](../internal/app/container/ports.go). A folder of its own is a named string type, bound there too. |
| An HTTP route | Register it in the feature's `ui/http` package, in `RegisterRoutes`. Borrow the watch with `httpx.WithWatch`, or answer with `httpx.WithAccount` when the route needs only Garmin Connect, and wrap a route that changes something in `httpx.Admit`. Add the pattern to the pinned list in [`http_routes_test.go`](../tests/contracts/http_routes_test.go). |
| An MCP tool | Register it in the feature's `ui/mcp` package, in `RegisterTools`, with `mcpx.AddWatchTool` when it is lent the watch, else with `mcpx.AddTool`, and with the annotations `mcpx.ReadOnly` or `mcpx.Writes`. Update the tool contract tests in [`tests/contracts`](../tests/contracts). |
| A CLI command | Add a method and its line to `Table` in the feature's `ui/cli` package. The method declares its flags and reads the [line](../internal/ship/clix/line.go) first. If the action takes a session, the method then borrows the watch with `Manager.Use`, or with `Manager.Job` when it works on many files. Help and dispatch follow from the table. The commands of the program itself, such as `serve`, stand in [`commands.go`](../internal/app/cli/commands.go). |
| A new feature | Create the directories above, with `Feature` and `CLI` in `provider`. Add both on one line to [`container.go`](../internal/app/container/container.go), the name to `ToolProfiles` in [`serve.go`](../internal/app/serve.go), and its `Table` to [`commands.go`](../internal/app/cli/commands.go). |
| A UI tab | Add the `data-tab` button and its section to [`index.html`](../internal/ship/web/ui/index.html), a module with the behavior beside it, the module's name to the list in [`app.js`](../internal/ship/web/ui/app.js) and its loader to `loadTab` in [`tabs.js`](../internal/ship/web/ui/tabs.js). Importing a module does nothing; what touches the page when it opens stands in `start`. What takes long to read is a `<details>` that [`readWhenOpened`](../internal/ship/web/ui/sections.js) fills when it is opened. A link inside the page is a plain `<a href>`; `tabs.js` follows it without loading the page again. The server serves the page for every declared tab name. Record what the server answers in `TestThePageTestsHaveRealAnswers` and draw it in [`test_answers_ui.mjs`](../tests/ui/test_answers_ui.mjs). |

[CONTRIBUTING.md](../CONTRIBUTING.md#documentation) lists the guides to update
with each of these.

### Where this differs from Porto

The layout follows [Porto](https://github.com/Mahmoudz/Porto): containers hold
the features, the ship holds what they share, and every operation is an action.
Go and the watch ask for these differences:

| Porto | Here | Why |
| --- | --- | --- |
| Containers are grouped in sections. | One flat list. | The features do not need a level above them. |
| Every component is a class with `run()`. | Actions and sub-actions are types. A task without dependencies is a function. | A type with one method and no fields says less than a function. |
| One file for each class, in a folder for each kind. | A core is one package; a file holds the actions and tasks that belong together. | A Go package is a folder. Many small ones would have to export what now stays inside the core. |
| An action has the one public method `run()`. | It also has `Preview` where a person confirms first. | The person sees what will happen, decided by the same code that does it. |
| An action handles the errors. | An action returns them; the adapter turns them into an exit status, an HTTP status or a tool error. | A Go error is a value, and only the adapter knows what its interface does with it. |
| An action calls no other action; it may call tasks of other containers. | Of another feature it gets the `Run` of an action, through a port that the container binds. | The core stays free of the other feature, and a test passes a function of its own. |
| Views belong to their container. | One page for all features, in [`ship/web/ui`](../internal/ship/web/ui). | Its tabs share the navigation, the style and what is open. |
| The sign-in belongs to a container. | The client with the sign-in is in the ship, the actions that use it in `connect`. | `health`, `workouts` and `activities` ask Garmin Connect, too. |
| Containers of a section call each other's tasks directly. | Four declared edges between cores; everything else goes through a port. | Go refuses import cycles, and a port shows the exact function that is borrowed. |
| Components extend parent classes of the ship. | No parents. The ship offers functions and small interfaces. Only the command line adapters embed [`clix.Output`](../internal/ship/clix/printer.go), which prints for all of them. | Go has no inheritance; embedding a parent hides where a method comes from. |
| Controllers call actions through requests and transformers. | An adapter decodes, runs the action and encodes in one method. | The core returns plain structs, so there is nothing to transform between. |
| The framework finds and injects classes. | Each provider registers its feature by hand. | Reading the providers shows the whole wiring; nothing is found by name or scanned at the start. |
| Models are stored through repositories. | There is no database. A core works on a watch session, Garmin's services and a few files. | The watch is the store. |

## The local server

`garminctl serve` listens on `127.0.0.1:8787` by default and serves the web UI,
the [HTTP API](http-api.md) and the MCP endpoint.

The server has no login. Anything that can reach it can read and write
the watch, so a web page from elsewhere must not be able to call it through the
browser. [`LocalOnly`](../internal/ship/httpx/security.go) refuses:

- a `Host` header that is not `localhost` or an IP address, on the server's
  port. This stops DNS rebinding.
- an `Origin` other than the server's own.
- a browser request that another site started, other than a plain link into a
  UI page.

It also forbids other sites from framing the UI, and tells the browser to run only
the scripts that the server sends as files. So a name from the store, Garmin Connect
or the watch cannot bring a script into the page.

These checks are the only barrier, and they are about browsers. Other programs
on the same computer can call the server.

> [!WARNING]
> `garminctl serve -addr` accepts any address. On an address other than
> loopback, everyone who can reach the port can change the watch and use the
> signed-in Garmin Connect account. The desktop app accepts loopback addresses
> only.

### The desktop app

[`garmin-desktop`](../cmd/garmin-desktop/main.go) opens a native window with
Wails. The window loads the UI through a proxy that accepts requests from the
window's own origin only, and forwards them to the local server. On Windows it
uses WebView2; on Linux, GTK 3 with WebKitGTK 4.1.

## Online services

| Service | Used for | Sign-in |
| --- | --- | --- |
| Garmin Connect | Sync, health data, workouts, Connect-managed settings | Yes |
| Connect IQ store | Store browsing, app details, labels of app settings | No |
| Garmin's update service | Watch software and data updates. The request carries the watch's `GarminDevice.xml`. | No |
| Garmin's satellite data service (`api.gcs.garmin.com`) | Satellite prediction data for the watch's GPS, only when you ask for it. Nothing about the watch is sent. | No |
| GitHub Releases | The newest version of garminctl itself, only when you run `garminctl self-update` | No |
| OpenStreetMap | Map tiles, when an activity map is shown | No |
| `thegarth.s3.amazonaws.com` | The key pair that Garmin Connect sign-in needs, in builds that do not have it built in. Local builds are such builds; see [releases](releases.md#configure-the-garmin-connect-key). | No |

[`gc`](../internal/ship/gc/client.go) signs in the way the Garmin Connect
mobile app does, including the verification code. garminctl saves the resulting
tokens in a file that only your user account can read, and never saves the
password. MCP tools cannot sign in: the assistant is told to send you to the
app or the CLI, so a password never enters a conversation.

Garmin can change these services at any time.
[formats.md](formats.md#network-transfers-and-local-state) names the code that
defines each request.

## Updating garminctl itself

Setup and the packages of Ubuntu and Fedora are installed by hand. The CLI from the
Linux archive replaces itself with `garminctl self-update`:

- The signature covers the whole archive. The public key is compiled into the
  program; no flag, environment variable or request can choose another one.
- The program comes from the folder of the archive that carries the version, so an
  older signed archive under the name of the newest release is refused.
- The new file is complete on the disk before it takes the place of the old one,
  which stays beside it.

The code is in [`containers/application`](../internal/containers/application), the
user's view in [updating garminctl](updating.md).

## Build and tests

- **Docker toolchain.** Make targets run in one container that holds Go, the
  GTK and WebKitGTK headers, libusb, NSIS and the packaging tools. Building and
  checking need Docker and `make` on the host, nothing else. Linters are pinned
  in `tools.mod`.
- **No watch needed.** Unit tests read fixtures through the directory
  transport.
- **Contract tests** ([`tests/contracts`](../tests/contracts)) run the
  production composition over fixtures. They pin the HTTP route list and the
  MCP tool definitions, and check that the HTTP and stdio MCP servers offer the
  same tools.
- **Architecture tests** ([`tests/architecture`](../tests/architecture)) check
  the [rules](#rules).
- **Package acceptance.** CI installs the Windows, Ubuntu and Fedora packages,
  opens the native window, calls MCP against fixtures and uninstalls.

Physical USB behavior is not covered by automated tests.
[CONTRIBUTING.md](../CONTRIBUTING.md) lists the commands.

## Decisions at a glance

| Decision | Reason | Cost |
| --- | --- | --- |
| Two self-contained binaries from one codebase, with the UI embedded | Nothing else to install; the front ends share one implementation. | The UI is written without a framework or build step. |
| PowerShell and C# bridge on Windows | Uses what Windows already has, needs no CGO, and also serves a Linux binary in WSL. | A helper process per connection; file contents travel as base64 text. |
| Directory transport | Offline work and tests without hardware. | Fixtures do not prove what a real watch does. |
| One watch owner per process, with leases | A connection carries one operation at a time. | Separate processes do not share a connection; use HTTP MCP to share. |
| Change files in `NewFiles` | Uses the watch's own input folder instead of editing its settings record. | Changes appear only after you unplug the watch. |
| Codecs keep unknown data | Rewritten files keep every byte that was not edited. | Models hold raw records as well as decoded values. |
| Local server guarded by request checks, not a login | A single-user tool on one computer; the checks stop other websites. | Unsafe on a non-loopback address: there is no second barrier. |
| garminctl replaces itself only on Linux and only by a command | An installer needs a helper, a way back and its own tests on every system; Setup and the package managers do that work already. | On Windows a new version is installed by hand. |
| Rules checked by tests | Boundaries hold without relying on review. | New edges and libraries need a change in the tests. |
| A service graph instead of wiring by hand | A feature is wired in its own provider, and one line in the container adds its routes, tools, command and services. | A missing dependency is found when the graph is built, not by the compiler; tests build every graph. |
