import { $, isBelowList, state, unsaved } from './page.js';
import { appAddress, findApp, navigate, parseRoute, setRoute, storeParams } from './routes.js';
import { updateActionBar } from './actionbar.js';
import { applySettings, loadSettings, renderSettings } from './settings.js';
import { applyAppChanges, loadApps, renderAppSettings, renderPreview, selectApp } from './apps.js';
import { loadInstalled } from './installed.js';
import { loadFiles } from './files.js';
import { loadUpdates } from './updates.js';
import { loadHealth } from './health.js';
import { hideActivity, markActivity, showActivity } from './activities.js';
import { mayLeaveActivity, showConnectActivity, showSource } from './connectactivities.js';
import { loadWorkouts } from './workouts.js';
import { loadMusic } from './music.js';
import { loadNavigation } from './navigation.js';
import { loadStore, showStoreApp } from './store.js';
import { applyCloudChanges, loadCloud, renderCloudSettings } from './cloud.js';
import { showServerVersion } from './application.js';
import { loadMCP } from './mcp.js';

// These have something to show without the watch too.
const tabsWithoutWatch = new Set(['cloud', 'store', 'health', 'training']);
export function showTab(tab, fromRoute) {
  state.tab = tab;
  for (const x of document.querySelectorAll('.nav-item[data-tab]')) {
    x.classList.toggle('active', x.dataset.tab === tab);
    x.setAttribute('aria-current', x.dataset.tab === tab ? 'page' : 'false');
  }
  document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.id === 'tab-' + tab));
  if (!fromRoute) { const [item, params] = tabRoute(tab); setRoute(tab, item, params); }
  if (state.connected || tabsWithoutWatch.has(tab)) loadTab(tab);
  if (tab === 'application') showServerVersion();
  if (tab === 'ai') loadMCP();
  updateActionBar();
}
function loadTab(tab) {
  if (tab === 'settings' && !state.rows.length) loadSettings();
  if (tab === 'apps' && !$('#apps-list').querySelector('.app-item')) loadApps();
  if (tab === 'installed') loadInstalled();
  if (tab === 'files') loadFiles(state.path, state.decodePath);
  if (tab === 'updates' && !state.updates.checkedAt) loadUpdates();
  if (tab === 'cloud') loadCloud();
  if (tab === 'store' && !state.store.loaded) loadStore();
  if (tab === 'health') { loadHealth(); showSource(state.health.source); }
  if (tab === 'training') loadWorkouts();
  if (tab === 'music') loadMusic();
  if (tab === 'navigation') loadNavigation();
}

function tabRoute(tab) {
  if (tab === 'apps') return [state.app ? appAddress(state.app) : ''];
  if (tab === 'store') return [state.store.selected || '', storeParams()];
  if (tab === 'health') return [state.health.selAct || ''];
  if (tab === 'files') return [state.decodePath || state.path, state.decodePath ? new URLSearchParams({ view: 'decode' }) : null];
  return [''];
}
// Loaders resolve route items whose data has not arrived yet.
let routeTurn = 0;
export async function applyRoute() {
  const turn = ++routeTurn;
  const r = parseRoute();
  if (r.tab === 'apps' && r.item && $('#apps-list .app-item')) {
    const a = findApp(r.item);
    if (a && !await selectApp(a, true)) return;
    if (turn !== routeTurn) return;
  }
  if (r.tab === 'health' && !await openActivity(r.item, () => turn !== routeTurn)) return;
  if (r.tab === 'files') {
    state.decodePath = r.params.get('view') === 'decode' ? r.item : '';
    state.path = state.decodePath ? r.item.slice(0, Math.max(0, r.item.lastIndexOf('/'))) : r.item;
  }
  if (r.tab === 'store') {
    const q = r.params.get('q') || '';
    if (q !== state.store.q) { state.store.q = q; $('#store-q').value = q; state.store.loaded = false; } // showTab searches
    if (r.item && r.item !== state.store.selected) showStoreApp(r.item);
    else if (!r.item) { state.store.selected = null; $('#store-detail').hidden = true; document.querySelectorAll('.store-card').forEach((c) => c.classList.remove('active')); }
  }
  showTab(r.tab, true);
}

let drawing = null; // ends when the activity that was opened last is on the page
async function openActivity(item, late) {
  const open = state.health.selAct || '';
  if (item !== open) {
    const leave = await mayLeaveActivity();
    if (late()) return false;
    if (!leave) { navigate('health', open, null, true); return false; }
  }
  const connect = item.startsWith('connect:');
  state.health.selAct = item || null;
  if (item) state.health.source = connect ? 'connect' : 'watch';
  if (item && item === state.health.shown) markActivity(); // it stays as it is: a form may be open in it
  else if (connect) drawing = showConnectActivity(item.slice(8));
  else if (item && state.connected) drawing = showActivity(item);
  else { hideActivity(); markActivity(); }
  return true;
}
// An activity opens beside or below its list, which can be out of sight of the link that was clicked.
async function bringActivity(address) {
  const open = () => state.tab === 'health' && state.health.selAct && location.pathname === address, box = $('#act-detail');
  if (!open()) return;
  box.scrollIntoView();
  await drawing;
  if (!open()) return;
  box.scrollIntoView(); // the page is longer now
  box.focus({ preventScroll: true });
}

export function start() {
  document.querySelectorAll('.nav-item[data-tab]').forEach((b) => b.addEventListener('click', () => showTab(b.dataset.tab)));
  window.addEventListener('popstate', applyRoute);
  // A link to another place of the page opens it here; with a modifier key the browser opens a new tab.
  window.addEventListener('click', async (ev) => {
    const a = ev.target.closest('a[href^="/"]');
    if (!a || a.pathname.startsWith('/api/') || ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.altKey) return;
    ev.preventDefault();
    const address = a.pathname + a.search;
    if (address !== location.pathname + location.search) history.pushState(null, '', address);
    await applyRoute();
    if (!a.closest('.acts') || isBelowList($('#act-detail'))) bringActivity(a.pathname);
  });
  window.addEventListener('reload-tab', () => loadTab(state.tab));
  // Ask before reloading or closing with unsaved edits.
  window.addEventListener('beforeunload', (ev) => {
    if (unsaved()) { ev.preventDefault(); ev.returnValue = true; }
  });

  if ('launchQueue' in window) {
    window.launchQueue.setConsumer((params) => {
      if (!params.targetURL) return;
      const u = new URL(params.targetURL);
      if (u.origin !== location.origin || (u.pathname === '/' && !u.search)) return;
      const p = u.pathname + u.search;
      if (p === location.pathname + location.search) return;
      history.pushState(null, '', p);
      applyRoute();
    });
  }

  $('#btn-discard').onclick = () => {
    if (state.tab === 'apps') { state.appPending.clear(); renderAppSettings(); renderPreview(); } else if (state.tab === 'cloud') { state.cloudPending.clear(); renderCloudSettings(); } else { state.pending.clear(); renderSettings(); }
    updateActionBar();
  };
  $('#btn-review').onclick = () => (state.tab === 'apps' ? applyAppChanges() : state.tab === 'cloud' ? applyCloudChanges() : applySettings());
}
