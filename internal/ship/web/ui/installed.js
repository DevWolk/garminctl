import { $, api, el, prefs, state, toast } from './page.js';
import { esc, fmtSize, kindLabel, kindPlural } from './format.js';
import { appAddress, navigate } from './routes.js';
import { appChangeTexts, loadNewFiles, noAppChanges, readAppChanges } from './pending.js';
import { fetchApps, removeApp } from './apps.js';

const kindOrder = Object.keys(kindLabel);
const listedKinds = ['activity', 'glance', 'app', 'widget', 'datafield']; // kinds the watch shows in a list of its own
// One registry entry: the app, glance and activity of one app share their ids.
const appRef = (a) => `${a.typeName}:${a.id || a.fileName || a.name}`;
// The entries as they will be after the unplug, in the order of each kind.
export function appsAfterUnplug(apps, changes) {
  const flags = new Map(changes.entries.map((c) => [appRef(c), c]));
  const place = new Map(changes.order.flatMap((o) => o.apps.map((a, i) => [`${o.typeName}:${a.id}`, i])));
  const reordered = new Set(changes.order.map((o) => o.typeName));
  // An entry the pending order does not have goes after the others.
  return apps.map((a, i) => ({ ...a, ...flags.get(appRef(a)), place: place.get(appRef(a)) ?? apps.length + i, change: flags.get(appRef(a)), waiting: flags.has(appRef(a)) || reordered.has(a.typeName) }))
    .sort((a, b) => kindOrder.indexOf(a.typeName) - kindOrder.indexOf(b.typeName) || a.place - b.place);
}
// The buttons of one entry. A move names the visible neighbour, so the server
// applies it to what is queued, not to what the page last saw. A button without
// a body has nothing to do.
export function appButtons(a, all, visible, movable) {
  const ref = appRef(a), same = (x) => x.typeName === a.typeName, buttons = [];
  const arrange = (name, text, title, change, done, pressed) => buttons.push({ name, text, title, pressed, done, url: '/api/apps/arrangement', body: change && { kind: a.typeName, ...change } });
  if (movable) {
    const shown = visible.filter(same), at = shown.indexOf(a), above = shown[at - 1], below = shown[at + 1], moved = `${a.name} moves after the next unplug.`;
    arrange('top', '⤒', 'Move to the top', all.find(same) !== a && { order: [ref] }, moved);
    arrange('up', '↑', 'Move up', above && { order: [ref], before: appRef(above) }, moved);
    arrange('down', '↓', 'Move down', below && { order: [appRef(below)], before: ref }, moved);
  }
  arrange('favourite', a.favourite ? '★' : '☆', 'Favourite', { [a.favourite ? 'unfavourite' : 'favourite']: [ref] },
    `${a.name}: ${a.favourite ? 'no longer a favourite' : 'a favourite'} after the next unplug. The star shows then whether the watch took it.`, Boolean(a.favourite));
  buttons.push({ name: 'hidden', text: a.hidden ? 'Show' : 'Hide', title: a.hidden ? 'Show' : 'Hide', url: `/api/apps/${encodeURIComponent(ref)}/hidden`, body: { hidden: !a.hidden },
    done: `${a.name}: ${a.hidden ? 'shown in' : 'hidden from'} the watch's lists after the next unplug.` });
  return buttons;
}
export async function loadInstalled() {
  const tb = $('#inst-table tbody');
  if (!state.apps.length) tb.innerHTML = '<tr><td colspan="6" class="muted">Loading installed apps…</td></tr>';
  try { await fetchApps(); state.installed.pending = await readAppChanges(); renderInstalled(); }
  catch (e) { tb.innerHTML = `<tr><td colspan="6" class="muted">${esc(e.message)}</td></tr>`; }
}
function renderInstalled() {
  const apps = state.apps, q = $('#inst-filter').value.trim().toLowerCase();
  const counts = {};
  for (const a of apps) counts[a.typeName] = (counts[a.typeName] || 0) + 1;
  const chips = $('#inst-types'); chips.replaceChildren();
  const kinds = ['all', ...kindOrder.filter((k) => counts[k])];
  if (!counts[state.installed.type] && state.installed.type !== 'all') state.installed.type = 'all';
  for (const k of kinds) {
    const c = el(`<button class="chip${state.installed.type === k ? ' active' : ''}" type="button">${k === 'all' ? 'All' : kindPlural[k]} <span class="muted">${k === 'all' ? apps.length : counts[k]}</span></button>`);
    c.onclick = () => { state.installed.type = k; renderInstalled(); };
    chips.appendChild(c);
  }
  const changes = state.installed.pending || noAppChanges, all = appsAfterUnplug(apps, changes);
  const vis = state.installed.visibility;
  const rows = all.filter((a) => (state.installed.type === 'all' || a.typeName === state.installed.type) && (!q || `${a.name} ${a.typeName} ${a.fileName || ''}`.toLowerCase().includes(q)))
    .filter((a) => vis === 'all' || (vis === 'pending' ? a.waiting : vis === 'hidden' ? a.hidden : !a.hidden));
  const byKind = (a, b) => kindOrder.indexOf(a.typeName) - kindOrder.indexOf(b.typeName);
  if (state.installed.sort === 'name') rows.sort((a, b) => a.name.localeCompare(b.name) || byKind(a, b));
  else if (state.installed.sort === 'source') rows.sort((a, b) => Number(a.native) - Number(b.native) || byKind(a, b));
  const movable = !['name', 'source'].includes(state.installed.sort); // the rows are in the watch's own order
  const tb = $('#inst-table tbody'), focused = tb.contains(document.activeElement) && document.activeElement, held = focused && { ...focused.dataset, row: [...tb.rows].indexOf(focused.closest('tr')) };
  tb.replaceChildren();
  for (const a of rows) {
    const listed = listedKinds.includes(a.typeName);
    const stateCell = !listed ? '' : a.change && a.change.hidden !== undefined ? `<span class="tag new" style="margin:0" title="Applied when the watch is unplugged">${a.hidden ? 'Hidden' : 'Shown'} on unplug</span>` : a.hidden ? '<span class="tag" style="margin:0">Hidden</span>' : '<span class="tag ok" style="margin:0">Shown</span>';
    const tr = el(`<tr><td><b>${esc(a.name)}</b></td><td>${esc(kindLabel[a.typeName] || a.typeName)}</td><td>${a.native ? '<span class="muted">Built-in</span>' : `Connect IQ <span class="muted">v${a.version}</span>`}</td><td>${stateCell}</td><td class="num">${a.size ? fmtSize(a.size) : ''}</td><td class="actions"></td></tr>`);
    const act = tr.querySelector('.actions');
    if (listed) for (const b of appButtons(a, all, rows, movable)) {
      const button = el(`<button class="btn small" type="button" title="${b.title}" aria-label="${b.title}: ${esc(a.name)}"${b.pressed === undefined ? '' : ` aria-pressed="${b.pressed}"`}${b.body ? '' : ' aria-disabled="true"'}>${b.text}</button>`);
      button.dataset.ref = appRef(a); button.dataset.act = b.name;
      button.onclick = () => b.body && queueAppChange(b.url, b.body, b.done);
      act.appendChild(button);
    }
    if (a.fileName) {
      const b = el('<button class="btn small" type="button">Settings</button>');
      b.onclick = () => navigate('apps', appAddress(a));
      act.appendChild(b);
    }
    if (!a.native && a.id) act.appendChild(el(`<a class="btn small" href="https://apps.garmin.com/apps/${esc(a.id)}" target="garmin-store" rel="noopener">Store ↗</a>`));
    if (!a.native && a.fileName && !/^toystore$/i.test(a.fileName)) {
      const rm = el('<button class="btn small danger" type="button">Remove</button>');
      rm.onclick = () => removeApp(a);
      act.appendChild(rm);
    }
    tb.appendChild(tr);
  }
  if (!rows.length) tb.innerHTML = `<tr><td colspan="6" class="muted">${apps.length ? 'No apps match these filters.' : 'Connect the watch to list apps.'}</td></tr>`;
  // The rows are new elements: keep the keyboard on the button it was on, or on
  // the same button of the row that took the place of one a filter dropped.
  if (held && held.act) {
    const same = [...tb.querySelectorAll('button[data-act]')].filter((b) => b.dataset.act === held.act);
    const again = same.find((b) => b.dataset.ref === held.ref) || same[Math.min(held.row, same.length - 1)];
    if (again) again.focus();
  }
  const ciq = rows.filter((a) => !a.native).length;
  const hidden = rows.filter((a) => a.hidden && ['activity', 'glance', 'app'].includes(a.typeName)).length, waiting = appChangeTexts(changes).length;
  $('#inst-status').textContent = `${rows.length} of ${apps.length} · ${ciq} from Connect IQ, ${rows.length - ciq} built in · ${hidden} hidden from the lists${changes.error ? ` · ${appChangeTexts(changes)[0]}` : waiting ? ` · ${waiting} change${waiting === 1 ? '' : 's'} waiting for unplug` : ''}`;
}
// Changes go one at a time: the next one starts from the list this one leaves.
export async function queueAppChange(url, body, done) {
  if (state.installed.busy) return;
  state.installed.busy = true;
  $('#inst-table').setAttribute('aria-busy', 'true');
  try {
    await api('PUT', url, body);
    toast(done);
    state.installed.pending = await readAppChanges();
    loadNewFiles();
  } catch (e) { toast(e.message, 'bad'); }
  finally { state.installed.busy = false; $('#inst-table').removeAttribute('aria-busy'); }
  renderInstalled();
}

export function start() {
  $('#inst-filter').addEventListener('input', () => { if (state.apps.length) renderInstalled(); });
  $('#inst-sort').value = state.installed.sort;
  $('#inst-sort').addEventListener('change', () => { state.installed.sort = $('#inst-sort').value; prefs.set('instSort', state.installed.sort); if (state.apps.length) renderInstalled(); });
  document.querySelectorAll('#inst-visibility .chip').forEach((c) => c.addEventListener('click', () => {
    state.installed.visibility = c.dataset.v;
    document.querySelectorAll('#inst-visibility .chip').forEach((x) => x.classList.toggle('active', x === c));
    if (state.apps.length) renderInstalled();
  }));
}
