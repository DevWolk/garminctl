# Agent notes

CLAUDE.md holds the working rules. Read [docs/architecture.md](docs/architecture.md)
before you change code: the layout, the words used here (action, task, port, lease,
epoch), the rules that `tests/architecture` enforces, and "Where to add things" step by
step. [docs/formats.md](docs/formats.md) holds the file formats and the ways to the
watch, [CONTRIBUTING.md](CONTRIBUTING.md#documentation) the guide to update with each
kind of change.

`go list -f '{{.ImportPath}}: {{.Doc}}' ./internal/...` prints what every package is
for. What a package owns belongs in its package comment. This file holds what neither
the code nor a guide says.

## Checking a change

- `make check` needs Docker. Without it, `TZ=UTC CGO_ENABLED=0 go test ./internal/... ./tests/...`
  and `node --test tests/ui/test_*.mjs` run everything except the desktop window, the native
  USB transport, the race detector and the linters. The pinned answers hold local times.
- `tests/contracts` pins whole answers and tool definitions by SHA-256. A failing test
  prints the new JSON and its digest. Read the JSON; take the digest when every
  difference is meant.
- Tests run beside somebody's real account and cache. One that starts a server or a
  command builds a `container.Host` with an account, a cache folder and a transport of
  its own (`contractHost`, `testHost`); `testdump` answers for Garmin. The client of the
  account does not use that transport: a test that signs in replaces its own, and
  `testdump.Run` in `TestMain` stops one that does not. Only a test about the folders of
  the user sets environment variables; the others run side by side.
- A test that waits gives up after `testdump.Patience`, not after seconds of its own: a
  busy disk holds one write for many seconds. A test about time runs in `synctest`.

## Easy to get wrong

- **A lost watch.** A `watchsession.Session` method hands every error of the device to
  `notice`. Without it an unplugged watch keeps its connection, and the next command
  works on a watch that is gone.
- **MCP answers.** An answer is one JSON object, so a list gets a wrapper. An input type
  that contains itself has no inferred schema. A read-only answer over 80 KB is refused:
  a list that grows needs a limit, and `Narrow` tells the assistant how to ask for less.
  Every byte takes room in the assistant's context: leave out what was not measured and
  what the caller sent.
- **Left out on purpose.** The unit ID and backtraces of crash reports, the positions of
  saved locations and, for the assistant, the device ID of queued Connect messages.
- **Different on purpose.** A workout is to be sent and no watch is there: `workout_create`
  saves it in Connect and names the failure in `sendError`; HTTP and the command line
  refuse and save nothing. A second sync gets `409` over HTTP and joins the running one
  over MCP.
- **The page.** Its content security policy lets only script files of the server run, in
  the desktop window only those with the nonce of the page: an inline handler
  (`onclick="…"`) does nothing.
