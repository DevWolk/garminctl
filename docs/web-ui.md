# Web UI

The web UI is garminctl's interface in a browser. The
[desktop app](desktop.md) shows the same interface in its own window.

## Open it

1. Run the server:

   ```sh
   garminctl serve
   ```

2. Open `http://127.0.0.1:8787`.
3. Connect the watch by USB. The server detects it. **Connect watch** opens it
   by hand, and **Reload** rereads the watch. **Disconnect** lets go of it, so
   another program can use it: until you choose **Connect watch** again, this
   server does not open it, for an assistant either. While automatic sync is on,
   the server opens the watch by itself and the button is not shown.

To read a directory copy instead of a watch, or to change the address, see the
[server options](cli.md#servers).

## Change something

1. In **Watch settings**, **App settings** or the settings in **Garmin
   Connect**, edit the values.
2. Choose **Review and apply**. A dialog lists the changes; confirm it to save
   them. **Discard** drops them.
3. Unplug the watch. Watch settings and app-list changes take effect then;
   Connect IQ app settings are saved at once. See
   [when changes take effect](cli.md#when-changes-take-effect).

Edits that you have not saved with **Review and apply** are kept only in the
page. **Reload** asks before it drops them, and keeps them if the watch cannot
be reread. **Disconnect** asks too. Unplugging the watch or stopping the server
drops the edits of watch and app settings.

Settings that Garmin does not document are shown as they are. One whose value has
a name has a **Change** button, which offers all named values.

## Tabs

| Tab | What you can do |
| --- | --- |
| Overview | See the connected watch, storage, what waits for the unplug with [what it changes](cli.md#files-and-watch-information), today's health data, recent activities, and a watch-face preview when one is available. |
| Watch settings | Filter the grouped fields, edit values, and review the changes before applying them. See whether the watch took the saved changes, and compare two snapshots of its settings files. |
| App settings | Edit Connect IQ app settings with the labels from the store. The Easy+ watch face has a live preview. |
| Apps & glances | Browse what is installed, hide, show and reorder entries, mark favourites, remove Connect IQ apps, open their settings or store pages, and see pending changes. |
| Health & activities | View the activities on the watch with GPS maps and charts, and download them as GPX, TCX or CSV. Find the activities kept in Garmin Connect, change their name, type, effort, strength sets and gear, delete them, and import a file as a new one. View daily and intraday health, records, badges, goals, challenges, gear and weight history, log or delete a weigh-in, and add water. |
| Navigation | Send a GPX file to the watch as a course, as saved places or unchanged. See, download and delete its courses, its saved places and the GPX files that wait for the unplug. |
| Workouts | Preview a workout written as JSON, save it and send it through Garmin Connect, write it straight to the watch, or send and delete Connect workouts. |
| Music | Upload and delete audio, create playlists, and see how much streaming apps have cached. |
| Store | Browse Connect IQ listings, details, permissions and reviews, filtered for the connected watch. |
| Updates | Check for and install watch software and data, compare app versions, sideload `.PRG` files, update the satellite data, and list installed components. |
| Application | See the version of the server, in the desktop app also of the window, and a link to GitHub Releases. See [updating garminctl](updating.md). |
| Garmin Connect | Sign in, sync, see queued files, and edit the settings that Connect manages. |
| Files | Browse, upload, download and delete files; decode FIT files and download the result as JSON. See what takes the space, delete old memory dumps, and see the crashes the watch recorded. |
| AI & MCP | Copy the connection instructions for an assistant and see its sessions and tool calls. |

Below the tabs, **Garmin online** links to Garmin's own websites.

- The activities on the watch come from its files. Those in Garmin Connect, daily
  health, records, badges, goals, challenges, gear and weight need
  [Garmin Connect sign-in](cloud-sync.md), but no watch.
- **Workouts**, **Store** and **Garmin Connect** also work while the watch is
  unplugged. A workout is then saved in Garmin Connect; send it to the watch later.
- Lists can be filtered and sorted. A decoded FIT file is grouped by message
  name, and large groups are split into pages.
- The address keeps the open tab and item, such as `/files/GARMIN/Apps` or
  `/store?q=solar`. Reload, Back and pasted links return to that view.
- Links to other websites open in a new browser tab, or in the default browser
  from the desktop app.

## Security

The server has no login. By default it listens on `127.0.0.1`, which only this
computer can reach.

- Programs on this computer can call the server.
- Other websites cannot. The server rejects requests whose host name is
  unexpected, and requests that a page from another site started.
- Do not start the server on another address unless you trust everyone who can
  reach it: they could change the watch and use your Garmin Connect sign-in.

The exact checks are in the [HTTP API reference](http-api.md#access-rules).

## Install it as a browser app

A browser that supports installed web apps can install garminctl from the
address bar or the browser menu. The server must be running when the browser
app opens. On Windows, `garminctl autostart on` starts the server when you log
in; see [start the server when you log in to Windows](cloud-sync.md#start-the-server-when-you-log-in-to-windows).

Sources: [interface](../internal/ship/web/ui/index.html),
[page routes](../internal/ship/web/server.go),
[request checks](../internal/ship/httpx/security.go).
