// Importing a module of the page does nothing; the parts start here.
import * as dialog from './dialog.js';
import * as tabs from './tabs.js';
import * as overview from './overview.js';
import * as connection from './connection.js';
import * as settings from './settings.js';
import * as snapshots from './snapshots.js';
import * as upkeep from './upkeep.js';
import * as apps from './apps.js';
import * as files from './files.js';
import * as updates from './updates.js';
import * as health from './health.js';
import * as goals from './goals.js';
import * as activities from './activities.js';
import * as connectactivities from './connectactivities.js';
import * as workouts from './workouts.js';
import * as installed from './installed.js';
import * as music from './music.js';
import * as navigation from './navigation.js';
import * as store from './store.js';
import * as cloud from './cloud.js';
import * as mcp from './mcp.js';

for (const part of [dialog, tabs, overview, connection, settings, snapshots, upkeep, apps, files, updates, health, goals, activities, connectactivities, workouts, installed, music, navigation, store, cloud, mcp]) part.start();
tabs.applyRoute();
connection.pollStatus();
