import { $, api, el, state, toast } from './page.js';
import { esc, kindPlural } from './format.js';
import { navigate } from './routes.js';
import { confirmDialog } from './dialog.js';

const fileTypes = { 2: 'Settings file', 3: 'Sport profile', 5: 'Workout', 7: 'Schedule', 8: 'Locations', 11: 'Goals', 29: 'Personal records', 37: 'Golf clubs', 39: 'Adjustments', 41: 'Settings changes' };
async function describeFit(path) {
  try {
    const msgs = await api('GET', '/api/decode?path=' + encodeURIComponent(path));
    const fid = msgs.find((m) => m.num === 0);
    const type = fid && fid.fields.find((f) => f.num === 0);
    const t = type ? type.raw : null;
    const changes = msgs.filter((m) => m.num === 217).length;
    let what = fileTypes[t] || (t ? `FIT type ${t}` : 'FIT file');
    if (changes) what += ` (${changes} field${changes > 1 ? 's' : ''})`;
    const creator = fid && fid.fields.find((f) => f.name === 'product');
    if (creator && creator.raw === 65534) what += ' from Garmin Connect';
    return what;
  } catch (e) { return 'FIT file'; }
}
export async function loadNewFiles() {
  const ul = $('#newfiles');
  try {
    const entries = await api('GET', '/api/files?path=' + encodeURIComponent('GARMIN/NewFiles'));
    const queued = await readAppChanges(), changes = appChangeTexts(queued);
    const total = entries.length + (changes.length ? 1 : 0);
    $('#badge-pending').hidden = total === 0;
    $('#badge-pending').textContent = total;
    if (!total) { ul.innerHTML = '<li class="muted">No pending changes.</li>'; return; }
    ul.replaceChildren();
    if (changes.length) {
      const li = el(`<li><div><div class="what">App list${queued.error ? '' : `: ${changes.length} change${changes.length === 1 ? '' : 's'}`}</div><div class="meta">${esc(changes.join('; '))} · <span class="mono">GARMIN/Apps/IN.BIN</span></div></div><button class="btn small danger">Cancel</button></li>`);
      li.querySelector('button').onclick = async () => {
        if (!await confirmDialog({ title: 'Cancel the app-list changes?', body: '<p>The watch keeps its current lists, their order and favourites.</p>', ok: 'Cancel changes' })) return;
        try { await api('DELETE', '/api/apps/pending'); toast('App-list changes cancelled'); state.installed.pending = noAppChanges; loadNewFiles(); if (state.tab === 'installed') navigate('installed', ''); } catch (err) { toast(err.message, 'bad'); }
      };
      ul.appendChild(li);
    }
    for (const e of entries) {
      const li = el(`<li><div><div class="what">Reading…</div><div class="meta">${esc((e.modified || '').replace('T', ' '))} · ${e.size.toLocaleString()} B · <span class="mono">${esc(e.name)}</span></div></div><button class="btn small danger">Remove</button></li>`);
      li.querySelector('button').onclick = async () => {
        if (!await confirmDialog({ title: 'Remove pending file?', body: `<p>${esc(e.name)} will not be applied to the watch.</p>`, ok: 'Remove' })) return;
        try { await api('DELETE', '/api/file?path=' + encodeURIComponent('GARMIN/NewFiles/' + e.name)); toast('Removed ' + e.name); loadNewFiles(); } catch (err) { toast(err.message, 'bad'); }
      };
      ul.appendChild(li);
      describeFit('GARMIN/NewFiles/' + e.name).then((d) => { li.querySelector('.what').textContent = d; });
    }
  } catch (e) { ul.innerHTML = `<li class="muted">${esc(e.message)}</li>`; }
}
export const noAppChanges = { entries: [], order: [] };
// What waits in IN.BIN. A failed read says so: it is not an empty queue.
export async function readAppChanges() {
  try { return await api('GET', '/api/apps/pending'); }
  catch (e) { return { ...noAppChanges, error: e.message }; }
}
// What the pending IN.BIN will do, one text per change.
export function appChangeTexts(changes) {
  if (changes.error) return [`the waiting changes could not be read: ${changes.error}`];
  return [
    ...changes.entries.map((c) => `${c.name} → ${[
      ...(c.hidden === undefined ? [] : [c.hidden ? 'hidden' : 'shown']),
      ...(c.favourite === undefined ? [] : [c.favourite ? 'favourite' : 'not a favourite']),
    ].join(', ')}`),
    ...changes.order.map((o) => `${kindPlural[o.typeName] || o.typeName} in a new order`),
  ];
}
