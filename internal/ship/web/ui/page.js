import { esc } from './format.js';

export const $ = (s) => document.querySelector(s);
// Use default preferences when browser storage is unavailable.
export const prefs = {
  get(key, fallback) { try { const v = localStorage.getItem(key); return v === null ? fallback : v; } catch (e) { return fallback; } },
  set(key, value) { try { localStorage.setItem(key, value); } catch (e) {} },
};
export const state = {
  connected: false, summary: null,
  rows: [], pending: new Map(),
  apps: [], app: null, appPending: new Map(), installed: { type: 'all', visibility: 'all', busy: false, sort: prefs.get('instSort', 'watch') },
  path: '', decodePath: '', tab: 'overview',
  // Goes up whenever data read from the watch and the edits made to it are dropped,
  // so a save confirmed before that does not write edits the user no longer sees.
  epoch: 0,
  preview: { screen: 1, aod: false, timer: null },
  updates: { software: null, apps: null, inventory: null, checkedAt: null, busy: false },
  health: { daily: null, acts: null, selDay: null, selAct: null, loadedDays: 0, asked: null, askedExtras: null, actsShown: 40, sport: 'all', actsSort: prefs.get('actsSort', 'date'), source: prefs.get('actsSource', 'watch'), shown: null, edited: false },
  store: { loaded: false, q: '', type: prefs.get('storeType', 'watchface'), sort: prefs.get('storeSort', 'mostPopular'), page: 0, apps: [], total: -1, selected: null, turn: 0, generation: 0 },
  cloudPending: new Map(),
};

export async function api(method, url, body, raw, signal) {
  const opts = { method, headers: {}, signal };
  if (body !== undefined) {
    if (raw) opts.body = body; else { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  }
  const res = await fetch(url, opts);
  // An error can come without JSON. Anything else without it broke off: the server stopped.
  const data = await res.json().catch((e) => { if (res.ok) throw e; return {}; });
  if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { status: res.status });
  return data;
}
// What the user typed and has not saved.
export const unsaved = () => state.pending.size > 0 || state.appPending.size > 0 || state.cloudPending.size > 0 || state.health.edited;
export function discardUnsaved() { state.pending.clear(); state.appPending.clear(); state.cloudPending.clear(); state.health.edited = false; }

// A button that has started something does nothing until that has ended.
export async function busy(button, work) {
  button.disabled = true;
  try { return await work(); } finally { button.disabled = false; }
}
// Draws a part of the page again. The keyboard stays on the link or button it was on, named by the data-item around it.
export function keepKeyboard(draw) {
  const itemOf = (e) => e?.closest('[data-item]')?.dataset.item, held = itemOf(document.activeElement);
  draw();
  if (itemOf(document.activeElement) === held) return;
  const again = [...document.querySelectorAll('[data-item]')].find((e) => e.dataset.item === held);
  (again?.querySelector('a, button') || again)?.focus({ preventScroll: true }); // the reader may be somewhere else
}
// In a narrow window a detail is not beside its list but below it, out of sight of a click there.
export const isBelowList = (detail) => getComputedStyle(detail).position !== 'sticky';
export function el(html) { const t = document.createElement('template'); t.innerHTML = html.trim(); return t.content.firstElementChild; }

export function toast(msg, kind) {
  const t = el(`<div class="toast ${kind || ''}" role="status">${esc(msg)}</div>`);
  $('#toasts').appendChild(t);
  setTimeout(() => t.remove(), kind === 'bad' ? 9000 : 5000);
}

export function setConn(kind, text) {
  const c = $('#conn');
  c.className = 'conn ' + kind;
  $('#conn-text').textContent = text;
  $('#btn-connect').textContent = kind === 'ok' ? 'Reconnect' : 'Connect watch';
  if (kind === 'bad') $('#hero-state .big')?.remove(); // Overview says "Connected over USB" there
  // With automatic sync the server opens the watch again a few seconds later.
  $('#btn-disconnect').hidden = kind !== 'ok' || state.autoSync;
}
