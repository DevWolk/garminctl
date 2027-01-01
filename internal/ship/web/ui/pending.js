import { $, api, el, state, toast } from './page.js';
import { esc, kindPlural } from './format.js';
import { navigate } from './routes.js';
import { confirmDialog } from './dialog.js';

export function forgetNewFiles() {
  $('#newfiles').innerHTML = '<li class="muted">Connect the watch to see what waits for the unplug.</li>';
  $('#badge-pending').hidden = true;
}
export async function loadNewFiles() {
  if (!state.connected) return;
  const ul = $('#newfiles'), epoch = state.epoch;
  try {
    const files = await api('GET', '/api/files/pending');
    const queued = await readAppChanges(), changes = appChangeTexts(queued);
    if (epoch !== state.epoch) return;
    const total = files.length + (changes.length ? 1 : 0);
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
    for (const f of files) {
      const name = f.path.split('/').pop(), changes = (f.changes || []).map((c) => `<div class="meta">${esc(c)}</div>`).join('');
      const li = el(`<li><div><div class="what">${esc(f.what)}${f.from ? `, from ${esc(f.from)}` : ''}</div>${changes}<div class="meta">${esc((f.modified || '').replace('T', ' '))} · ${f.size.toLocaleString()} B · <span class="mono">${esc(name)}</span></div></div><button class="btn small danger">Remove</button></li>`);
      li.querySelector('button').onclick = async () => {
        if (!await confirmDialog({ title: 'Remove pending file?', body: `<p>${esc(name)} will not be applied to the watch.</p>`, ok: 'Remove' })) return;
        try { await api('DELETE', '/api/file?path=' + encodeURIComponent(f.path)); toast('Removed ' + name); loadNewFiles(); } catch (err) { toast(err.message, 'bad'); }
      };
      ul.appendChild(li);
    }
  } catch (e) { if (epoch === state.epoch) ul.innerHTML = `<li class="muted">${esc(e.message)}</li>`; }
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
