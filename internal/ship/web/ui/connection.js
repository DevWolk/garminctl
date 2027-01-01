import { $, api, setConn, state, toast } from './page.js';
import { reloadTab } from './routes.js';
import { updateActionBar } from './actionbar.js';
import { forgetNewFiles, loadNewFiles } from './pending.js';
import { forgetRecentActs, renderOverview } from './overview.js';
import { forgetWatchSections, readOpenWatchSections } from './sections.js';
import { forgetNavigation } from './navigation.js';
import { forgetActivities } from './activities.js';
import { forgetFiles } from './files.js';
import { forgetMusic } from './music.js';
import { forgetSatellite } from './upkeep.js';
import { healthChanged } from './health.js';
import { storeConnectionChanged } from './store.js';
import { loadCloud } from './cloud.js';
import { confirmDialog } from './dialog.js';

// watchConnected shows the watch of an answer and fills the open tab.
function watchConnected({ connection, summary }) {
  followConnection(connection);
  state.connected = true; state.summary = summary;
  storeConnectionChanged();
  setConn('ok', 'Connected');
  $('#devname').textContent = summary.model;
  $('#btn-connect').textContent = 'Reconnect';
  renderOverview(summary);
  loadNewFiles();
  reloadTab();
  readOpenWatchSections();
}
export async function connect() {
  setConn('busy', 'Connecting…');
  $('#btn-connect').disabled = true;
  try {
    watchConnected(await api('POST', '/api/connect'));
  } catch (e) {
    const wasConnected = state.connected;
    state.connected = false;
    if (wasConnected) storeConnectionChanged();
    setConn('bad', 'Not connected');
    toast('Could not connect: ' + e.message, 'bad');
  } finally { $('#btn-connect').disabled = false; }
}
// Follow connection and sync events from the USB watcher.
let autoSeen = Date.now();
let asking = false;
let unanswered = 0; // status requests in a row without an answer
const serverGone = () => unanswered >= 2; // one alone can fail when the network of the computer changes
export async function pollStatus() {
  if (asking) return; // requests that wait together for a busy watch would fail together
  asking = true;
  let st;
  try {
    // The status waits for a busy watch. Whether a server that was gone is back is asked of
    // the server alone. A request to one that is gone can hang for minutes and miss that it is
    // back, so it ends before the next one is due.
    if (serverGone()) { await api('GET', '/api/server', undefined, false, AbortSignal.timeout(5000)); setConn('busy', 'Connecting…'); }
    st = await api('GET', '/api/status');
  } catch (e) {
    if (!e.status || e.status === 502) { // the desktop window answers 502 when it cannot reach the server
      unanswered++;
      if (serverGone()) setConn('bad', 'The garminctl server does not answer. Start it again.');
      return;
    }
    st = { connected: state.connected && !serverGone(), connection: state.connection }; // an error says nothing new about the watch
  } finally { asking = false; }
  if (st.auto) state.autoSync = st.auto.enabled;
  for (const ev of (st.auto && st.auto.events) || []) {
    const t = new Date(ev.at).getTime();
    if (t <= autoSeen) continue;
    autoSeen = t;
    toast(ev.text, ev.kind === 'error' ? 'bad' : ev.kind === 'unplugged' ? 'warn' : 'ok');
    // What came of a plug-in. A part of it that failed does not take back the files of the rest.
    if (['synced', 'error'].includes(ev.kind)) { healthChanged(); loadNewFiles(); if (state.tab === 'cloud') loadCloud(); }
  }
  if (st.connected && (!state.connected || st.connection !== state.connection || serverGone())) {
    watchConnected(st);
  } else if (!st.connected && (state.connected || serverGone())) {
    watchGone(serverGone() ? 'Not connected' : 'Unplugged');
  }
  serverAnswered();
}
// A server that was started again can have another account.
function serverAnswered() {
  if (serverGone()) healthChanged();
  unanswered = 0;
}
function watchGone(text) {
  state.connected = false; state.connection = null; setConn('bad', text);
  storeConnectionChanged();
  dropWatchData();
}
// Disconnect lets go of the watch, so another program can use it. What the page reads by
// itself leaves the watch alone then; something that the user starts opens it again.
async function disconnect() {
  if ((state.pending.size || state.appPending.size) && !await confirmDialog({ title: 'Discard unsaved changes?', body: '<p>Unsaved watch and app settings changes are lost when the watch is disconnected.</p>', ok: 'Discard and disconnect' })) return;
  try { await api('POST', '/api/disconnect'); } catch (e) { toast('Could not disconnect: ' + e.message, 'bad'); return; }
  state.pending.clear(); state.appPending.clear();
  watchGone('Disconnected');
}
// Forget the watch's settings and apps with their unsaved edits and empty both
// panels, so the next visit reads them again instead of editing a stale copy.
export function resetWatchData() {
  state.epoch++;
  state.rows = []; state.apps = []; state.pending.clear(); state.appPending.clear(); state.app = null;
  Object.assign(state.updates, { software: null, apps: null, inventory: null, checkedAt: null });
  $('#badge-updates').hidden = true;
  $('#updates-status').textContent = '';
  for (const id of ['#sw-list', '#app-updates']) $(id).innerHTML = '<li class="muted">Connect the watch to check for updates.</li>';
  $('#sw-inventory').innerHTML = '<span class="muted">Connect the watch to list its software.</span>';
  $('#sw-inventory-more').hidden = true;
  $('#settings-groups').innerHTML = '<p class="muted">Connect the watch to load settings.</p>';
  for (const forget of [forgetWatchSections, forgetNewFiles, forgetRecentActs, forgetNavigation, forgetActivities, forgetFiles, forgetMusic, forgetSatellite]) forget();
  $('#apps-list').innerHTML = '<p class="muted">Connect the watch to list apps.</p>';
  $('#inst-table tbody').innerHTML = '<tr><td colspan="6" class="muted">Connect the watch to list apps.</td></tr>';
  $('#inst-status').textContent = '';
  $('#app-title').textContent = 'Select an app';
  $('#app-hint').textContent = 'Choose an installed app to edit its settings.';
  for (const id of ['#app-store', '#app-filter', '#app-remove', '#app-notice', '#face-preview']) $(id).hidden = true;
  $('#app-groups').replaceChildren();
  if (state.preview.timer) { clearInterval(state.preview.timer); state.preview.timer = null; }
  updateActionBar();
}
// Drop them because the watch went away, and say so when edits are lost.
function dropWatchData() {
  const lost = state.pending.size + state.appPending.size;
  resetWatchData();
  if (lost) toast('Unsaved watch and app settings changes were discarded: the watch disconnected.', 'warn');
}
// A new connection can be another watch, or this one after it applied changes. A server
// that was started again counts its connections from 1 again. After watchGone there is
// nothing to drop, and what was done on the page since then stays.
function followConnection(connection) {
  if (state.connection && (state.connection !== connection || serverGone())) dropWatchData();
  state.connection = connection;
  serverAnswered();
}
// Reload rereads the watch. It asks before dropping unsaved watch and app edits
// and keeps them when the watch cannot be reread.
export async function refreshFromWatch() {
  if (!state.connected) return connect();
  if ((state.pending.size || state.appPending.size) && !await confirmDialog({ title: 'Discard unsaved changes?', body: '<p>Reload rereads the watch. Unsaved watch and app settings changes will be lost.</p>', ok: 'Discard and reload' })) return;
  let status;
  try { await api('POST', '/api/refresh'); status = await api('GET', '/api/status?connect=1'); } catch (e) { toast('Could not reload from the watch: ' + e.message, 'bad'); return; }
  resetWatchData();
  watchConnected(status);
  toast('Reloaded from the watch');
}

export function start() {
  setInterval(pollStatus, 7000);
  $('#btn-connect').onclick = connect;
  $('#btn-refresh').onclick = refreshFromWatch;
  $('#btn-disconnect').onclick = disconnect;
}
