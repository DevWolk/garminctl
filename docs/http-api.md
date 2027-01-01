# HTTP API

`garminctl serve` and the desktop app serve a JSON API under `/api/` on the same
address as the [web UI](web-ui.md), `http://127.0.0.1:8787` by default. The
embedded web UI is its client. The paths carry no version number.

For an assistant, use [MCP](mcp.md). For scripts, the [CLI](cli.md) prints JSON
with `-json`.

```sh
curl http://127.0.0.1:8787/api/server
curl 'http://127.0.0.1:8787/api/status?connect=1'
curl 'http://127.0.0.1:8787/api/files?path=GARMIN/Activity'
```

## Access rules

The API has no login. The server accepts a request only when all of these hold:

- The `Host` header is `localhost` or an IP address, with the server's port.
- An `Origin` header, when present, is the server's own origin.
- The browser did not mark the request as started by another site
  (`Sec-Fetch-Site`). A plain link from another site into a UI page is allowed;
  a link or call to `/api/` or `/mcp` is not.

Any other request gets `403`. Programs on the same computer, such as `curl`,
send none of these browser headers and are accepted.

> [!WARNING]
> Keep the server on a loopback address. On any other address, everyone who can
> reach the port can change the watch and use the signed-in Garmin Connect
> account. See [the local server](architecture.md#the-local-server).

## Requests and responses

- Responses are JSON, except the two downloads: `GET /api/file` and
  `GET /api/health/activities/{name}/export`.
- An error is `{"error": "message"}`. Without a watch, or when it is unplugged
  meanwhile, a route that needs it answers
  `{"connected": false, "error": "message"}`.
- A JSON request body holds one JSON value of at most 1 MiB. File uploads take
  the raw file as the body: at most 64 MiB, or 512 MiB for audio. A larger body
  gets `413`.
- Most routes open the watch when it is not open yet, and answer `503` when
  they cannot. Routes marked "No watch needed" answer without it.

| Status | Meaning |
| --- | --- |
| `200` | Done. |
| `202` | A sync started; poll `GET /api/cloud/sync`. |
| `400` | A missing or invalid parameter or body, or a value that is not accepted. |
| `401` | Not signed in to Garmin Connect, or the sign-in was refused. |
| `403` | The request did not pass the [access rules](#access-rules). |
| `404` | Something is not there: what the request names, such as a file or app on the watch, a snapshot, a record in Garmin Connect, an update or an app of the store, or a file of the watch or an address of Garmin Connect that the answer needs. |
| `408` | The request was cancelled. |
| `409` | Something else comes first: the watch is busy, a sync is already running, a file changed since it was listed, or a file of that name is there. |
| `413` | The body is too large. |
| `422` | The request is valid, but this watch, file or sport cannot serve it. |
| `500` | The work failed: Garmin, its store or the watch answered with an error. The message says which. |
| `503` | The watch is not connected, or the server is stopping. |
| `504` | The operation timed out. |

Changes follow the same rules as in the other interfaces: watch settings and
app-list changes take effect after you unplug the watch. See
[when changes take effect](cli.md#when-changes-take-effect).

## Server and connection

| Route | Purpose |
| --- | --- |
| `GET /api/server` | Server identity: `application`, `version`, `source` (the watch or directory it reads, empty for the first USB watch) and `desktopAPI`, which the desktop app checks before it reuses a server. No watch needed. |
| `GET /api/status` | Connection state, the watch summary and automatic-sync events. `connection` changes when the watch was opened anew. Opens the watch only with `?connect=1`; without it a watch that is gone is reported as not connected. |
| `POST /api/connect` | Open the watch and return its summary. |
| `POST /api/disconnect` | Close the connection. No watch needed. |
| `POST /api/refresh` | Drop cached watch data so the next request rereads it. |
| `GET /api/mcp` | The MCP endpoint address, with open sessions and recent tool calls. No watch needed. |

## Files

| Route | Purpose |
| --- | --- |
| `GET /api/files?path=P` | List a directory. |
| `GET /api/files/pending` | Describe the files that wait in `GARMIN/NewFiles`: `what` each one is, `from` garminctl or Garmin Connect, and the `changes` of a settings file. |
| `GET /api/file?path=P` | Download a file. |
| `POST /api/file?path=P` | Write the request body to a file. |
| `DELETE /api/file?path=P` | Delete a file. Folders and the files the watch maintains itself are refused. |
| `GET /api/decode?path=P` | Decode a FIT file. |

## Watch settings

| Route | Purpose |
| --- | --- |
| `GET /api/settings` | Read settings as `rows`; `meaning` names the value of an undocumented field. `?find=TEXT` keeps the rows that contain the text. |
| `GET /api/settings/screens` | List the activity profiles with the data screens of each. `?find=TEXT` keeps those whose name, sport or file contains the text. |
| `GET /api/schema?mesg=M` | Describe the fields of one settings message, by name or number. No watch needed. |
| `POST /api/settings/apply` | Queue changes. Body: `{"changes": [{"mesg": "deviceSettings", "field": "backlightMode", "value": "manual"}]}`. Optional `index` selects a repeated message and `arrayIndex` an array element. With `"dryRun": true` nothing is written and `path` is empty. |
| `GET /api/settings/verify` | Check each recorded settings change against the watch. |
| `POST /api/settings/snapshots` | Save a snapshot of the watch's settings files. |
| `GET /api/settings/snapshots` | List the saved snapshots, newest first. No watch needed. |
| `GET /api/settings/diff?from=ID&to=ID` | Compare two snapshots; by default the newest snapshot with the watch (`to=watch`). No watch needed for two snapshots. |

## Apps

`{ref}` is an app name or file ID from `GET /api/apps`. The `hidden` route also
accepts `KIND:ID` for one entry of an app, as in the
[CLI](cli.md#settings-and-apps).

| Route | Purpose |
| --- | --- |
| `GET /api/apps` | List installed apps, watch faces, glances and activities. |
| `GET /api/apps/{ref}/settings` | Read a Connect IQ app's settings. |
| `PUT /api/apps/{ref}/settings` | Change app settings; the answer has the changed ones. Body: `{"values": {"KEY": VALUE}}`. |
| `GET /api/apps/{ref}/schema` | Labels, options and ranges of an app's settings. |
| `PUT /api/apps/{ref}/hidden` | Queue a visibility change. Body: `{"hidden": true}`. |
| `PUT /api/apps/arrangement` | Queue an order and favourites for one kind. Body: `{"kind": "activity", "order": [REF], "favourite": [REF], "unfavourite": [REF]}`; `order` names the entries to put first, or right before the entry `"before": REF`. |
| `GET /api/apps/pending` | Show queued app-list changes: `entries` with the flags that change, and `order` with the new order of each kind that changes. |
| `DELETE /api/apps/pending` | Cancel queued app-list changes. |
| `POST /api/apps/install` | Sideload an app. The body is the `.PRG` file. |
| `DELETE /api/apps/{ref}` | Remove a Connect IQ app. |

## Health and activities

Activities under `/api/health/activities` come from the watch. The other
routes use Garmin Connect: they need sign-in, but no watch.

| Route | Purpose |
| --- | --- |
| `GET /api/health/activities` | List decoded activities. `?wait=1` waits until every file is decoded. |
| `GET /api/health/activities/{name}` | One activity with laps and a GPS track. |
| `GET /api/health/activities/{name}/export?format=gpx\|tcx\|csv` | Every record of one activity as a file download; `gpx` is the default. 400 for an unknown format, 422 for GPX of an activity without GPS positions. |
| `GET /api/health/daily?days=N` | Daily health. A field is missing when Garmin Connect has no value for it; `error` names a request that failed. More than 14 days uses the history data, up to 366 days. |
| `GET /api/health/day?date=YYYY-MM-DD` | One day: `lowest`, `highest` and `average` heart rate, stress and body battery, SpO2, respiration, steps, sleep and water. `samples` has the series of each measure as `[Unix ms, value]`. |
| `GET /api/health/extras` | Fitness metrics, records, badges and weight history. What could not be read is missing, and `errors` names it. |
| `POST /api/health/weight` | Log a weigh-in. Body: `{"kg": 72.5}`. |
| `GET /api/health/weight?date=YYYY-MM-DD` | A day's weight entries with their ids. |
| `DELETE /api/health/weight?date=YYYY-MM-DD&id=N` | Delete one weight entry. |
| `POST /api/health/hydration` | Add water. Body: `{"ml": 250, "date": "YYYY-MM-DD"}`; `date` defaults to today, a negative `ml` takes water away. |
| `GET /api/health/goals?status=active\|future\|past` | Connect goals; `active` is the default. |
| `GET /api/health/challenges` | Badge, ad hoc and virtual challenges. |
| `GET /api/connect/activities` | Activities stored in Connect. Query: `start`, `limit` (default 20, at most 100), `from`, `to`, `type`, `search`. |
| `GET /api/connect/activities/{id}` | One Connect activity with training effect, load, effort, feel, laps, heart rate zones, weather, strength sets and gear. |
| `PUT /api/connect/activities/{id}` | Change `name`, `description`, `type`, `rpe` (1-10) or `feel`; fields left out stay. |
| `PUT /api/connect/activities/{id}/sets` | Replace the strength sets. Body: `{"sets": [{"category", "exercise", "reps", "weightKg", "type", "durationSec"}]}`. |
| `DELETE /api/connect/activities/{id}` | Delete an activity from Connect. The watch's file is not touched. |
| `POST /api/connect/import?name=FILE` | Import a FIT, GPX or TCX file; the body is the file, up to 25 MB. `duplicate` is true when Connect already has it. |
| `GET /api/gear` | Gear with total distance, activity count and retirement distance. |
| `PUT /api/gear/{id}/activities/{activity}` | Add gear to an activity. `DELETE` removes it. |

## Workouts

`spec` is a [workout specification](cli.md#workout-specification). Only a workout
that goes to the watch needs it: `send` and `local` below, and the route that
sends. Without a watch these save nothing in Garmin Connect either. `note` says what
became of the delivery, and `pulled` lists each file that was tried.

| Route | Purpose |
| --- | --- |
| `GET /api/workouts` | List Garmin Connect workouts. |
| `GET /api/workouts/exercises` | List every exercise that Garmin Connect knows, with its `id`, title and muscles. |
| `POST /api/workouts/preview` | Check a workout for Garmin Connect without creating it. Body: `{"spec": {...}}`; the answer is the specification with the times and distances as garminctl reads them, and with `estimatedSec` and the `exercises` the watch shows. |
| `POST /api/workouts` | Create a workout. Body: `{"spec": {...}, "send": false, "local": false}`. `send` also delivers it to the watch; `local` writes it to the watch without Connect. |
| `POST /api/workouts/{id}/send` | Deliver a Connect workout to the watch. |
| `DELETE /api/workouts/{id}` | Delete a workout in Connect. |

## Music

| Route | Purpose |
| --- | --- |
| `GET /api/music` | List tracks, playlists and streaming-app cache sizes. |
| `POST /api/music?folder=F&name=N` | Upload one audio file; the body is the file. |
| `DELETE /api/music?path=P` | Delete a track. |
| `PUT /api/music/playlists/{name}` | Write a playlist. Body: `{"tracks": ["PATH"]}`. |

## GPX, courses and saved locations

| Route | Purpose |
| --- | --- |
| `GET /api/navigation` | GPX files waiting for the watch, courses and saved-locations files with location names; `waiting` marks one the watch has not taken in. `warning` says when the watch takes no courses. |
| `POST /api/navigation/gpx?name=N` | Copy a GPX file to the watch; the body is the file, at most 25 MiB. |
| `POST /api/navigation/course?name=N` | Turn the track or route of a GPX file into a course file on the watch; the body is the GPX file, at most 25 MiB. |
| `POST /api/navigation/places?name=N` | Turn the waypoints of a GPX file into a saved-locations file that asks the watch to add them to its own; the body is the GPX file, at most 25 MiB. |
| `DELETE /api/navigation?path=P&size=S` | Delete a listed file whose size is still S. |

## Store and updates

The two store routes need no sign-in and no watch. With a watch connected,
results are filtered for it and show what is installed; `watchError` says why that
failed.

| Route | Purpose |
| --- | --- |
| `GET /api/store?q=WORDS&type=T&sort=S&page=N` | Search or browse the Connect IQ store. |
| `GET /api/store/apps/{id}` | App details and reviews. |
| `GET /api/updates/software` | Check Garmin for watch software and data updates. |
| `POST /api/updates/software/install` | Download, verify and write one update. Body: `{"partNumber": "..."}`. |
| `GET /api/updates/apps` | Compare installed app versions with the store. |
| `DELETE /api/updates/software?part=P` | Delete the file of offered update P that stayed on the watch after an unplug. |
| `GET /api/software` | List installed software components. |

## Upkeep

| Route | Purpose |
| --- | --- |
| `GET /api/upkeep/crashes` | The watch's error log and the files in `Garmin/Debug`. |
| `GET /api/upkeep/storage` | Space by kind of file, capacity, free space and memory dumps. |
| `POST /api/upkeep/free-space` | Copy the removable memory dumps to the cache directory, then delete them. |
| `GET /api/upkeep/satellite` | The satellite prediction file the watch holds, and the age of a GPE file. |
| `POST /api/upkeep/satellite` | Download satellite prediction data and write it over that file. |

## Garmin Connect

| Route | Purpose |
| --- | --- |
| `GET /api/cloud/status` | Sign-in and account status. `deviceRegistered` says whether the open watch is on the account; it is left out when that is unknown, as without a watch. No watch needed. |
| `POST /api/cloud/login` | Sign in. Body: `{"email": "...", "password": "..."}`. The password is not stored. No watch needed. |
| `POST /api/cloud/mfa` | Finish a sign-in that asked for a code. Body: `{"code": "..."}`. No watch needed. |
| `POST /api/cloud/logout` | Sign out and delete the saved session. No watch needed. |
| `POST /api/cloud/sync` | Start a sync and return `202`. An empty body syncs both directions; `{"upload": false}` or `{"download": false}` turns one off. |
| `GET /api/cloud/sync` | The running or last sync: `running`, `log`, `result`, `error`. No watch needed. |
| `GET /api/cloud/messages` | Files Garmin Connect has queued for the watch. |
| `GET /api/cloud/settings` | Watch settings saved in Connect. |
| `PUT /api/cloud/settings` | Change Connect settings. Body: `{"changes": {"KEY": VALUE}}`. |

## MCP and pages

`GET`, `POST` and `DELETE /mcp` are the [MCP](mcp.md) endpoint. `/`, and each
tab path such as `/files/GARMIN/Apps`, return the web UI.

There is no route for updating garminctl itself. See
[updating garminctl](updating.md).

Sources: [route list](../tests/contracts/http_routes_test.go),
[access rules](../internal/ship/httpx/security.go),
[status mapping](../internal/ship/httpx/body.go), and each feature's `ui/http`
package under [`internal/containers`](../internal/containers).
