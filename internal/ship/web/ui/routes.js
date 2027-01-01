import { state } from './page.js';

// Paths preserve the selected tab and item; query parameters preserve store searches.
// Preferences use localStorage; unsaved edits stay in memory.
const isTab = (tab) => [...document.querySelectorAll('.nav-item[data-tab]')].some((b) => b.dataset.tab === tab);
export function parseRoute() {
  const [tab, ...rest] = location.pathname.replace(/^\//, '').split('/');
  let item = rest.join('/');
  try { item = decodeURIComponent(item); } catch (e) { item = ''; }
  return { tab: isTab(tab) ? tab : 'overview', item, params: new URLSearchParams(location.search) };
}
export function routePath(tab, item, params) {
  let p = '/' + tab;
  if (item) p += '/' + item.replace(/[%#?\s\\]/g, encodeURIComponent);
  const q = params ? params.toString() : '';
  if (q) p += '?' + q;
  return p === '/overview' ? '/' : p;
}
// Replace history for searches and default selections; push it for navigation.
export function setRoute(tab, item, params, replace) {
  const p = routePath(tab, item, params);
  if (p === location.pathname + location.search) return;
  history[replace ? 'replaceState' : 'pushState'](null, '', p);
}
export function storeParams() { const p = new URLSearchParams(); if (state.store.q) p.set('q', state.store.q); return p; }
// The listener in tabs.js shows what the address names, as after Back and Forward.
export function navigate(tab, item, params, replace) { setRoute(tab, item, params, replace); window.dispatchEvent(new PopStateEvent('popstate')); }
// The listener in tabs.js fills the open tab again.
export function reloadTab() { window.dispatchEvent(new Event('reload-tab')); }
// App references accept names, settings files and store IDs, ignoring case.
export function findApp(ref) {
  const r = ref.toLowerCase();
  return state.apps.find((a) => a.fileName && [a.name, a.fileName, a.id].some((v) => v && v.toLowerCase() === r));
}
// What names one app in an address: its name, or its file when another app has the name too.
export function appAddress(app) { return findApp(app.name)?.fileName === app.fileName ? app.name : app.fileName; }
