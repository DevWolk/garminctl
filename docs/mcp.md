# MCP server

MCP (Model Context Protocol) lets an AI assistant use garminctl: read the
watch, change settings, sync with Garmin Connect. garminctl offers it in two
ways.

| Connection | Use it when | Watch connection |
| --- | --- | --- |
| [HTTP](#http-connection) | The desktop app or `garminctl serve` is running. | Shared with the app, including its Garmin Connect sign-in. |
| [Stdio](#stdio-connection) | The assistant should start garminctl itself. | Its own, separate from any running app. |

Sign in to Garmin Connect through the app or the [CLI](cloud-sync.md) before
using the tools that need it. MCP has no sign-in tool, and the assistant is told
never to ask for your password.

## HTTP connection

1. Open the [desktop app](desktop.md) or run `garminctl serve`.
2. Open **AI & MCP** and choose your assistant: Claude Code, Codex CLI, Gemini
   CLI or Antigravity.
3. Copy the command or configuration that the tab shows. It already contains
   the server's address.
4. For a command, paste it into a terminal and run it once. For a
   configuration, merge it into the file that the tab names.

With the default address, the commands are:

```sh
# Claude Code
claude mcp add --transport http --scope user garminctl http://127.0.0.1:8787/mcp
# Codex CLI
codex mcp add garminctl --url http://127.0.0.1:8787/mcp
# Gemini CLI
gemini mcp add --transport http --scope user garminctl http://127.0.0.1:8787/mcp
```

Antigravity reads `~/.gemini/config/mcp_config.json`; merge this entry into it:

```json
{"mcpServers":{"garminctl":{"serverUrl":"http://127.0.0.1:8787/mcp"}}}
```

In another assistant, add `http://127.0.0.1:8787/mcp` as an MCP server of the
type "Streamable HTTP".

The endpoint is available while the server runs. A client inside WSL that
connects to the app on Windows needs access to Windows's localhost, for example
through mirrored networking.

### Check the connection

1. Ask the assistant to call `watch_info`.
2. Ask it to call `watch_list_files` with `path: "GARMIN/Activity"`.
3. In **AI & MCP**, check that the watch is the right one and that both calls
   show **Success**.

### What the AI & MCP tab records

The tab shows the names and versions that clients report, open sessions, the
time of the last request, and each call's status and duration. It keeps up to
100 sessions and 100 calls in memory, without arguments or results. An open
session can be idle; it ends when the client closes it or after 30 minutes
without activity.

## Stdio connection

`garminctl mcp` runs a separate server on standard input and output. Add the
installed CLI to the client's MCP settings, for example:

```json
{"mcpServers":{"garmin":{"command":"garminctl","args":["mcp"]}}}
```

- Use the absolute path of the executable if the client does not inherit your
  `PATH`.
- Global flags go before `mcp`: `-device ID` or `-root DIR`. `-tools` and
  `-read-only` go after it; see [Choose the tools](#choose-the-tools).
- A stdio server opens its own watch connection, and its sessions do not
  appear in **AI & MCP**. Use HTTP to share the connection of a running app.

## Choose the tools

`garminctl serve`, `garminctl mcp` and the desktop app take two options that
limit what an assistant gets:

- `-tools LIST` offers only the tools of the named features, comma-separated:
  `activities`, `apps`, `connect`, `health`, `music`, `navigation`, `settings`,
  `store`, `updates`, `upkeep`, `watch`, `workouts`. The default is every feature.
- `-read-only` leaves out every tool that changes the watch or Garmin Connect.

```sh
garminctl mcp -tools settings,workouts
garminctl serve -read-only
```

The server's instructions and prompts mention only the tools that are on. The
options limit MCP only: the web UI and the HTTP API of the same `serve`
process can still change the watch. A desktop window reuses a running server
only when it was started with the same options.

## Tools

"Changes" marks tools that write to the watch or to Garmin Connect. "Sign-in"
marks tools that need Garmin Connect. Tools marked "Works without a watch"
run with the watch unplugged. The others need it connected, unless the
description says otherwise.

| Tool | What it does | Changes | Sign-in |
| --- | --- | --- | --- |
| `watch_info` | Model, unit ID, software, app count and storage, and what waits in `GARMIN/NewFiles` for the unplug: each file, what it changes and whether garminctl or Garmin Connect made it. | | |
| `watch_list_files` | List a directory on the watch. | | |
| `watch_decode_fit` | Decode a FIT file; `message` picks one kind of message, `offset` and `limit` read up to 400 at a time. | | |
| `watch_delete_file` | Delete one file, never a folder. Without `confirm` it only names the file. There is no undo. | Yes | |
| `watch_backup` | Copy the watch's files into a new folder on the computer, without music by default. | | |
| `watch_settings` | Read watch settings with values, options and notes; `find` searches them. | | |
| `watch_data_screens` | The data screens of each activity: fields, order and whether a page is on; `find` picks activities. | | |
| `watch_settings_schema` | List the fields of a settings message with units and options: the documented ones and those garminctl knows, with their confidence. Works without a watch. | | |
| `watch_set_settings` | Queue settings changes; they apply after you unplug the watch. With `dryRun`, only shows the changes and current values. | Yes | |
| `watch_settings_verify` | After the watch was unplugged and connected again, check that it took the queued changes. | | |
| `watch_settings_snapshot` | Save the watch's settings files on the computer. | | |
| `watch_settings_diff` | Compare two snapshots, which needs no watch, or a snapshot with the watch now. | | |
| `watch_apps` | List installed apps, watch faces, glances and activities, with visibility and favourites, and the changes that wait for the unplug. | | |
| `watch_app_settings` | Read a Connect IQ app's settings. | | |
| `watch_app_settings_schema` | Labels, options and ranges of an app's settings, from the store. | | |
| `watch_set_app_settings` | Save app settings to the watch at once; returns the changed ones. | Yes | |
| `watch_set_app_hidden` | Queue hiding or showing an app; applies after you unplug. | Yes | |
| `watch_arrange_apps` | Queue a new order and favourites for activities, glances or apps; adds up with other queued app-list changes and applies after you unplug. | Yes | |
| `watch_cancel_app_changes` | Drop the app-list changes that wait for the unplug. Without `confirm` it only lists them. | Yes | |
| `watch_remove_app` | Delete an app with its settings and data. Without `confirm` it only names the app. | Yes | |
| `watch_install_app` | Copy a `.prg` file to the watch; it installs the app after you unplug. | Yes | |
| `watch_check_updates` | Check for watch software and app updates. Installs nothing. | | |
| `watch_install_update` | Download, verify and write one software update; the watch installs it after you unplug. | Yes | |
| `watch_remove_update_file` | Delete an offered update's file that stayed on the watch after an unplug. Never touches the main Garmin folder, `Garmin/SID` or `Garmin/GPS`. Without `confirm` it only names the file. | Yes | |
| `watch_software` | List the installed software parts and versions. | | |
| `cloud_status` | Sign-in and account status. Works without a watch. | | |
| `cloud_sync` | Upload recordings, then download queued files to the watch. | Yes | Yes |
| `cloud_settings` | Read the watch settings saved in Connect. | | Yes |
| `cloud_set_settings` | Change Connect settings and fetch the file Connect generates. | Yes | Yes |
| `cloud_messages` | List what Connect has queued for the watch. | | Yes |
| `cloud_sync_status` | Log, result and error of the running or last sync. Works without a watch. | | |
| `store_search` | Search the Connect IQ store for apps that fit the watch. Works without a watch: the apps are then for any watch, and `watchError` says why. | | |
| `store_app` | App details, permissions and reviews. Works without a watch; whether the app is installed is then unknown. | | |
| `activities_list` | List recorded activities from the watch; `from` and `to` limit the days. | | |
| `activity_detail` | One activity with its laps and strength sets; `points` adds the track. | | |
| `activity_export` | Write every record of one activity as GPX, TCX or CSV to a file on the computer and return its path. | | |
| `health_daily` | Daily health: steps, heart rate, stress, sleep, calories. Works without a watch. | | Yes |
| `health_history` | Up to a year of daily health. Works without a watch. | | Yes |
| `health_extras` | VO2 max, fitness age and heart rate variability; `parts` asks for records, badges or a year of weigh-ins. Works without a watch. | | Yes |
| `health_day` | One day: lowest, highest and average heart rate, stress and body battery, SpO2, respiration, steps, sleep stages and water; `samples` adds the series of a measure. Works without a watch. | | Yes |
| `health_log_weight` | Add a weigh-in to Connect. Works without a watch. | Yes | Yes |
| `health_delete_weight` | Delete a weight entry from Connect. Without `confirm` it lists the day's entries. Works without a watch. | Yes | Yes |
| `health_log_hydration` | Add water to a day's intake; a negative amount takes it away. Works without a watch. | Yes | Yes |
| `health_goals` | Connect goals that are active, future or past. Works without a watch. | | Yes |
| `health_challenges` | Badge, ad hoc and virtual challenges. Works without a watch. | | Yes |
| `connect_activities` | Activities stored in Connect, including ones the watch has deleted; filter by days, type or name. Works without a watch. | | Yes |
| `connect_activity` | One Connect activity with training effect, load, effort, feel, laps, heart rate zones, weather, strength sets and gear. Works without a watch. | | Yes |
| `connect_activity_update` | Change an activity's name, description, type, effort (1-10) or feel. Works without a watch. | Yes | Yes |
| `connect_activity_sets` | Replace the strength sets of an activity. Works without a watch. | Yes | Yes |
| `connect_activity_delete` | Delete an activity from Connect. Without `confirm` it only names the activity. The watch's file is not touched. Works without a watch. | Yes | Yes |
| `connect_import` | Import a FIT, GPX or TCX file that did not come from the watch. Works without a watch. | Yes | Yes |
| `gear_list` | Gear with total distance, activity count and retirement distance. Works without a watch. | | Yes |
| `gear_link` | Add gear to an activity, or remove it with `unlink`. Works without a watch. | Yes | Yes |
| `activity_history` | Every activity garminctl has seen: files on the watch, summaries kept on this computer, and with `connect` Connect's list. Returns the newest 30 unless `limit` says otherwise. Works without a watch. | | With `connect` |
| `activity_compare` | Compare 2 to 5 activities: time, distance, pace, heart rate and ascent, with the spread of each. Works without a watch. | | With `connect:ID` |
| `activity_similar` | Activities of the same sport whose distance and duration are within 20 % and ascent within 30 %. Works without a watch. | | With `connect` |
| `training_volume` | Count, time, distance, ascent and calories per ISO week, month or date range, per sport, with the change from the period before. Works without a watch. | | With `connect` |
| `training_load` | Fitness, fatigue and form per day from heart-rate training stress (hrTSS). Works without a watch. | | For resting heart rate |
| `activity_effort` | Cardiac drift and climbs of one watch activity, from every record. | | |
| `strength_progress` | Sets, reps, top and working weight, estimated one-rep max and the next weight to try, per exercise. Works without a watch. | | With `connect` |
| `workouts_list` | List Connect workouts. Works without a watch. | | Yes |
| `workout_create` | Create a workout in Connect and send it to the watch, or write it to the watch only. Without a watch it is saved in Connect; `sendError` says why the delivery failed. | Yes | Unless local |
| `workout_send` | Send a Connect workout to the watch. | Yes | Yes |
| `workout_preview` | Check a workout for Garmin Connect without creating it: its steps with the times and distances as garminctl reads them, the estimated time and the exercises the watch shows. Works without a watch. | | |
| `workout_delete` | Delete a Connect workout. Without `confirm` it only names the workout. Works without a watch. | Yes | Yes |
| `workout_get` | Read one Connect workout in the form `workout_update` takes: name, sport, description and steps. `leftOut` names what that form cannot hold, such as a power zone. Works without a watch. | | Yes |
| `workout_update` | Replace a Connect workout with a new spec under the same id. Works without a watch. | Yes | Yes |
| `workout_calendar` | List the Connect calendar of a month or a Monday-to-Sunday week. Works without a watch. | | Yes |
| `workout_schedule` | Put a workout on a calendar day; a workout already on that day is not added again. Works without a watch. | Yes | Yes |
| `workout_reschedule` | Move a calendar entry to another day. Works without a watch. | Yes | Yes |
| `workout_unschedule` | Remove a calendar entry; the workout stays. Without `confirm` it only describes the entry. Works without a watch. | Yes | Yes |
| `workout_send_scheduled` | Queue the scheduled workouts in Connect; `cloud_sync` downloads them. Works without a watch. | Yes | Yes |
| `training_plans` | List the training plans active on a day. Works without a watch. | | Yes |
| `training_plan_tasks` | List the workouts of a training plan. Works without a watch. | | Yes |
| `training_plan_search` | Browse Connect's catalogue of training plans. Works without a watch. | | Yes |
| `training_plan_schedule` | Start a catalogue plan on a day. garminctl never repeats this request on its own. Works without a watch. | Yes | Yes |
| `training_plan_remove` | Remove a scheduled training plan from the calendar. Without `confirm` it only names the plan. Works without a watch. | Yes | Yes |
| `workout_exercises` | Find exercise ids for workout steps by id, title or primary muscle; the watch titles the step with the exercise. Returns up to 100 matches per call, with `offset` for the rest. Works without a watch. | | |
| `music_list` | List audio files, playlists and streaming-app cache sizes. | | |
| `music_playlist` | Write a playlist from tracks already on the watch. | Yes | |
| `music_add` | Copy an audio file to the watch. | Yes | |
| `music_remove` | Delete a track or playlist. Without `confirm` it only names the file. | Yes | |
| `navigation_list` | GPX files waiting for the watch, courses and saved-locations files with location names; a warning when the watch takes no courses. | | |
| `navigation_send_gpx` | Copy a GPX file to the watch; a watch may ignore it. | Yes | |
| `navigation_send_course` | Turn the track or route of a GPX file into a course file on the watch. | Yes | |
| `navigation_send_places` | Turn the waypoints of a GPX file into a saved-locations file that asks the watch to add them to its own. | Yes | |
| `navigation_remove` | Delete a listed GPX file, course or saved-locations file. Without `confirm` it only names the file. | Yes | |
| `watch_crash_reports` | The watch's error log with time, cause and software version, and the files in `Garmin/Debug`. Unit IDs and backtraces are left out. | | |
| `watch_storage` | Space by kind of file, capacity, free space and memory dumps. | | |
| `watch_free_space` | Copy old memory dumps to the computer, then delete them from the watch. The newest stays. Without `confirm` it only lists them. | Yes | |
| `satellite_data` | Which satellite prediction file the watch holds, the age of a GPE file and whether it can be refreshed. | | |
| `satellite_data_update` | Download satellite prediction data from Garmin and write it over the watch's file. | Yes | |

### Deleting

`watch_delete_file`, `watch_remove_app`, `music_remove`, `navigation_remove`, `workout_delete`,
`workout_unschedule`, `training_plan_remove`, `watch_free_space`,
`watch_remove_update_file`, `watch_cancel_app_changes`, `connect_activity_delete` and
`health_delete_weight` are marked destructive. Called without `confirm`, they only describe what they
would delete; the server's instructions tell the assistant to ask you and call
again with `confirm=true`. Primary firmware installed with
`watch_install_update` restarts the watch; the assistant is told to ask you
first.

### Files

- `music_add`, `navigation_send_gpx`, `navigation_send_course`, `navigation_send_places`, `watch_install_app` and `connect_import` take the file as standard base64 in
  `data`, up to 32 MB, or 25 MiB for a GPX file sent to the watch. They never read a path on the computer. Use the
  [web UI](web-ui.md) for larger files.
- `watch_backup`, `watch_settings_snapshot`, `activity_export` and
  `watch_free_space` write only into folders that garminctl chooses in its
  cache: `garminctl/backups`, `garminctl/settings`, `garminctl/exports` and
  `garminctl/dumps` under `%LOCALAPPDATA%` on
  Windows or `~/.cache` on Linux. `watch_backup` returns the folder it
  created and `activity_export` the file. An export never replaces a file;
  a second export of the same activity gets `_2`, `_3` and so on.
- No tool writes a file at a path the assistant chooses, and none overwrites or
  deletes `GARMIN/Settings/Settings.fit`, `GARMIN/GarminDevice.xml`,
  `GARMIN/Device.fit` or `GARMIN/Apps/OUT.BIN`; settings changes go through
  `GARMIN/NewFiles`.

### Training analysis

The analysis tools work on the activity history. garminctl keeps the summary
of every activity it has decoded, so an activity stays in the history after
the watch deletes its file; `connect` adds Connect's list, and an activity
found in both appears once, under the watch's name for the sport.

Without the watch the tools use the kept summaries and, when you are signed in,
Connect's list, also without `connect`. `basedOn` names what an answer used, and
the newest activity among the kept summaries. Only drift, climbs and the watch's own
sets need the file on the watch.

`strength_progress` with `connect`, or without the watch, reads the sets of the 20
newest workouts as edited in Connect and counts the older ones in `notRead`. An
answer that could not use everything says so: `pending` counts watch files not
decoded yet, and `errors` names why the watch was not read and what Garmin Connect did
not give.

`training_load` is garminctl's estimate: hrTSS = hours × IF² × 100 with
IF = (average HR − resting HR) / (threshold HR − resting HR); fitness and
fatigue are 42- and 7-day exponential averages and form is their difference.
Resting heart rate defaults to the last 7 days in Connect, maximum heart rate
to the highest in an activity and threshold to 90 % of the maximum. It is on
a different scale from Garmin's own training load. The next weight that
`strength_progress` suggests adds 1.25 kg, or 2.5 kg from 40 kg, once every
working set of the last session reached 8 reps.

### Large results

A read-only tool refuses a result larger than 80 KB, about 20,000 tokens,
and says how to ask for less: for example `message` or `find` for
`watch_settings`, or fewer days for `health_history`. Tools that change
something always return their result.

### Prompts and resources

| Prompt | What it does |
| --- | --- |
| `change_watch_setting` | Needs `request`, what to change. Find a setting, preview the change with `dryRun`, apply it and check it after you unplug. |
| `build_workout` | Needs `description`, the workout in your words. Write the steps, find exercises, preview, create the workout and send it to the watch. |
| `training_review` | Review the last weeks: volume, load and what to change. |
| `readiness_check` | Decide how hard to train today from sleep, HRV, body battery and load. |
| `activity_deep_dive` | One activity in depth: laps, heart rate, drift, climbs and similar sessions. |
| `compare_recent` | Compare the latest activities of one sport. |
| `health_summary` | Trends of sleep, resting heart rate, stress, body battery and weight. |

| Resource | Content |
| --- | --- |
| `garminctl://watch/summary` | The same summary as `watch_info`. |
| `garminctl://health/today` | Today's health: one day of `health_daily`. Needs sign-in, but no watch. |

### For client developers

Every tool describes its input and output and carries read-only, destructive
and open-world hints. List results are objects with keys such as `entries`,
`rows` or `apps`.

MCP has no tool for installing apps from the store or updating garminctl
itself. Store apps arrive through `cloud_sync`.

Sources: [tool schemas](../internal/containers) (each feature's `ui/mcp`),
[server instructions](../internal/ship/mcpserver/server.go),
[HTTP sessions](../internal/ship/mcpx/http.go).
